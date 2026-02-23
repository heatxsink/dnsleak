# Design: Self-Hosted DNS Leak Test Server

## Overview

The `dnsleak` CLI currently depends on `bash.ws` for DNS leak testing. This is a hard external dependency with no SLA, no control over availability, and no visibility into how results are computed. If bash.ws goes down or changes its API, the tool breaks.

This document describes a self-hosted replacement server, launched via `dnsleak server`, that handles DNS resolution tracking, result aggregation, and GeoIP/ASN lookups. Same binary, no separate deployment artifact. The goal is full control over the testing infrastructure with zero external service dependencies at runtime.

### Goals

- Replace bash.ws with a self-hosted server that speaks the same two-phase protocol (trigger DNS lookups, then fetch results).
- Single binary, single subcommand (`dnsleak server`). No separate deployment artifact, no external databases, no sidecars.
- Produce `DNSResult`-compatible JSON responses so the existing client library works with minimal changes.
- Support GeoIP and ASN lookups for resolver IP addresses.

### Non-Goals

- Web UI or dashboard.
- Historical result storage or analytics.
- Multi-region deployment coordination.
- Backwards compatibility with the bash.ws wire format beyond what the `DNSResult` struct requires.

## Architecture

Single Go binary, four internal components:

```
                        Internet
                           |
            +--------------+--------------+
            |              |              |
       DNS :53        HTTP :80       HTTPS :443
            |              |              |
   +--------v---+  +------v------+  +----v--------+
   | DNS Server |  | HTTP API    |  | HTTP API    |
   |            |  | (triggers)  |  | (results)   |
   +------+-----+  +------+------+  +------+------+
          |               |                |
          +-------+-------+-------+--------+
                  |               |
           +------v------+ +-----v--------+
           | Data Store  | | GeoIP/ASN    |
           | (in-memory) | | (MaxMind DB) |
           +-------------+ +--------------+
```

- **DNS Server** -- Receives wildcard queries, extracts test IDs, logs resolver IPs.
- **HTTP API** -- Serves trigger requests (HTTP) and result queries (HTTPS).
- **Data Store** -- In-memory map keyed by test ID. Short TTL, background cleanup.
- **GeoIP/ASN** -- Resolves IP addresses to country and ASN at query time.

## DNS Server

Built on `miekg/dns`. Listens on UDP and TCP port 53.

### Query Format

The client triggers DNS lookups by requesting:

```
{counter}.{testID}.leak.example.com
```

Where `counter` is 1..N (concurrency) and `testID` is a random 7-digit integer. The server only cares about `testID` -- `counter` exists to force multiple independent DNS resolutions.

### Behavior

1. Parse the query name. Extract `testID` from the second label.
2. Record the resolver's source IP (the DNS server or forwarder that sent the query) in the data store under `testID`.
3. Respond with a valid A record pointing to the server's own IP. **TTL must be 0** to prevent caching -- cached responses would hide resolvers from the test.
4. Ignore queries that don't match the expected label format.

### Why TTL=0

If a resolver caches the response, subsequent lookups from the same client hit the cache instead of reaching this server. That means the resolver never appears in the results, and the leak test produces false negatives. TTL=0 forces every lookup to traverse the full resolution chain.

## HTTP API

Two logical endpoints served over different protocols.

### Trigger Endpoint (HTTP, port 80)

```
GET http://{counter}.{testID}.leak.example.com/
```

Returns `200 OK` with an empty body. The response content is irrelevant -- the purpose is to force the client's OS to resolve the wildcard subdomain, which triggers the DNS query that the DNS server captures.

This endpoint runs over plain HTTP because the trigger subdomains are dynamic wildcards (`1.1234567.leak.example.com`). Wildcard TLS certificates only cover a single level of subdomain (`*.leak.example.com`), not two levels (`*.*.leak.example.com`). See the TLS Strategy section.

The server also extracts the client's source IP from this request and stores it as the `type: "ip"` result.

### Results Endpoint (HTTPS, port 443)

```
GET https://leak.example.com/dnsleak/test/{testID}?json
```

Returns a JSON array of `DNSResult` objects matching the existing contract:

```json
[
  {
    "ip": "203.0.113.1",
    "country": "US",
    "country_name": "United States",
    "asn": "AS13335 Cloudflare, Inc.",
    "type": "ip"
  },
  {
    "ip": "8.8.8.8",
    "country": "US",
    "country_name": "United States",
    "asn": "AS15169 Google LLC",
    "type": "dns"
  },
  {
    "ip": "",
    "country": "",
    "country_name": "",
    "asn": "",
    "type": "conclusion"
  }
]
```

**Response rules:**

- First entry: `type: "ip"` -- the client's own external IP, captured from the trigger request.
- Middle entries: `type: "dns"` -- each unique resolver IP that queried the DNS server for this test ID. GeoIP/ASN fields populated at response time.
- Last entry: `type: "conclusion"` -- verdict on whether a DNS leak was detected.

**Conclusion logic:**

| Condition | Verdict (IP field value) |
|-----------|--------------------------|
| All resolvers share a single ASN | No DNS leak detected. All queries answered by `{ASN}`. |
| Resolvers span multiple ASNs | DNS leak detected. Queries answered by {N} different providers. |
| No resolver data collected | No DNS servers found. Test may have failed. |

If the test ID doesn't exist, return `404`.

### Client IP Extraction

Extract the client IP in this order:

1. `X-Forwarded-For` header (first entry, if behind a reverse proxy).
2. `X-Real-IP` header.
3. `RemoteAddr` from the HTTP request (strip port).

## Data Store

In-memory `map[int]*TestResult` protected by `sync.RWMutex`.

```go
type TestResult struct {
    ClientIP    string
    ResolverIPs map[string]struct{} // deduplicated set
    CreatedAt   time.Time
}
```

### Access Patterns

- **DNS Server writes**: Lock, append resolver IP to `ResolverIPs`, unlock. Write-heavy during the trigger phase (~10 writes per test within a few seconds).
- **HTTP trigger writes**: Lock, set `ClientIP`, unlock. One write per test.
- **HTTP results reads**: RLock, read full `TestResult`, RUnlock. One read per test.

`sync.RWMutex` is the correct primitive here. The workload is write-heavy during trigger and read-once after, so there's no contention pattern that benefits from `sync.Map`. The map is small and short-lived entries dominate.

### TTL and Cleanup

Each entry has a `CreatedAt` timestamp. A background goroutine sweeps the map every 60 seconds and deletes entries older than 5 minutes. This bounds memory usage without requiring explicit cleanup from clients.

```go
func (s *Store) sweep() {
    s.mu.Lock()
    defer s.mu.Unlock()
    cutoff := time.Now().Add(-5 * time.Minute)
    for id, result := range s.results {
        if result.CreatedAt.Before(cutoff) {
            delete(s.results, id)
        }
    }
}
```

### Memory Bound

With a 5-minute TTL and realistic traffic, the map stays small. Worst case: 10,000 concurrent tests * ~1KB per entry = ~10MB. An explicit max-entries cap (configurable, default 100,000) provides a hard ceiling. When the cap is hit, the oldest entry is evicted.

## GeoIP/ASN Lookup

Use MaxMind GeoLite2 databases with `oschwald/geoip2-golang` for lookups.

### Required Database Files

- `GeoLite2-Country.mmdb` -- Country code and name.
- `GeoLite2-ASN.mmdb` -- AS number and organization name.

These are free (registration required) and updated weekly by MaxMind. The server reads them at startup and holds them in memory via mmap. To update, replace the files and restart (or send SIGHUP to reload).

### Lookup Implementation

```go
func (g *GeoIP) Lookup(ip net.IP) (country, countryName, asn string) {
    if record, err := g.countryDB.Country(ip); err == nil {
        country = record.Country.IsoCode
        countryName = record.Country.Names["en"]
    }
    if record, err := g.asnDB.ASN(ip); err == nil {
        asn = fmt.Sprintf("AS%d %s", record.AutonomousSystemNumber, record.AutonomousSystemOrganization)
    }
    return
}
```

Lookups are O(1) against an mmap'd file. No allocation pressure, no network calls. Safe for concurrent use.

### Conclusion Logic

The conclusion is computed at result-fetch time by examining the set of unique ASNs across all resolver IPs:

```go
func computeConclusion(resolvers []DNSResult) DNSResult {
    asns := make(map[string]struct{})
    for _, r := range resolvers {
        if r.ASN != "" {
            asns[r.ASN] = struct{}{}
        }
    }
    conclusion := DNSResult{Type: "conclusion"}
    switch len(asns) {
    case 0:
        conclusion.IP = "No DNS servers found."
    case 1:
        for asn := range asns {
            conclusion.IP = fmt.Sprintf("No DNS leak detected. All queries answered by %s.", asn)
        }
    default:
        conclusion.IP = fmt.Sprintf("DNS leak detected. Queries answered by %d different providers.", len(asns))
    }
    return conclusion
}
```

## TLS Strategy

The trigger phase uses HTTP. The results phase uses HTTPS. This split is intentional.

### Why Triggers Cannot Use HTTPS

The trigger URLs contain two levels of subdomain:

```
https://1.1234567.leak.example.com/
```

Wildcard TLS certificates (`*.leak.example.com`) cover `foo.leak.example.com` but **not** `foo.bar.leak.example.com`. There is no such thing as a double-wildcard certificate (`*.*.leak.example.com`) -- the CA/Browser Forum Baseline Requirements prohibit it.

Alternatives considered and rejected:

- **One certificate per test ID**: Impractical. Test IDs are random and ephemeral.
- **SAN certificates with pre-generated IDs**: Defeats the purpose of random IDs.
- **TLS termination at a proxy that ignores SNI mismatches**: Breaks clients that validate certificates.

Plain HTTP is acceptable here because the trigger request carries no sensitive data. The response is empty and the only side effect is the DNS resolution, which already happened in plaintext (DNS is unencrypted by default).

### Results Over HTTPS

The results endpoint lives at the base domain (`leak.example.com`), which is covered by a standard certificate or a single-level wildcard. Use Let's Encrypt with `autocert` or a pre-provisioned certificate.

### Client Change

The existing client constructs trigger URLs with `https://`. The `Client` struct needs a `TriggerScheme` field (default `"https"` for bash.ws compatibility, `"http"` for self-hosted).

## Infrastructure Requirements

### Domain Setup

Assuming the server domain is `leak.example.com`:

1. **Delegate DNS for the subdomain** to the server. At the parent zone (`example.com`), add:

   ```
   leak.example.com.    NS    ns1.leak.example.com.
   ns1.leak.example.com. A    <server-ip>
   ```

   The NS record tells resolvers that `leak.example.com` (and all subdomains) are authoritative at `ns1.leak.example.com`. The glue A record provides the IP to avoid a circular lookup.

2. **Wildcard handling**: No explicit wildcard DNS records needed at the parent. The server itself is authoritative and handles all queries for `*.leak.example.com` programmatically.

### Server Requirements

- A VPS or dedicated server with a public IP.
- **Port 53 open** (UDP and TCP) -- many cloud providers block this by default. Verify before provisioning.
- Ports 80 and 443 open for HTTP/HTTPS.
- No other DNS server running on the host (conflicts on port 53).

## Configuration

Configuration via cobra flags on the `server` subcommand. Environment variable overrides follow the `DNSLEAK_` prefix convention using cobra/viper binding.

```
dnsleak server --domain leak.example.com
```

| Flag | Env Override | Default | Description |
|------|-------------|---------|-------------|
| `--domain` | `DNSLEAK_DOMAIN` | (required) | Base domain (e.g., `leak.example.com`) |
| `--dns-addr` | `DNSLEAK_DNS_ADDR` | `:53` | DNS listen address |
| `--http-addr` | `DNSLEAK_HTTP_ADDR` | `:80` | HTTP listen address |
| `--https-addr` | `DNSLEAK_HTTPS_ADDR` | `:443` | HTTPS listen address |
| `--tls-cert` | `DNSLEAK_TLS_CERT` | (empty) | Path to TLS certificate file |
| `--tls-key` | `DNSLEAK_TLS_KEY` | (empty) | Path to TLS private key file |
| `--geoip-country` | `DNSLEAK_GEOIP_COUNTRY` | `GeoLite2-Country.mmdb` | Path to MaxMind country database |
| `--geoip-asn` | `DNSLEAK_GEOIP_ASN` | `GeoLite2-ASN.mmdb` | Path to MaxMind ASN database |
| `--entry-ttl` | `DNSLEAK_ENTRY_TTL` | `5m` | How long test results are retained |
| `--max-entries` | `DNSLEAK_MAX_ENTRIES` | `100000` | Maximum concurrent test entries |
| `--rate-limit` | `DNSLEAK_RATE_LIMIT` | `10` | Requests per second per IP (results endpoint) |

## Security Considerations

### Rate Limiting

Apply per-IP rate limiting on the results endpoint using `golang.org/x/time/rate`. The trigger endpoint doesn't need rate limiting -- it's already bounded by DNS resolution time and returns empty responses.

The results endpoint is the expensive one (GeoIP lookups, JSON serialization). Default: 10 requests/second per source IP.

### Max Entries Cap

The in-memory store enforces a hard cap on entries (default 100,000). This prevents memory exhaustion from a flood of unique test IDs. When the cap is reached, evict the oldest entry before inserting a new one.

### Input Validation

- Test IDs must be 7-digit integers (1,000,000 to 9,999,999). Reject anything else at the DNS and HTTP layers.
- DNS query names must match the expected `{counter}.{testID}.{domain}` format. Drop non-matching queries silently.
- HTTP paths are validated against known routes. Unknown paths return 404.

### DNS Amplification

The DNS server should only respond to queries for its own domain. Do not implement recursion or forward queries. This prevents the server from being used as a DNS amplification vector.

## Client Changes

### New Fields on `Client`

```go
type Client struct {
    BaseURL      string
    TriggerScheme string // "https" (default, bash.ws) or "http" (self-hosted)
    HTTPClient   *http.Client
    Concurrency  int
}
```

### Updated Trigger URL Construction

```go
// Before:
url := fmt.Sprintf("https://%d.%d.%s", i, subDomain, c.BaseURL)

// After:
scheme := c.TriggerScheme
if scheme == "" {
    scheme = "https"
}
url := fmt.Sprintf("%s://%d.%d.%s", scheme, i, subDomain, c.BaseURL)
```

### CLI Flag

Add a `--server` flag to the CLI that sets `BaseURL` and `TriggerScheme`:

```go
// --server leak.example.com
client := dnsleak.NewClient()
client.BaseURL = serverFlag
client.TriggerScheme = "http"
```

When `--server` is not set, behavior is unchanged (bash.ws over HTTPS).

## Project Structure

```
dnsleak/
  cmd/
    dnsleak/
      main.go              # existing CLI, root command
      server.go            # `dnsleak server` subcommand
  server/
    server.go              # wiring, startup, shutdown
    dns.go                 # DNS server (miekg/dns)
    http.go                # HTTP API handlers
    store.go               # in-memory data store
    geoip.go               # MaxMind GeoIP/ASN lookups
  dnsleak.go               # existing library (client)
  go.mod
```

No separate binary. The server runs as `dnsleak server`, a cobra subcommand registered in `cmd/dnsleak/server.go`. The `server/` package contains all server logic. The client library (`dnsleak.go`) has no dependency on the server package.

## Dependencies

| Dependency | Purpose | Notes |
|-----------|---------|-------|
| `miekg/dns` | DNS server | De facto standard Go DNS library. Production-proven. |
| `oschwald/geoip2-golang` | MaxMind DB reader | Pure Go, mmap-based, zero-copy lookups. |
| `golang.org/x/time/rate` | Rate limiting | Token bucket implementation from the Go team. |

No new dependencies for the client library. These are server-only.
