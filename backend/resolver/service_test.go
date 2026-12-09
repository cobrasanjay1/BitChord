package resolver

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const spotifyTrackLink = "https://open.spotify.com/track/7qiZfU4dY1lWllzX7mPBI3"

type providerTransport func(*http.Request) (*http.Response, error)

func (f providerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func providerResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func fixtureService(options Options, transport providerTransport) *Service {
	httpClient := newProviderHTTP(&http.Client{Transport: transport})
	return newService(providerAdapters(options, httpClient))
}

func TestSpotifyCatalogMetadataAndTokenReuse(t *testing.T) {
	var tokens atomic.Int32
	service := fixtureService(Options{SpotifyClientID: "test-id", SpotifyClientSecret: "test-secret", SpotifyMarket: "gb"}, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Host {
		case "accounts.spotify.com":
			tokens.Add(1)
			id, secret, ok := req.BasicAuth()
			if req.Method != http.MethodPost || req.URL.Path != "/api/token" || !ok || id != "test-id" || secret != "test-secret" || req.ParseForm() != nil || req.PostForm.Get("grant_type") != "client_credentials" {
				t.Error("invalid Spotify token request")
			}
			return providerResponse(200, `{"access_token":"test-only-token","expires_in":3600}`), nil
		case "api.spotify.com":
			if req.URL.Query().Get("market") != "GB" || req.Header.Get("Authorization") != "Bearer test-only-token" {
				t.Error("invalid Spotify catalog request")
			}
			if strings.Contains(req.URL.Path, "/albums/") {
				return providerResponse(200, `{"name":"Discovery","artists":[{"name":"Daft Punk"}],"release_date":"2001"}`), nil
			}
			return providerResponse(200, `{
				"name":" Example Song ","artists":[{"name":"Lead Artist"},{"name":"Guest"}],"duration_ms":235000,
				"external_ids":{"isrc":"usabc1800001"},"album":{"name":"Example Album","release_date":"2018-07-02",
				"images":[{"url":"https://i.scdn.co/image/example"}]}}`), nil
		default:
			t.Errorf("unexpected request to %s", req.URL.Host)
			return providerResponse(500, ""), nil
		}
	})
	got, err := service.Resolve(t.Context(), spotifyTrackLink)
	if err != nil || got.Status != "resolved" || got.Query != "Example Song Lead Artist" || got.Metadata == nil {
		t.Fatalf("unexpected resolution: %+v, %v", got, err)
	}
	m := got.Metadata
	if m.DurationMS != 235000 || m.ISRC != "USABC1800001" || m.Album != "Example Album" || m.ReleaseYear != 2018 ||
		len(m.FeaturedArtists) != 1 || m.FeaturedArtists[0] != "Guest" || m.ArtworkURL != "https://i.scdn.co/image/example" {
		t.Fatalf("incomplete Spotify metadata: %+v", m)
	}
	album, err := service.Resolve(t.Context(), "https://open.spotify.com/album/2noRn2Aes5aoNVsU6iWThc")
	if err != nil || album.Kind != KindAlbum || album.Query != "Discovery Daft Punk" || tokens.Load() != 1 {
		t.Fatalf("Spotify album or token reuse failure: %+v, %v; %d tokens", album, err, tokens.Load())
	}
}

func TestSpotifyOEmbedReturnsPartialMetadata(t *testing.T) {
	service := fixtureService(Options{SpotifyOEmbed: true}, func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "open.spotify.com" || req.URL.Path != "/oembed" || req.URL.Query().Get("url") != spotifyTrackLink || req.Header.Get("Authorization") != "" {
			t.Error("invalid Spotify oEmbed request")
		}
		return providerResponse(200, `{"title":"Shape of You","thumbnail_url":"https://i.scdn.co/image/sample","html":"unused"}`), nil
	})
	got, err := service.Resolve(t.Context(), spotifyTrackLink+"?si=ignored")
	if err != nil || got.Status != "partial" || got.Reason != ReasonUnconfigured || got.Query != "Shape of You" || got.Metadata == nil || got.Metadata.PrimaryArtist != "" {
		t.Fatalf("unexpected partial resolution: %+v, %v", got, err)
	}
}

func TestAppleMusicCatalogAndLookupFallback(t *testing.T) {
	service := fixtureService(Options{AppleDeveloperToken: "test-token", AppleLookup: true}, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Host {
		case "api.music.apple.com":
			if req.Header.Get("Authorization") != "Bearer test-token" || req.URL.Query().Get("include") != "artists" {
				t.Error("invalid Apple Music catalog request")
			}
			if req.URL.Path == "/v1/catalog/gb/songs/697195462" {
				return providerResponse(200, `{"data":[{"id":"697195462","attributes":{"name":"One More Time",
				"artistName":"Daft Punk & Guest","albumName":"Discovery","durationInMillis":320000,"releaseDate":"2001-03-12",
				"isrc":"GBABC0101234","artwork":{"url":"https://is1-ssl.mzstatic.com/{w}x{h}.{f}"}},
				"relationships":{"artists":{"data":[{"id":"1"},{"id":"2","attributes":{"name":"Guest"}}]}}}],
				"included":[{"id":"1","attributes":{"name":"Daft Punk"}}]}`), nil
			}
			return providerResponse(503, ""), nil
		case "itunes.apple.com":
			if req.URL.Path != "/lookup" || req.URL.Query().Get("country") != "us" || req.Header.Get("Authorization") != "" {
				t.Error("invalid Apple public lookup request")
			}
			return providerResponse(200, `{"results":[
				{"wrapperType":"track","kind":"song","trackId":4111,"trackName":"Other Result"},
				{"wrapperType":"track","kind":"song","trackId":697195462,"trackName":"One More Time","artistName":"Daft Punk",
				"collectionId":697194953,"collectionName":"Discovery","trackTimeMillis":320000,"releaseDate":"2001-03-12T12:00:00Z"}]}`), nil
		default:
			t.Errorf("unexpected request to %s", req.URL.Host)
			return providerResponse(500, ""), nil
		}
	})
	gb, err := service.Resolve(t.Context(), "https://music.apple.com/gb/album/discovery/697194953?i=697195462")
	if err != nil || gb.Query != "One More Time Daft Punk" || gb.Metadata == nil || len(gb.Metadata.FeaturedArtists) != 1 ||
		gb.Metadata.ArtworkURL != "https://is1-ssl.mzstatic.com/600x600.jpg" || gb.Metadata.ISRC != "GBABC0101234" {
		t.Fatalf("Apple Music catalog resolution: %+v, %v", gb, err)
	}
	us, err := service.Resolve(t.Context(), "https://music.apple.com/us/song/one-more-time/697195462")
	if err != nil || us.Status != "resolved" || us.Query != gb.Query || us.Metadata == nil || us.Metadata.DurationMS != 320000 || us.Metadata.ReleaseYear != 2001 {
		t.Fatalf("Apple lookup fallback: %+v, %v", us, err)
	}
}

func TestYouTubeMusicMetadataAndMissingTrack(t *testing.T) {
	service := fixtureService(Options{YouTubeAPIKey: "test-youtube-key"}, func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "www.googleapis.com" || req.URL.Path != "/youtube/v3/videos" || req.URL.Query().Get("key") != "test-youtube-key" {
			t.Error("invalid YouTube data request")
		}
		if req.URL.Query().Get("id") == "dQw4w9WgXcQ" {
			return providerResponse(200, `{"items":[{"id":"dQw4w9WgXcQ","snippet":{"title":"Song","channelTitle":"Artist - Topic"},"contentDetails":{"duration":"PT3M34S"}}]}`), nil
		}
		return providerResponse(200, `{"items":[]}`), nil
	})
	known, err := service.Resolve(t.Context(), "https://youtu.be/dQw4w9WgXcQ")
	if err != nil || known.Query != "Song Artist" || known.Metadata == nil || known.Metadata.DurationMS != 214000 {
		t.Fatalf("YouTube Music resolution: %+v, %v", known, err)
	}
	missing, err := service.Resolve(t.Context(), "https://music.youtube.com/watch?v=abcdefghijk")
	if err != nil || missing.Status != "unavailable" || missing.Reason != ReasonNotFound || missing.ID != "abcdefghijk" || missing.Metadata != nil {
		t.Fatalf("missing YouTube Music track: %+v, %v", missing, err)
	}
}

func TestProviderRateLimitAppliesAcrossResourceIDs(t *testing.T) {
	var seen atomic.Int32
	service := fixtureService(Options{YouTubeAPIKey: "demo"}, func(req *http.Request) (*http.Response, error) {
		seen.Add(1)
		resp := providerResponse(429, "")
		resp.Header.Set("Retry-After", "45")
		return resp, nil
	})
	for _, link := range []string{"https://youtu.be/dQw4w9WgXcQ", "https://youtu.be/abcdefghijk"} {
		got, err := service.Resolve(t.Context(), link)
		if err != nil || got.Reason != ReasonRateLimited || got.Status != "unavailable" {
			t.Fatalf("rate-limited resolution: %+v, %v", got, err)
		}
	}
	if seen.Load() != 1 {
		t.Fatalf("provider called %d times during cooldown", seen.Load())
	}
}

func TestTransientNetworkFailureCanBeRetried(t *testing.T) {
	var requests atomic.Int32
	service := fixtureService(Options{SpotifyOEmbed: true}, func(req *http.Request) (*http.Response, error) {
		if requests.Add(1) == 1 {
			return nil, errors.New("network unavailable")
		}
		return providerResponse(200, `{"title":"A Song"}`), nil
	})
	first, _ := service.Resolve(t.Context(), spotifyTrackLink)
	second, _ := service.Resolve(t.Context(), spotifyTrackLink)
	if first.Reason != ReasonUpstream || first.Query != "" || second.Query != "A Song" || second.Status != "partial" {
		t.Fatalf("transient failure became a persistent resolution: %+v, %+v", first, second)
	}
}

func TestDuplicateRequestsShareLookupAndCacheAcrossAliases(t *testing.T) {
	started := make(chan struct{})
	finish := make(chan struct{})
	var calls atomic.Int32
	service := newService(map[Provider]adapter{YouTubeMusic: func(ctx context.Context, _ Resource) (Metadata, Reason) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-ctx.Done():
			return Metadata{}, ReasonUpstream
		case <-finish:
			return Metadata{Title: "Original Song", PrimaryArtist: "Original Artist"}, ""
		}
	}})
	caller, cancel := context.WithCancel(t.Context())
	cancelled := make(chan struct{})
	go func() {
		defer close(cancelled)
		_, _ = service.Resolve(caller, "https://youtu.be/dQw4w9WgXcQ")
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("lookup did not start")
	}
	cancel()
	<-cancelled
	var wait sync.WaitGroup
	for range 12 {
		wait.Go(func() {
			resolved, err := service.Resolve(t.Context(), "https://music.youtube.com/watch?v=dQw4w9WgXcQ&si=ignored")
			if err != nil || resolved.Query != "Original Song Original Artist" {
				t.Errorf("duplicate lost the original query: %+v, %v", resolved, err)
			}
		})
	}
	close(finish)
	wait.Wait()
	if calls.Load() != 1 {
		t.Fatalf("duplicate lookups made %d calls", calls.Load())
	}
}
