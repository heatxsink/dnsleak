package server

import (
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"

	"github.com/miekg/dns"
)

// DNSServer answers queries for {counter}.{testID}.{domain} with the server's IP.
type DNSServer struct {
	domain   string // FQDN with trailing dot
	serverIP net.IP
	store    *Store
	udp      *dns.Server
	tcp      *dns.Server
}

// NewDNSServer creates a DNS server listening on addr for the given domain.
func NewDNSServer(domain, serverIP, addr string, store *Store) (*DNSServer, error) {
	ip := net.ParseIP(serverIP)
	if ip == nil {
		return nil, fmt.Errorf("invalid server IP: %s", serverIP)
	}
	// Ensure domain has trailing dot (FQDN).
	if !strings.HasSuffix(domain, ".") {
		domain += "."
	}
	s := &DNSServer{
		domain:   domain,
		serverIP: ip.To4(),
		store:    store,
	}
	mux := dns.NewServeMux()
	mux.HandleFunc(s.domain, s.handleQuery)
	s.udp = &dns.Server{Addr: addr, Net: "udp", Handler: mux}
	s.tcp = &dns.Server{Addr: addr, Net: "tcp", Handler: mux}
	return s, nil
}

func (s *DNSServer) handleQuery(w dns.ResponseWriter, r *dns.Msg) {
	m := new(dns.Msg)
	m.SetReply(r)
	m.Authoritative = true

	for _, q := range r.Question {
		name := strings.ToLower(q.Name)
		if !strings.HasSuffix(name, s.domain) {
			continue
		}

		// Strip the domain suffix to get "counter.testID"
		prefix := strings.TrimSuffix(name, s.domain)
		prefix = strings.TrimSuffix(prefix, ".")
		labels := strings.Split(prefix, ".")
		if len(labels) != 2 {
			continue
		}

		testID, err := strconv.Atoi(labels[1])
		if err != nil || testID < 1000000 || testID > 9999999 {
			continue
		}

		// Record which resolver made this query.
		resolverIP, _, _ := net.SplitHostPort(w.RemoteAddr().String())
		if resolverIP == "" {
			resolverIP = w.RemoteAddr().String()
		}
		s.store.RecordResolver(testID, resolverIP)

		if q.Qtype == dns.TypeA {
			m.Answer = append(m.Answer, &dns.A{
				Hdr: dns.RR_Header{
					Name:   q.Name,
					Rrtype: dns.TypeA,
					Class:  dns.ClassINET,
					Ttl:    0,
				},
				A: s.serverIP,
			})
		}
	}

	if err := w.WriteMsg(m); err != nil {
		log.Printf("dns: write error: %v", err)
	}
}

// ListenAndServe starts both UDP and TCP listeners in goroutines.
func (s *DNSServer) ListenAndServe() error {
	errCh := make(chan error, 2)
	go func() { errCh <- s.udp.ListenAndServe() }()
	go func() { errCh <- s.tcp.ListenAndServe() }()
	return <-errCh
}

// Shutdown gracefully stops both listeners.
func (s *DNSServer) Shutdown() {
	s.udp.Shutdown()
	s.tcp.Shutdown()
}
