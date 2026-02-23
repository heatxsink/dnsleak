package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/heatxsink/dnsleak"
	"golang.org/x/time/rate"
)

// HTTPHandler serves the trigger and results endpoints.
type HTTPHandler struct {
	domain    string
	store     *Store
	geoip     *GeoIP
	rateLimit rate.Limit

	mu       sync.Mutex
	limiters map[string]*rate.Limiter
}

// NewHTTPHandler creates a handler for the given domain with the specified rate limit (req/sec per IP).
func NewHTTPHandler(domain string, store *Store, geoip *GeoIP, ratePerSec float64) *HTTPHandler {
	return &HTTPHandler{
		domain:    domain,
		store:     store,
		geoip:     geoip,
		rateLimit: rate.Limit(ratePerSec),
		limiters:  make(map[string]*rate.Limiter),
	}
}

// TriggerHandler handles wildcard HTTP requests that trigger DNS lookups.
// The test ID is extracted from the Host header: {counter}.{testID}.{domain}
func (h *HTTPHandler) TriggerHandler(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if idx := strings.LastIndex(host, ":"); idx != -1 {
		host = host[:idx]
	}
	host = strings.ToLower(host)

	// Strip domain suffix.
	suffix := "." + h.domain
	if !strings.HasSuffix(host, suffix) {
		w.WriteHeader(http.StatusOK)
		return
	}
	prefix := strings.TrimSuffix(host, suffix)
	labels := strings.Split(prefix, ".")
	if len(labels) != 2 {
		w.WriteHeader(http.StatusOK)
		return
	}

	testID, err := strconv.Atoi(labels[1])
	if err != nil || testID < 1000000 || testID > 9999999 {
		w.WriteHeader(http.StatusOK)
		return
	}

	clientIP := extractClientIP(r)
	h.store.RecordClient(testID, clientIP)
	w.WriteHeader(http.StatusOK)
}

// ResultsHandler returns the test results as a JSON array of dnsleak.DNSResult.
// Path: /dnsleak/test/{id}
func (h *HTTPHandler) ResultsHandler(w http.ResponseWriter, r *http.Request) {
	clientIP := extractClientIP(r)
	if !h.allowRate(clientIP) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	// Parse test ID from path: /dnsleak/test/{id}
	path := strings.TrimPrefix(r.URL.Path, "/dnsleak/test/")
	path = strings.TrimSuffix(path, "/")
	testID, err := strconv.Atoi(path)
	if err != nil || testID < 1000000 || testID > 9999999 {
		http.Error(w, "invalid test ID", http.StatusBadRequest)
		return
	}

	tr := h.store.Get(testID)
	if tr == nil {
		http.Error(w, "test not found", http.StatusNotFound)
		return
	}

	results := h.buildResults(tr)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

func (h *HTTPHandler) buildResults(tr *TestResult) []dnsleak.DNSResult {
	var results []dnsleak.DNSResult

	// Client IP entry.
	if tr.ClientIP != "" {
		ip := net.ParseIP(tr.ClientIP)
		country, countryName, asn := h.geoip.Lookup(ip)
		results = append(results, dnsleak.DNSResult{
			IP:          tr.ClientIP,
			Country:     country,
			CountryName: countryName,
			ASN:         asn,
			Type:        "ip",
		})
	}

	// Resolver entries.
	resolvers := make([]string, 0, len(tr.ResolverIPs))
	for ip := range tr.ResolverIPs {
		resolvers = append(resolvers, ip)
	}
	for _, rip := range resolvers {
		ip := net.ParseIP(rip)
		country, countryName, asn := h.geoip.Lookup(ip)
		results = append(results, dnsleak.DNSResult{
			IP:          rip,
			Country:     country,
			CountryName: countryName,
			ASN:         asn,
			Type:        "dns",
		})
	}

	// Conclusion.
	results = append(results, dnsleak.DNSResult{
		IP:   computeConclusion(resolvers, h.geoip),
		Type: "conclusion",
	})

	return results
}

func computeConclusion(resolvers []string, geoip *GeoIP) string {
	if len(resolvers) == 0 {
		return "No DNS servers found."
	}
	asns := make(map[string]struct{})
	for _, rip := range resolvers {
		ip := net.ParseIP(rip)
		_, _, asn := geoip.Lookup(ip)
		if asn == "" {
			asn = rip
		}
		asns[asn] = struct{}{}
	}
	if len(asns) <= 1 {
		return "Your DNS traffic is safe. No DNS leak detected."
	}
	return fmt.Sprintf("Your DNS traffic may be leaking. Queries answered by %d providers.", len(asns))
}

func extractClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return strings.TrimSpace(xri)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (h *HTTPHandler) allowRate(ip string) bool {
	h.mu.Lock()
	lim, ok := h.limiters[ip]
	if !ok {
		lim = rate.NewLimiter(h.rateLimit, int(h.rateLimit)+1)
		h.limiters[ip] = lim
	}
	h.mu.Unlock()
	return lim.Allow()
}

// RegisterRoutes registers the trigger and results handlers on the given mux.
func (h *HTTPHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/dnsleak/test/", h.ResultsHandler)
	mux.HandleFunc("/", h.TriggerHandler)
}
