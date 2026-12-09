package resolver

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type spotifyAdapter struct {
	http               *providerHTTP
	id, secret, market string
	oembed             bool

	mu         sync.Mutex
	token      string
	expires    time.Time
	retryAt    time.Time
	tokenError Reason
}

func (a *spotifyAdapter) accessToken(ctx context.Context) (string, Reason) {
	if a.id == "" || a.secret == "" {
		return "", ReasonUnconfigured
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if now.Before(a.expires) {
		return a.token, ""
	}
	if now.Before(a.retryAt) {
		return "", a.tokenError
	}
	var response struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	credentials := base64.StdEncoding.EncodeToString([]byte(a.id + ":" + a.secret))
	headers := http.Header{
		"Authorization": {"Basic " + credentials},
		"Content-Type":  {"application/x-www-form-urlencoded"},
	}
	reason := a.http.request(ctx, http.MethodPost, "https://accounts.spotify.com/api/token",
		"grant_type=client_credentials", headers, &response)
	if reason == "" && response.AccessToken == "" {
		reason = ReasonUpstream
	}
	if reason != "" {
		a.retryAt, a.tokenError = time.Now().Add(5*time.Second), reason
		return "", reason
	}
	a.token = response.AccessToken
	if response.ExpiresIn > 30 && response.ExpiresIn <= 24*60*60 {
		a.expires = now.Add(time.Duration(response.ExpiresIn-30) * time.Second)
	}
	return a.token, ""
}

type spotifyImage struct {
	URL string
}

type spotifyAlbum struct {
	Name        string
	ReleaseDate string `json:"release_date"`
	Images      []spotifyImage
}

type spotifyCatalogItem struct {
	Artists     []struct{ Name string }
	Album       spotifyAlbum
	DurationMS  int                   `json:"duration_ms"`
	ExternalIDs struct{ ISRC string } `json:"external_ids"`
	Owner       struct {
		Name string `json:"display_name"`
	}
	spotifyAlbum
}

func (a *spotifyAdapter) metadata(ctx context.Context, resource Resource) (Metadata, Reason) {
	metadata, reason := a.catalog(ctx, resource)
	if reason == "" || !a.oembed {
		return metadata, reason
	}
	var embed struct {
		Title     string
		Thumbnail string `json:"thumbnail_url"`
	}
	target := endpoint("https://open.spotify.com/oembed", url.Values{"url": {resource.CanonicalURL}})
	fallback := a.http.get(ctx, target, "", &embed)
	if fallback == "" && textField(embed.Title) != "" {
		// The documented oEmbed response supplies a title and thumbnail; its
		// iframe HTML is unnecessary for identifying a track.
		return Metadata{Title: embed.Title, ArtworkURL: embed.Thumbnail}, reason
	}
	if fallback == "" {
		fallback = ReasonNotFound
	}
	return Metadata{}, mergeReason(reason, fallback)
}

func (a *spotifyAdapter) catalog(ctx context.Context, resource Resource) (Metadata, Reason) {
	token, reason := a.accessToken(ctx)
	if reason != "" {
		return Metadata{}, reason
	}
	query := url.Values{"market": {a.market}}
	if resource.Kind == KindPlaylist {
		query.Set("fields", "name,owner(display_name),images")
	}
	target := endpoint("https://api.spotify.com/v1/"+string(resource.Kind)+"s/"+resource.ID, query)
	var item spotifyCatalogItem
	if reason := a.http.get(ctx, target, token, &item); reason != "" {
		return Metadata{}, reason
	}
	if textField(item.Name) == "" {
		return Metadata{}, ReasonUpstream
	}
	names := make([]string, 0, len(item.Artists))
	for _, artist := range item.Artists {
		names = append(names, artist.Name)
	}
	primary, featured := splitCredits(names)
	metadata := Metadata{Title: item.Name, PrimaryArtist: primary, FeaturedArtists: featured}
	if resource.Kind == KindTrack {
		metadata.Album = item.Album.Name
		metadata.DurationMS = item.DurationMS
		metadata.ISRC = item.ExternalIDs.ISRC
		metadata.ReleaseYear = releaseYear(item.Album.ReleaseDate)
		metadata.ArtworkURL = firstSpotifyImage(item.Album.Images)
	} else {
		metadata.ReleaseYear = releaseYear(item.ReleaseDate)
		metadata.ArtworkURL = firstSpotifyImage(item.Images)
		if resource.Kind == KindPlaylist {
			metadata.PrimaryArtist = item.Owner.Name
		}
	}
	return metadata, ""
}

func firstSpotifyImage(images []spotifyImage) string {
	for _, image := range images {
		if valid := artworkURL(image.URL); valid != "" {
			return valid
		}
	}
	return ""
}
