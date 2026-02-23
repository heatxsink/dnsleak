package main

import (
	"fmt"
	"os/signal"
	"syscall"
	"time"

	"github.com/heatxsink/dnsleak/server"
	"github.com/spf13/cobra"
)

var serverCmd = &cobra.Command{
	Use:   "server",
	Short: "Run a self-hosted DNS leak test server",
	Long:  "Start a DNS and HTTP server that replaces bash.ws for DNS leak testing.",
	RunE:  runServer,
}

func init() {
	f := serverCmd.Flags()
	f.String("domain", "", "Base domain for DNS queries (required)")
	f.String("server-ip", "", "IP address to return in DNS A records (required)")
	f.String("dns-addr", ":53", "DNS listen address")
	f.String("http-addr", ":80", "HTTP listen address")
	f.String("https-addr", ":443", "HTTPS listen address")
	f.String("tls-cert", "", "TLS certificate file")
	f.String("tls-key", "", "TLS key file")
	f.String("geoip-country", "", "Path to MaxMind GeoLite2-Country.mmdb")
	f.String("geoip-asn", "", "Path to MaxMind GeoLite2-ASN.mmdb")
	f.Duration("entry-ttl", 5*time.Minute, "TTL for test entries")
	f.Int("max-entries", 100000, "Maximum number of stored test entries")
	f.Float64("rate-limit", 10, "Results endpoint rate limit (requests/sec per IP)")

	serverCmd.MarkFlagRequired("domain")
	serverCmd.MarkFlagRequired("server-ip")

	rootCmd.AddCommand(serverCmd)
}

func runServer(cmd *cobra.Command, args []string) error {
	f := cmd.Flags()
	domain, _ := f.GetString("domain")
	serverIP, _ := f.GetString("server-ip")
	dnsAddr, _ := f.GetString("dns-addr")
	httpAddr, _ := f.GetString("http-addr")
	httpsAddr, _ := f.GetString("https-addr")
	tlsCert, _ := f.GetString("tls-cert")
	tlsKey, _ := f.GetString("tls-key")
	geoipCountry, _ := f.GetString("geoip-country")
	geoipASN, _ := f.GetString("geoip-asn")
	entryTTL, _ := f.GetDuration("entry-ttl")
	maxEntries, _ := f.GetInt("max-entries")
	rateLimit, _ := f.GetFloat64("rate-limit")

	if (tlsCert == "") != (tlsKey == "") {
		return fmt.Errorf("--tls-cert and --tls-key must be provided together")
	}

	cfg := server.Config{
		Domain:       domain,
		ServerIP:     serverIP,
		DNSAddr:      dnsAddr,
		HTTPAddr:     httpAddr,
		HTTPSAddr:    httpsAddr,
		TLSCert:      tlsCert,
		TLSKey:       tlsKey,
		GeoIPCountry: geoipCountry,
		GeoIPASN:     geoipASN,
		EntryTTL:     entryTTL,
		MaxEntries:   maxEntries,
		RateLimit:    rateLimit,
	}

	srv, err := server.New(cfg)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	return srv.Run(ctx)
}
