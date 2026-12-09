package resolver

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
)

type appleAdapter struct {
	http      *providerHTTP
	token     string
	useLookup bool
}

type appleArtist struct {
	ID         string
	Attributes struct{ Name string }
}

type appleAttributes struct {
	Name             string
	ArtistName       string
	CuratorName      string
	AlbumName        string
	DurationInMillis int
	ReleaseDate      string
	ISRC             string
	Artwork          struct{ URL string }
}

func (a appleAdapter) metadata(ctx context.Context, resource Resource) (Metadata, Reason) {
	metadata, reason := a.catalog(ctx, resource)
	if reason == "" || !a.useLookup || resource.Kind == KindPlaylist {
		return metadata, reason
	}
	metadata, fallback := a.lookup(ctx, resource)
	if fallback == "" {
		return metadata, ""
	}
	return Metadata{}, mergeReason(reason, fallback)
}

func (a appleAdapter) catalog(ctx context.Context, resource Resource) (Metadata, Reason) {
	if a.token == "" {
		return Metadata{}, ReasonUnconfigured
	}
	collection := "songs"
	query := url.Values{"include": {"artists"}}
	switch resource.Kind {
	case KindAlbum:
		collection = "albums"
	case KindPlaylist:
		collection = "playlists"
		query = nil
	}
	target := endpoint("https://api.music.apple.com/v1/catalog/"+resource.Storefront+"/"+collection+"/"+resource.ID, query)
	var response struct {
		Data []struct {
			ID            string
			Attributes    appleAttributes
			Relationships struct {
				Artists struct{ Data []appleArtist }
			}
		}
		Included []appleArtist
	}
	if reason := a.http.get(ctx, target, a.token, &response); reason != "" {
		return Metadata{}, reason
	}
	for _, item := range response.Data {
		if item.ID != resource.ID {
			continue
		}
		attrs := item.Attributes
		if textField(attrs.Name) == "" {
			return Metadata{}, ReasonUpstream
		}
		included := make(map[string]string)
		for _, artist := range response.Included {
			included[artist.ID] = artist.Attributes.Name
		}
		var names []string
		for _, artist := range item.Relationships.Artists.Data {
			name := artist.Attributes.Name
			if name == "" {
				name = included[artist.ID]
			}
			names = append(names, name)
		}
		primary, featured := splitCredits(names)
		if len(names) == 0 || textField(names[0]) == "" {
			// A missing lead relationship must not promote a featured artist.
			primary, featured = attrs.ArtistName, nil
		}
		if resource.Kind == KindPlaylist {
			primary = attrs.CuratorName
		}
		return Metadata{Title: attrs.Name, PrimaryArtist: primary, FeaturedArtists: featured,
			Album: attrs.AlbumName, DurationMS: attrs.DurationInMillis, ReleaseYear: releaseYear(attrs.ReleaseDate),
			ISRC: attrs.ISRC, ArtworkURL: strings.NewReplacer("{w}", "600", "{h}", "600", "{f}", "jpg").Replace(attrs.Artwork.URL)}, ""
	}
	return Metadata{}, ReasonNotFound
}

func (a appleAdapter) lookup(ctx context.Context, resource Resource) (Metadata, Reason) {
	var response struct {
		Results []struct {
			WrapperType     string
			Kind            string
			TrackID         json.Number
			CollectionID    json.Number
			TrackName       string
			ArtistName      string
			CollectionName  string
			TrackTimeMillis int
			ReleaseDate     string
		}
	}
	target := endpoint("https://itunes.apple.com/lookup", url.Values{"id": {resource.ID}, "country": {resource.Storefront}})
	if reason := a.http.get(ctx, target, "", &response); reason != "" {
		return Metadata{}, reason
	}
	for _, item := range response.Results {
		metadata := Metadata{PrimaryArtist: item.ArtistName, ReleaseYear: releaseYear(item.ReleaseDate)}
		switch {
		case resource.Kind == KindTrack && item.WrapperType == "track" && item.Kind == "song" && item.TrackID.String() == resource.ID:
			metadata.Title, metadata.Album, metadata.DurationMS = item.TrackName, item.CollectionName, item.TrackTimeMillis
		case resource.Kind == KindAlbum && item.WrapperType == "collection" && item.CollectionID.String() == resource.ID:
			metadata.Title = item.CollectionName
		default:
			continue
		}
		if textField(metadata.Title) != "" {
			return metadata, ""
		}
	}
	return Metadata{}, ReasonNotFound
}
