package server

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net/http"
	"time"
)

// Config holds all server configuration.
type Config struct {
	Domain       string
	ServerIP     string
	DNSAddr      string
	HTTPAddr     string
	HTTPSAddr    string
	TLSCert      string
	TLSKey       string
	GeoIPCountry string
	GeoIPASN     string
	EntryTTL     time.Duration
	MaxEntries   int
	RateLimit    float64
}

// Server ties together the DNS server, HTTP handler, store, and GeoIP.
type Server struct {
	cfg     Config
	store   *Store
	geoip   *GeoIP
	dns     *DNSServer
	handler *HTTPHandler
}

// New validates the config and creates all server components.
func New(cfg Config) (*Server, error) {
	store := NewStore(cfg.MaxEntries, cfg.EntryTTL)
	geoip := NewGeoIP(cfg.GeoIPCountry, cfg.GeoIPASN)

	dnsServer, err := NewDNSServer(cfg.Domain, cfg.ServerIP, cfg.DNSAddr, store)
	if err != nil {
		geoip.Close()
		return nil, fmt.Errorf("dns server: %w", err)
	}

	handler := NewHTTPHandler(cfg.Domain, store, geoip, cfg.RateLimit)

	return &Server{
		cfg:     cfg,
		store:   store,
		geoip:   geoip,
		dns:     dnsServer,
		handler: handler,
	}, nil
}

// Run starts all components and blocks until ctx is cancelled or a server error occurs.
func (s *Server) Run(ctx context.Context) error {
	s.store.StartSweeper(ctx)

	dnsErrCh := make(chan error, 1)
	go func() { dnsErrCh <- s.dns.ListenAndServe() }()
	log.Printf("dns server listening on %s for domain %s", s.cfg.DNSAddr, s.cfg.Domain)

	httpErrCh := make(chan error, 1)

	if s.cfg.TLSCert != "" && s.cfg.TLSKey != "" {
		// TLS mode: HTTP serves trigger, HTTPS serves results.
		triggerMux := http.NewServeMux()
		triggerMux.HandleFunc("/", s.handler.TriggerHandler)
		httpServer := &http.Server{Addr: s.cfg.HTTPAddr, Handler: triggerMux}

		resultsMux := http.NewServeMux()
		resultsMux.HandleFunc("/dnsleak/test/", s.handler.ResultsHandler)
		httpsServer := &http.Server{
			Addr:    s.cfg.HTTPSAddr,
			Handler: resultsMux,
			TLSConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		}

		go func() { httpErrCh <- httpServer.ListenAndServe() }()
		log.Printf("http trigger server listening on %s", s.cfg.HTTPAddr)

		go func() { httpErrCh <- httpsServer.ListenAndServeTLS(s.cfg.TLSCert, s.cfg.TLSKey) }()
		log.Printf("https results server listening on %s", s.cfg.HTTPSAddr)

		select {
		case <-ctx.Done():
		case err := <-dnsErrCh:
			return fmt.Errorf("dns server: %w", err)
		case err := <-httpErrCh:
			return fmt.Errorf("http/https server: %w", err)
		}

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpServer.Shutdown(shutdownCtx)
		httpsServer.Shutdown(shutdownCtx)
	} else {
		// No TLS: single HTTP server for both trigger and results.
		mux := http.NewServeMux()
		s.handler.RegisterRoutes(mux)
		httpServer := &http.Server{Addr: s.cfg.HTTPAddr, Handler: mux}

		go func() { httpErrCh <- httpServer.ListenAndServe() }()
		log.Printf("http server listening on %s", s.cfg.HTTPAddr)

		select {
		case <-ctx.Done():
		case err := <-dnsErrCh:
			return fmt.Errorf("dns server: %w", err)
		case err := <-httpErrCh:
			return fmt.Errorf("http server: %w", err)
		}

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpServer.Shutdown(shutdownCtx)
	}

	s.dns.Shutdown()
	s.geoip.Close()
	log.Println("server shutdown complete")
	return nil
}
