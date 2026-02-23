package server

import (
	"context"
	"sync"
	"time"
)

// TestResult holds the client IP and set of resolver IPs for a single test.
type TestResult struct {
	ClientIP    string
	ResolverIPs map[string]struct{}
	CreatedAt   time.Time
}

// Store is a bounded, TTL-evicting in-memory store keyed by test ID.
type Store struct {
	mu         sync.RWMutex
	entries    map[int]*TestResult
	maxEntries int
	entryTTL   time.Duration
}

// NewStore returns a Store with the given capacity and TTL.
func NewStore(maxEntries int, entryTTL time.Duration) *Store {
	return &Store{
		entries:    make(map[int]*TestResult),
		maxEntries: maxEntries,
		entryTTL:   entryTTL,
	}
}

// RecordResolver adds a resolver IP to the test's resolver set, creating the entry if needed.
func (s *Store) RecordResolver(testID int, resolverIP string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tr := s.entries[testID]
	if tr == nil {
		s.ensureCapacity()
		tr = &TestResult{
			ResolverIPs: make(map[string]struct{}),
			CreatedAt:   time.Now(),
		}
		s.entries[testID] = tr
	}
	tr.ResolverIPs[resolverIP] = struct{}{}
}

// RecordClient sets the client IP on the test entry, creating it if needed.
func (s *Store) RecordClient(testID int, clientIP string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tr := s.entries[testID]
	if tr == nil {
		s.ensureCapacity()
		tr = &TestResult{
			ResolverIPs: make(map[string]struct{}),
			CreatedAt:   time.Now(),
		}
		s.entries[testID] = tr
	}
	tr.ClientIP = clientIP
}

// Get returns a deep copy of the TestResult for the given test ID, or nil if not found.
func (s *Store) Get(testID int) *TestResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tr := s.entries[testID]
	if tr == nil {
		return nil
	}
	resolvers := make(map[string]struct{}, len(tr.ResolverIPs))
	for ip := range tr.ResolverIPs {
		resolvers[ip] = struct{}{}
	}
	return &TestResult{
		ClientIP:    tr.ClientIP,
		ResolverIPs: resolvers,
		CreatedAt:   tr.CreatedAt,
	}
}

// ensureCapacity evicts the oldest entry when at capacity. Must be called under write lock.
func (s *Store) ensureCapacity() {
	if len(s.entries) < s.maxEntries {
		return
	}
	var oldestID int
	var oldestTime time.Time
	first := true
	for id, tr := range s.entries {
		if first || tr.CreatedAt.Before(oldestTime) {
			oldestID = id
			oldestTime = tr.CreatedAt
			first = false
		}
	}
	if !first {
		delete(s.entries, oldestID)
	}
}

// StartSweeper launches a background goroutine that deletes entries older than the TTL every 60 seconds.
func (s *Store) StartSweeper(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.sweep()
			}
		}
	}()
}

func (s *Store) sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-s.entryTTL)
	for id, tr := range s.entries {
		if tr.CreatedAt.Before(cutoff) {
			delete(s.entries, id)
		}
	}
}
