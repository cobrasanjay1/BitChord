package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KabirSinghBhatia/BitChord/backend/config"
	"github.com/KabirSinghBhatia/BitChord/backend/resolver"
)

func TestMusicResolverRoutes(t *testing.T) {
	mux := http.NewServeMux()
	registerMusicResolver(mux, resolver.New(resolver.Options{}))
	response := resolverPost(mux, "/api/resolve", `{"url":"https://youtu.be/dQw4w9WgXcQ?si=removed"}`)
	var link resolver.Resolution
	if response.Code != 200 || response.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(response.Body.Bytes(), &link) != nil ||
		link.Provider != resolver.YouTubeMusic || link.Kind != resolver.KindTrack || link.ID != "dQw4w9WgXcQ" || link.Reason != resolver.ReasonUnconfigured {
		t.Fatalf("resolve status and payload: %d %s", response.Code, response.Body)
	}
	response = resolverPost(mux, "/api/resolve/match", `{"kind":"track","metadata":{"title":"Title","primaryArtist":"Artist"},"candidates":[
		{"id":"dQw4w9WgXcQ","title":"Title","primaryArtist":"Artist"},
		{"id":"abcdefghijk","title":"Title (Live)","primaryArtist":"Artist"}]}`)
	var matched resolver.MatchResult
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &matched) != nil || matched.Outcome != "exact" || matched.MatchID != "dQw4w9WgXcQ" ||
		len(matched.Candidates) != 2 || matched.Candidates[1].Version != "live" {
		t.Fatalf("match status and payload: %d %s", response.Code, response.Body)
	}
	for _, test := range []struct {
		path, input, code string
	}{
		{"/api/resolve", `{"url":"bad input"}`, "invalid_url"},
		{"/api/resolve", `{"url":"https://example.com/track/123"}`, "unsupported_url"},
		{"/api/resolve/match", `{"kind":"artist","metadata":{}}`, "invalid_match"},
		{"/api/resolve/match", `{"kind":"track","metadata":{"title":"Title"},"candidates":[{"id":"a","durationMs":-2147483648}]}`, "invalid_match"},
	} {
		response := resolverPost(mux, test.path, test.input)
		if response.Code != 422 || !strings.Contains(response.Body.String(), `"error":"`+test.code+`"`) {
			t.Errorf("%s expected %s; got %d %s", test.path, test.code, response.Code, response.Body)
		}
	}
}

func TestMusicResolverRateLimit(t *testing.T) {
	previous := config.ResolverRatePerMinute
	config.ResolverRatePerMinute = 1
	t.Cleanup(func() { config.ResolverRatePerMinute = previous })
	mux := http.NewServeMux()
	registerMusicResolver(mux, resolver.New(resolver.Options{}))
	first := resolverPost(mux, "/api/resolve", `{"url":"https://music.youtube.com/search?q=One+More+Time"}`)
	second := resolverPost(mux, "/api/resolve/match", `{"kind":"track","metadata":{"title":"One More Time"}}`)
	if first.Code != 200 || second.Code != 429 || second.Header().Get("Retry-After") != "60" {
		t.Fatalf("expected shared IP allowance; statuses %d and %d", first.Code, second.Code)
	}
}

func resolverPost(h http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, req)
	return response
}
