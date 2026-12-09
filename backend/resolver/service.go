package resolver

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"
)

type Resolution struct {
	Resource
	Status   string    `json:"status"`
	Reason   Reason    `json:"reason,omitempty"`
	Metadata *Metadata `json:"metadata,omitempty"`
	Query    string    `json:"query"`
}

type resourceKey struct {
	provider   Provider
	kind       Kind
	id         string
	storefront string
}

type lookupResult struct {
	metadata Metadata
	reason   Reason
}

type pendingLookup struct {
	done   chan struct{}
	result lookupResult
}

type cachedLookup struct {
	result  lookupResult
	expires time.Time
}

const (
	maxCachedLookups = 1024
	maxLiveLookups   = 32
	lookupTimeout    = 9 * time.Second
)

type Service struct {
	adapters map[Provider]adapter
	mu       sync.Mutex
	cache    map[resourceKey]cachedLookup
	inFlight map[resourceKey]*pendingLookup
}

func New(options Options) *Service {
	return newService(providerAdapters(options, newProviderHTTP(nil)))
}

func newService(adapters map[Provider]adapter) *Service {
	return &Service{adapters: adapters, cache: make(map[resourceKey]cachedLookup), inFlight: make(map[resourceKey]*pendingLookup)}
}

func (s *Service) Resolve(ctx context.Context, raw string) (Resolution, error) {
	resource, err := Parse(raw)
	if err != nil {
		return Resolution{}, err
	}
	if resource.Kind == KindSearch {
		return Resolution{Resource: resource, Status: "resolved", Query: resource.ID}, nil
	}
	result := s.lookup(ctx, resource)
	resolved := Resolution{Resource: resource, Status: "unavailable", Reason: result.reason}
	if result.metadata.Title != "" {
		resolved.Metadata = &result.metadata
		resolved.Status = "resolved"
		if resource.Kind != KindArtist && result.metadata.PrimaryArtist == "" {
			resolved.Status = "partial"
		}
		resolved.Query = strings.TrimSpace(result.metadata.Title + " " + result.metadata.PrimaryArtist)
	}
	return resolved, nil
}

func (s *Service) lookup(ctx context.Context, resource Resource) lookupResult {
	if ctx.Err() != nil {
		return lookupResult{reason: ReasonUpstream}
	}
	key := resourceKey{resource.Provider, resource.Kind, resource.ID, resource.Storefront}
	s.mu.Lock()
	if cached, ok := s.cache[key]; ok {
		if time.Now().Before(cached.expires) {
			s.mu.Unlock()
			return cached.result
		}
		delete(s.cache, key)
	}
	pending := s.inFlight[key]
	if pending == nil {
		if len(s.inFlight) >= maxLiveLookups {
			s.mu.Unlock()
			return lookupResult{reason: ReasonRateLimited}
		}
		pending = &pendingLookup{done: make(chan struct{})}
		s.inFlight[key] = pending
		go s.fetch(resource, key, pending)
	}
	s.mu.Unlock()
	select {
	case <-pending.done:
		return pending.result
	case <-ctx.Done():
		return lookupResult{reason: ReasonUpstream}
	}
}

func (s *Service) fetch(resource Resource, key resourceKey, pending *pendingLookup) {
	// A disconnected browser must not cancel the lookup for duplicate callers.
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	var result lookupResult
	if find := s.adapters[resource.Provider]; find != nil {
		result.metadata, result.reason = find(ctx, resource)
		result.metadata = result.metadata.normalized()
	} else {
		result.reason = ReasonUnconfigured
	}
	if result.reason == ReasonUpstream || result.reason == ReasonRateLimited {
		log.Printf("music resolver provider=%s kind=%s outcome=%s", resource.Provider, resource.Kind, result.reason)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if ttl := cacheTTL(result); ttl > 0 {
		now := time.Now()
		s.evict(now)
		s.cache[key] = cachedLookup{result, now.Add(ttl)}
	}
	pending.result = result
	delete(s.inFlight, key)
	close(pending.done)
}

func cacheTTL(result lookupResult) time.Duration {
	switch result.reason {
	case ReasonRateLimited, ReasonUpstream:
		if result.metadata.Title != "" {
			// Keep a successful fallback briefly while the primary catalog recovers.
			return 30 * time.Second
		}
		return 0
	case ReasonNotFound:
		return time.Minute
	}
	if result.metadata.Title != "" {
		return 15 * time.Minute
	}
	return time.Minute
}

func (s *Service) evict(now time.Time) {
	if len(s.cache) < maxCachedLookups {
		return
	}
	var oldestKey resourceKey
	var oldest time.Time
	for key, entry := range s.cache {
		if !entry.expires.After(now) {
			delete(s.cache, key)
		} else if oldest.IsZero() || entry.expires.Before(oldest) {
			oldestKey, oldest = key, entry.expires
		}
	}
	if len(s.cache) >= maxCachedLookups {
		delete(s.cache, oldestKey)
	}
}
