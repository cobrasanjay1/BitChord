package resolver

import (
	"errors"
	"strings"
	"testing"
)

func TestParseCatalogLinks(t *testing.T) {
	const spotify = "7qiZfU4dY1lWllzX7mPBI3"
	const video = "dQw4w9WgXcQ"
	tests := []struct {
		name string
		url  string
		want Resource
	}{
		{"Spotify locale and tracking", "http://OPEN.SPOTIFY.COM/intl-de/track/" + spotify + "?si=ignored#ignored",
			Resource{Spotify, KindTrack, spotify, "https://open.spotify.com/track/" + spotify, "", ""}},
		{"Spotify album", "https://open.spotify.com/album/" + spotify + "/",
			Resource{Spotify, KindAlbum, spotify, "https://open.spotify.com/album/" + spotify, "", ""}},
		{"Spotify playlist", "https://open.spotify.com/playlist/" + spotify,
			Resource{Spotify, KindPlaylist, spotify, "https://open.spotify.com/playlist/" + spotify, "", ""}},
		{"Apple Music song in album", "https://music.apple.com/GB/album/discovery/697194953?i=697195462&ls=1",
			Resource{AppleMusic, KindTrack, "697195462", "https://music.apple.com/gb/album/discovery/697194953?i=697195462", "gb", ""}},
		{"Apple Music song", "https://music.apple.com/us/song/one-more-time/697195462",
			Resource{AppleMusic, KindTrack, "697195462", "https://music.apple.com/us/song/one-more-time/697195462", "us", ""}},
		{"Apple Music album", "https://music.apple.com/us/album/discovery/697194953",
			Resource{AppleMusic, KindAlbum, "697194953", "https://music.apple.com/us/album/discovery/697194953", "us", ""}},
		{"Apple Music playlist", "https://music.apple.com/us/playlist/a-playlist/pl.u-12345",
			Resource{AppleMusic, KindPlaylist, "pl.u-12345", "https://music.apple.com/us/playlist/a-playlist/pl.u-12345", "us", ""}},
		{"YouTube Music track over playlist", "https://music.youtube.com/watch?v=" + video + "&list=PL12345&si=ignored",
			Resource{YouTubeMusic, KindTrack, video, "https://music.youtube.com/watch?v=" + video, "", ""}},
		{"YouTube short link", "https://youtu.be/" + video + "?t=18",
			Resource{YouTubeMusic, KindTrack, video, "https://music.youtube.com/watch?v=" + video, "", ""}},
		{"YouTube Music artist", "https://music.youtube.com/channel/UCympz3mFn5IkwKF1iXDFoGA",
			Resource{YouTubeMusic, KindArtist, "UCympz3mFn5IkwKF1iXDFoGA", "https://music.youtube.com/channel/UCympz3mFn5IkwKF1iXDFoGA", "", "UCympz3mFn5IkwKF1iXDFoGA"}},
		{"YouTube Music album list", "https://music.youtube.com/playlist?list=OLAK5uy_123",
			Resource{YouTubeMusic, KindAlbum, "OLAK5uy_123", "https://music.youtube.com/playlist?list=OLAK5uy_123", "", "VLOLAK5uy_123"}},
		{"YouTube Music album page", "https://music.youtube.com/browse/MPREb_Music123",
			Resource{YouTubeMusic, KindAlbum, "MPREb_Music123", "https://music.youtube.com/browse/MPREb_Music123", "", "MPREb_Music123"}},
		{"YouTube Music playlist page", "https://music.youtube.com/browse/VLPL_some-list",
			Resource{YouTubeMusic, KindPlaylist, "PL_some-list", "https://music.youtube.com/playlist?list=PL_some-list", "", "VLPL_some-list"}},
		{"YouTube Music search", "https://music.youtube.com/search?q=One%20More+Time+Daft+Punk",
			Resource{YouTubeMusic, KindSearch, "One More Time Daft Punk", "https://music.youtube.com/search?q=One+More+Time+Daft+Punk", "", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.url)
			if err != nil || got != tt.want {
				t.Fatalf("Parse(%q) = %+v, %v; want %+v", tt.url, got, err, tt.want)
			}
		})
	}
}

func TestParseRejectsInvalidAndUnsupportedLinks(t *testing.T) {
	for _, raw := range []string{
		"", "not a URL", "ftp://open.spotify.com/track/7qiZfU4dY1lWllzX7mPBI3",
		"https://user@music.youtube.com/watch?v=dQw4w9WgXcQ", "https://music.youtube.com:443/watch?v=dQw4w9WgXcQ",
		"https://open.spotify.com/track%2f7qiZfU4dY1lWllzX7mPBI3", "https://open.spotify.com/track/short",
		"https://music.apple.com/us/album/../5", "https://music.apple.com/us/album/songs/5?i=6&i=7",
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ&v=dQw4w9WgXcQ", "https://music.youtube.com/watch?v=short",
		"https://music.youtube.com/search?q=\n" + strings.Repeat("a", MaxURLBytes), "https://music.youtube.com/search?q=%bad%escape",
	} {
		if _, err := Parse(raw); !errors.Is(err, ErrInvalidURL) {
			t.Errorf("Parse(%q) error = %v; want invalid", raw, err)
		}
	}
	for _, raw := range []string{
		"https://open.spotify.com.evil.test/track/7qiZfU4dY1lWllzX7mPBI3", "https://spotify.link/anything",
		"https://open.spotify.com/episode/7qiZfU4dY1lWllzX7mPBI3", "https://music.apple.com/us/station/example",
		"https://bitchord.in/resolve?url=https://youtu.be/dQw4w9WgXcQ", "https://music.youtube.com/browse/FEmusic_home",
	} {
		if _, err := Parse(raw); !errors.Is(err, ErrUnsupportedURL) {
			t.Errorf("Parse(%q) error = %v; want unsupported", raw, err)
		}
	}
}
