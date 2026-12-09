package main

import (
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/KabirSinghBhatia/BitChord/backend/config"
	"github.com/KabirSinghBhatia/BitChord/backend/resolver"
)

func configuredMusicResolver() *resolver.Service {
	return resolver.New(resolver.Options{
		SpotifyClientID:     config.ResolverSpotifyClientID,
		SpotifyClientSecret: config.ResolverSpotifyClientSecret,
		SpotifyMarket:       config.ResolverSpotifyMarket,
		SpotifyOEmbed:       config.ResolverSpotifyOEmbed,
		AppleDeveloperToken: config.ResolverAppleDeveloperToken,
		AppleLookup:         config.ResolverAppleLookup,
		YouTubeAPIKey:       config.ResolverYouTubeAPIKey,
	})
}

func registerMusicResolver(mux *http.ServeMux, service *resolver.Service) {
	limiter := newIPRateLimiter(time.Minute, config.ResolverRatePerMinute, config.RateLimitMaxEntries)
	withLimit := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if !limiter.Allow(clientIP(r)) {
				w.Header().Set("Retry-After", "60")
				jsonError(w, http.StatusTooManyRequests, "rate_limited", "Try again in a minute.")
				return
			}
			if mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mediaType != "application/json" {
				jsonError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Send an application/json body.")
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("POST /api/resolve", withLimit(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			URL string `json:"url"`
		}
		if !decodeBoundedJSONBody(w, r, &input, 8<<10) {
			return
		}
		result, err := service.Resolve(r.Context(), input.URL)
		switch {
		case errors.Is(err, resolver.ErrUnsupportedURL):
			jsonError(w, http.StatusUnprocessableEntity, "unsupported_url", "This music link is not supported.")
		case err != nil:
			jsonError(w, http.StatusUnprocessableEntity, "invalid_url", "Enter a valid music URL.")
		default:
			jsonResponse(w, http.StatusOK, result)
		}
	}))
	mux.HandleFunc("POST /api/resolve/match", withLimit(func(w http.ResponseWriter, r *http.Request) {
		var input resolver.MatchRequest
		if !decodeBoundedJSONBody(w, r, &input, 48<<10) {
			return
		}
		if !validMatchRequest(input) {
			jsonError(w, http.StatusUnprocessableEntity, "invalid_match", "Send catalog metadata and up to 40 valid candidates.")
			return
		}
		jsonResponse(w, http.StatusOK, resolver.Match(input))
	}))
}

func validMatchRequest(input resolver.MatchRequest) bool {
	switch input.Kind {
	case resolver.KindTrack, resolver.KindAlbum, resolver.KindPlaylist, resolver.KindArtist:
	default:
		return false
	}
	if len(input.Candidates) > 40 || strings.TrimSpace(input.Metadata.Title) == "" ||
		!validMatchFields(input.Metadata.Title, input.Metadata.PrimaryArtist, input.Metadata.Album, input.Metadata.FeaturedArtists, input.Metadata.DurationMS) {
		return false
	}
	for _, candidate := range input.Candidates {
		if len(candidate.ID) > 256 || !validMatchFields(candidate.Title, candidate.PrimaryArtist, candidate.Album, candidate.FeaturedArtists, candidate.DurationMS) {
			return false
		}
	}
	return true
}

func validMatchFields(title, artist, album string, featured []string, duration int) bool {
	if len(title) > 2048 || len(artist) > 2048 || len(album) > 2048 || len(featured) > 32 || duration < 0 || duration > 48*60*60*1000 {
		return false
	}
	for _, name := range featured {
		if len(name) > 2048 {
			return false
		}
	}
	return true
}
