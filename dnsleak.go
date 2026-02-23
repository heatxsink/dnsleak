package dnsleak

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"sync"
	"time"
)

// DNSResult represents a single result entry from the DNS leak test.
type DNSResult struct {
	IP          string `json:"ip"`
	Country     string `json:"country"`
	CountryName string `json:"country_name"`
	ASN         string `json:"asn"`
	Type        string `json:"type"`
}

// Client performs DNS leak tests against bash.ws.
type Client struct {
	BaseURL     string
	HTTPClient  *http.Client
	Concurrency int
}

// NewClient returns a Client with sensible defaults.
func NewClient() *Client {
	return &Client{
		BaseURL:     "bash.ws",
		HTTPClient:  &http.Client{Timeout: 10 * time.Second},
		Concurrency: 10,
	}
}

// Test runs a full DNS leak test: triggers DNS lookups then fetches results.
func (c *Client) Test(ctx context.Context) ([]DNSResult, error) {
	id, err := c.triggerDNS(ctx)
	if err != nil {
		return nil, err
	}
	return c.fetchResults(ctx, id)
}

func (c *Client) triggerDNS(ctx context.Context) (int, error) {
	subDomain := rand.Intn(8999999) + 1000000
	var wg sync.WaitGroup
	for i := 1; i <= c.Concurrency; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			url := fmt.Sprintf("https://%d.%d.%s", i, subDomain, c.BaseURL)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return
			}
			resp, err := c.HTTPClient.Do(req)
			if err != nil {
				return
			}
			resp.Body.Close()
		}(i)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return subDomain, nil
}

func (c *Client) fetchResults(ctx context.Context, id int) ([]DNSResult, error) {
	url := fmt.Sprintf("https://%s/dnsleak/test/%d?json", c.BaseURL, id)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}
	var results []DNSResult
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		return nil, err
	}
	return results, nil
}
