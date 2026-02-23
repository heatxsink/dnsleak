# dnsleak

Found this program at https://github.com/macvk/dnsleaktest/blob/master/dnsleaktest.go figured it could use some love.

## Description

The test shows DNS leaks and your external IP. If you use the same ASN for DNS and connection - you have no leak, otherwise here might be a problem.


## How It Works

dnsleak is a two-phase DNS leak detection tool that leverages the [bash.ws](https://bash.ws) service.

When you use a VPN or custom DNS, all your DNS queries should route through your chosen provider. If some queries "leak" to your ISP's DNS servers instead, that's a DNS leak -- your ISP can see what domains you're resolving.

### Phase 1: Trigger DNS Lookups

1. Generate a random 7-digit subdomain ID (e.g., `4829173`).
2. Fire 10 concurrent HTTPS requests to subdomains like `1.4829173.bash.ws`, `2.4829173.bash.ws`, etc.
3. The bash.ws server records which DNS resolvers made the queries to resolve those subdomains.

bash.ws controls the authoritative DNS for those subdomains, so it sees every resolver that touches the query.

### Phase 2: Fetch Results

Query `bash.ws/dnsleak/test/{id}?json` to get back:

- Your external IP and its ASN (Autonomous System Number).
- All DNS resolvers that resolved the test domains and their ASNs.
- A conclusion about whether a leak exists.

### Leak Detection

- DNS resolver ASNs match your IP's ASN: **No leak** -- your DNS traffic stays within your network.
- DNS resolver ASNs differ: **Potential leak** -- queries are escaping to other providers.

## Prerequisites

- Go 1.21 or higher.


## Installation

    $ go install github.com/heatxsink/dnsleak/cmd/dnsleak@latest

## Usage

    $ dnsleak [flags]

### Flags

| Flag | Short | Description |
|------|-------|-------------|
| `--no-color` | `-n` | Disable color output |
| `--elapsed` | `-e` | Show elapsed time |
| `--help` | `-h` | Help for dnsleak |

### Server

Run a self-hosted DNS leak test server that replaces bash.ws for DNS leak testing. The server runs a DNS server and HTTP server that work together to detect DNS leaks.

    $ dnsleak server [flags]

#### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--domain` | | Base domain for DNS queries (required) |
| `--server-ip` | | IP address to return in DNS A records (required) |
| `--dns-addr` | `:53` | DNS listen address |
| `--http-addr` | `:80` | HTTP listen address |
| `--https-addr` | `:443` | HTTPS listen address |
| `--tls-cert` | | TLS certificate file |
| `--tls-key` | | TLS key file |
| `--geoip-country` | | Path to MaxMind GeoLite2-Country.mmdb |
| `--geoip-asn` | | Path to MaxMind GeoLite2-ASN.mmdb |
| `--entry-ttl` | `5m` | TTL for test entries |
| `--max-entries` | `100000` | Maximum number of stored test entries |
| `--rate-limit` | `10` | Results endpoint rate limit (requests/sec per IP) |

#### Example

    $ dnsleak server --domain example.com --server-ip 203.0.113.10

With TLS and GeoIP:

    $ dnsleak server \
        --domain example.com \
        --server-ip 203.0.113.10 \
        --tls-cert /etc/letsencrypt/live/example.com/fullchain.pem \
        --tls-key /etc/letsencrypt/live/example.com/privkey.pem \
        --geoip-country /usr/share/GeoIP/GeoLite2-Country.mmdb \
        --geoip-asn /usr/share/GeoIP/GeoLite2-ASN.mmdb

## Library

The `dnsleak` package can be used as a library in your own Go programs:

```go
import "github.com/heatxsink/dnsleak"

client := dnsleak.NewClient()
results, err := client.Test(context.Background())
```

