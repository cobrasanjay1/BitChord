package resolver

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

type Provider string

const (
	Spotify      Provider = "spotify"
	AppleMusic   Provider = "apple_music"
	YouTubeMusic Provider = "youtube_music"
)

type Kind string

const (
	KindTrack    Kind = "track"
	KindAlbum    Kind = "album"
	KindPlaylist Kind = "playlist"
	KindArtist   Kind = "artist"
	KindSearch   Kind = "search"
)

type Resource struct {
	Provider     Provider `json:"provider"`
	Kind         Kind     `json:"kind"`
	ID           string   `json:"id"`
	CanonicalURL string   `json:"canonicalUrl"`
	Storefront   string   `json:"storefront,omitempty"`
	BrowseID     string   `json:"browseId,omitempty"`
}

type Metadata struct {
	Title           string   `json:"title"`
	PrimaryArtist   string   `json:"primaryArtist,omitempty"`
	FeaturedArtists []string `json:"featuredArtists,omitempty"`
	Album           string   `json:"album,omitempty"`
	DurationMS      int      `json:"durationMs,omitempty"`
	ReleaseYear     int      `json:"releaseYear,omitempty"`
	ISRC            string   `json:"isrc,omitempty"`
	ArtworkURL      string   `json:"artworkUrl,omitempty"`
	Version         string   `json:"version,omitempty"`
}

const MaxURLBytes = 2048

var (
	ErrInvalidURL     = errors.New("invalid music URL")
	ErrUnsupportedURL = errors.New("unsupported music URL")
	spotifyID         = regexp.MustCompile(`^[A-Za-z0-9]{22}$`)
	spotifyLocale     = regexp.MustCompile(`^intl-[a-zA-Z]{2}(-[a-zA-Z]{2})?$`)
	appleStorefront   = regexp.MustCompile(`^[a-zA-Z]{2}$`)
	appleID           = regexp.MustCompile(`^[0-9]{1,20}$`)
	applePlaylistID   = regexp.MustCompile(`^pl\.[A-Za-z0-9_-]{1,125}$`)
	youtubeVideoID    = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	youtubeListID     = regexp.MustCompile(`^[A-Za-z0-9_-]{2,128}$`)
)

// Parse turns a public link into a catalog identity without requesting the URL.
func Parse(raw string) (Resource, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > MaxURLBytes || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return Resource{}, ErrInvalidURL
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Host != u.Hostname() {
		return Resource{}, ErrInvalidURL
	}
	path := strings.ToLower(u.EscapedPath())
	if strings.Contains(path, "%2f") || strings.Contains(path, "%5c") || strings.Contains(u.Path, "\\") || strings.IndexFunc(u.Path, unicode.IsControl) >= 0 {
		return Resource{}, ErrInvalidURL
	}
	var segments []string
	if path := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/"); path != "" {
		segments = strings.Split(path, "/")
		for _, segment := range segments {
			if segment == "" || segment == "." || segment == ".." {
				return Resource{}, ErrInvalidURL
			}
		}
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Resource{}, ErrInvalidURL
	}
	switch host := strings.ToLower(u.Host); host {
	case "open.spotify.com":
		return parseSpotify(segments)
	case "music.apple.com":
		return parseApple(segments, query)
	case "music.youtube.com", "www.youtube.com", "youtube.com", "m.youtube.com", "youtu.be":
		return parseYouTube(host, segments, query)
	default:
		return Resource{}, ErrUnsupportedURL
	}
}

func parseSpotify(segments []string) (Resource, error) {
	if len(segments) > 0 && (spotifyLocale.MatchString(segments[0]) || segments[0] == "embed") {
		segments = segments[1:]
	}
	if len(segments) == 0 {
		return Resource{}, ErrUnsupportedURL
	}
	kind := Kind(segments[0])
	if kind != KindTrack && kind != KindAlbum && kind != KindPlaylist {
		return Resource{}, ErrUnsupportedURL
	}
	if len(segments) != 2 || !spotifyID.MatchString(segments[1]) {
		return Resource{}, ErrInvalidURL
	}
	return Resource{
		Provider: Spotify, Kind: kind, ID: segments[1],
		CanonicalURL: canonicalURL("open.spotify.com", "/"+strings.Join(segments, "/"), nil),
	}, nil
}

func parseApple(segments []string, query url.Values) (Resource, error) {
	storefront := "us"
	if len(segments) > 0 && appleStorefront.MatchString(segments[0]) {
		storefront = strings.ToLower(segments[0])
		segments = segments[1:]
	}
	if len(segments) == 0 {
		return Resource{}, ErrUnsupportedURL
	}
	var kind Kind
	switch segments[0] {
	case "song":
		kind = KindTrack
	case "album":
		kind = KindAlbum
	case "playlist":
		kind = KindPlaylist
	default:
		return Resource{}, ErrUnsupportedURL
	}
	if len(segments) < 2 || len(segments) > 3 {
		return Resource{}, ErrInvalidURL
	}
	id := segments[len(segments)-1]
	if kind == KindPlaylist && !applePlaylistID.MatchString(id) || kind != KindPlaylist && !appleID.MatchString(id) {
		return Resource{}, ErrInvalidURL
	}
	var params url.Values
	if tracks := query["i"]; kind == KindAlbum && len(tracks) > 0 {
		if len(tracks) != 1 || !appleID.MatchString(tracks[0]) {
			return Resource{}, ErrInvalidURL
		}
		kind, id = KindTrack, tracks[0]
		params = url.Values{"i": {id}}
	}
	return Resource{
		Provider: AppleMusic, Kind: kind, ID: id, Storefront: storefront,
		CanonicalURL: canonicalURL("music.apple.com", "/"+storefront+"/"+strings.Join(segments, "/"), params),
	}, nil
}

func parseYouTube(host string, segments []string, query url.Values) (Resource, error) {
	if len(segments) == 0 {
		return Resource{}, ErrUnsupportedURL
	}
	if host == "youtu.be" {
		if len(segments) != 1 {
			return Resource{}, ErrInvalidURL
		}
		return youtubeTrack(segments[0])
	}
	switch segments[0] {
	case "watch":
		if len(segments) != 1 || len(query["v"]) > 1 {
			return Resource{}, ErrInvalidURL
		}
		if query.Get("v") != "" {
			return youtubeTrack(query.Get("v"))
		}
		fallthrough
	case "playlist":
		if len(segments) != 1 || len(query["list"]) != 1 {
			return Resource{}, ErrInvalidURL
		}
		return youtubeCollection(query.Get("list"))
	case "shorts", "embed", "v":
		if len(segments) != 2 {
			return Resource{}, ErrInvalidURL
		}
		return youtubeTrack(segments[1])
	case "browse", "channel":
		if len(segments) != 2 || !youtubeListID.MatchString(segments[1]) {
			return Resource{}, ErrInvalidURL
		}
		id := segments[1]
		switch {
		case strings.HasPrefix(id, "UC") && len(id) > 2:
			return Resource{Provider: YouTubeMusic, Kind: KindArtist, ID: id, BrowseID: id,
				CanonicalURL: canonicalURL("music.youtube.com", "/channel/"+id, nil)}, nil
		case segments[0] == "browse" && strings.HasPrefix(id, "MPRE") && len(id) > 4:
			return Resource{Provider: YouTubeMusic, Kind: KindAlbum, ID: id, BrowseID: id,
				CanonicalURL: canonicalURL("music.youtube.com", "/browse/"+id, nil)}, nil
		case segments[0] == "browse" && strings.HasPrefix(id, "VL"):
			return youtubeCollection(id)
		default:
			return Resource{}, ErrUnsupportedURL
		}
	case "search", "results":
		param := "q"
		if segments[0] == "results" {
			param = "search_query"
		}
		q := strings.Join(strings.Fields(query.Get(param)), " ")
		if len(segments) != 1 || len(query[param]) != 1 || len(q) == 0 || len(q) > 512 || strings.IndexFunc(q, unicode.IsControl) >= 0 {
			return Resource{}, ErrInvalidURL
		}
		return Resource{Provider: YouTubeMusic, Kind: KindSearch, ID: q,
			CanonicalURL: canonicalURL("music.youtube.com", "/search", url.Values{"q": {q}})}, nil
	default:
		return Resource{}, ErrUnsupportedURL
	}
}

func youtubeTrack(id string) (Resource, error) {
	if !youtubeVideoID.MatchString(id) {
		return Resource{}, ErrInvalidURL
	}
	return Resource{Provider: YouTubeMusic, Kind: KindTrack, ID: id,
		CanonicalURL: canonicalURL("music.youtube.com", "/watch", url.Values{"v": {id}})}, nil
}

func youtubeCollection(id string) (Resource, error) {
	id = strings.TrimPrefix(id, "VL")
	if !youtubeListID.MatchString(id) {
		return Resource{}, ErrInvalidURL
	}
	kind := KindPlaylist
	if strings.HasPrefix(id, "OLAK5uy_") {
		kind = KindAlbum
	}
	return Resource{Provider: YouTubeMusic, Kind: kind, ID: id, BrowseID: "VL" + id,
		CanonicalURL: canonicalURL("music.youtube.com", "/playlist", url.Values{"list": {id}})}, nil
}

func canonicalURL(host, path string, query url.Values) string {
	u := url.URL{Scheme: "https", Host: host, Path: path, RawQuery: query.Encode()}
	return u.String()
}
