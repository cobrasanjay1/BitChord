package resolver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Reason string

const (
	ReasonNotFound     Reason = "not_found"
	ReasonUnconfigured Reason = "unconfigured"
	ReasonRateLimited  Reason = "rate_limited"
	ReasonUpstream     Reason = "upstream"
)

type Options struct {
	SpotifyClientID     string
	SpotifyClientSecret string
	SpotifyMarket       string
	SpotifyOEmbed       bool
	AppleDeveloperToken string
	AppleLookup         bool
	YouTubeAPIKey       string
}

type adapter func(context.Context, Resource) (Metadata, Reason)

func providerAdapters(options Options, upstream *providerHTTP) map[Provider]adapter {
	market := strings.ToUpper(strings.TrimSpace(options.SpotifyMarket))
	if !appleStorefront.MatchString(market) {
		market = "US"
	}
	spotify := &spotifyAdapter{http: upstream, id: options.SpotifyClientID, secret: options.SpotifyClientSecret,
		market: market, oembed: options.SpotifyOEmbed}
	apple := appleAdapter{http: upstream, token: options.AppleDeveloperToken, useLookup: options.AppleLookup}
	youtube := youtubeAdapter{http: upstream, apiKey: options.YouTubeAPIKey}
	return map[Provider]adapter{Spotify: spotify.metadata, AppleMusic: apple.metadata, YouTubeMusic: youtube.metadata}
}

const maxProviderBodyBytes = 1 << 20

// The same HTTP transport and per-host cooldowns are shared by all metadata lookups.
type providerHTTP struct {
	client *http.Client
	mu     sync.Mutex
	retry  map[string]time.Time
}

func newProviderHTTP(client *http.Client) *providerHTTP {
	if client == nil {
		client = &http.Client{
			Timeout: 4 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return &providerHTTP{client: client, retry: make(map[string]time.Time)}
}

func (p *providerHTTP) get(ctx context.Context, target, bearer string, out any) Reason {
	headers := http.Header{}
	if bearer != "" {
		headers.Set("Authorization", "Bearer "+bearer)
	}
	return p.request(ctx, http.MethodGet, target, "", headers, out)
}

func (p *providerHTTP) request(ctx context.Context, method, target, form string, headers http.Header, out any) Reason {
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(form))
	if err != nil || ctx.Err() != nil {
		return ReasonUpstream
	}
	req.Header = headers
	req.Header.Set("Accept", "application/json")
	p.mu.Lock()
	blocked := time.Now().Before(p.retry[req.URL.Host])
	p.mu.Unlock()
	if blocked {
		return ReasonRateLimited
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return ReasonUpstream
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderBodyBytes+1))
		if err != nil || len(body) > maxProviderBodyBytes || json.Unmarshal(body, out) != nil {
			return ReasonUpstream
		}
		return ""
	case http.StatusNotFound, http.StatusGone:
		return ReasonNotFound
	case http.StatusTooManyRequests:
		p.recordCooldown(req.URL.Host, resp.Header.Get("Retry-After"))
		return ReasonRateLimited
	case http.StatusUnauthorized:
		return ReasonUnconfigured
	case http.StatusForbidden:
		if req.URL.Host == "www.googleapis.com" && youtubeQuotaExceeded(resp.Body) {
			p.recordCooldown(req.URL.Host, resp.Header.Get("Retry-After"))
			return ReasonRateLimited
		}
		return ReasonUnconfigured
	default:
		return ReasonUpstream
	}
}

func (p *providerHTTP) recordCooldown(host, retryAfter string) {
	now := time.Now()
	until := now.Add(30 * time.Second)
	if seconds, err := strconv.ParseInt(strings.TrimSpace(retryAfter), 10, 32); err == nil && seconds > 0 {
		until = now.Add(time.Duration(seconds) * time.Second)
	} else if when, err := http.ParseTime(retryAfter); err == nil && when.After(now) {
		until = when
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if until.After(p.retry[host]) {
		p.retry[host] = until
	}
}

func youtubeQuotaExceeded(body io.Reader) bool {
	var response struct {
		Error struct {
			Errors []struct{ Reason string } `json:"errors"`
		} `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(body, 16<<10)).Decode(&response) != nil {
		return false
	}
	for _, item := range response.Error.Errors {
		switch item.Reason {
		case "quotaExceeded", "dailyLimitExceeded", "rateLimitExceeded", "userRateLimitExceeded":
			return true
		}
	}
	return false
}

func endpoint(base string, query url.Values) string {
	if len(query) == 0 {
		return base
	}
	return base + "?" + query.Encode()
}

func releaseYear(date string) int {
	if len(date) >= 4 {
		year, _ := strconv.Atoi(date[:4])
		if year >= 1000 && year <= 9999 {
			return year
		}
	}
	return 0
}

func textField(value string) string {
	// Collapse whitespace from the catalog while retaining the source spelling.
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, value)
	return strings.Join(strings.Fields(clean), " ")
}

func artworkURL(raw string) string {
	u, err := url.Parse(raw)
	if len(raw) <= MaxURLBytes && err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Port() == "" {
		return u.String()
	}
	return ""
}

func splitCredits(names []string) (string, []string) {
	var credits []string
	seen := make(map[string]bool)
	for _, name := range names {
		name = textField(name)
		key := strings.ToLower(name)
		if name != "" && !seen[key] {
			credits = append(credits, name)
			seen[key] = true
		}
	}
	if len(credits) == 0 {
		return "", nil
	}
	return credits[0], credits[1:]
}

func (m Metadata) normalized() Metadata {
	m.Title = textField(m.Title)
	m.PrimaryArtist, m.FeaturedArtists = splitCredits(append([]string{m.PrimaryArtist}, m.FeaturedArtists...))
	m.Album = textField(m.Album)
	m.ISRC = strings.ToUpper(strings.TrimSpace(m.ISRC))
	m.ArtworkURL = artworkURL(m.ArtworkURL)
	if m.DurationMS < 0 {
		m.DurationMS = 0
	}
	return m
}

// A conclusive catalog 404 is more descriptive than a failure of the fallback.
// A provider limit is useful when the fallback can supply only partial metadata.
func mergeReason(primary, fallback Reason) Reason {
	if primary == ReasonRateLimited || fallback == ReasonRateLimited {
		return ReasonRateLimited
	}
	if primary == ReasonNotFound || primary == ReasonUpstream {
		return primary
	}
	return fallback
}
