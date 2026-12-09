package resolver

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type youtubeAdapter struct {
	http   *providerHTTP
	apiKey string
}

func (a youtubeAdapter) metadata(ctx context.Context, resource Resource) (Metadata, Reason) {
	if a.apiKey == "" {
		return Metadata{}, ReasonUnconfigured
	}
	collection, part := "videos", "snippet,contentDetails"
	switch resource.Kind {
	case KindAlbum:
		if strings.HasPrefix(resource.ID, "MPRE") {
			return Metadata{}, ""
		}
		fallthrough
	case KindPlaylist:
		collection, part = "playlists", "snippet"
	case KindArtist:
		collection, part = "channels", "snippet"
	}
	query := url.Values{"id": {resource.ID}, "part": {part}, "key": {a.apiKey}}
	target := endpoint("https://www.googleapis.com/youtube/v3/"+collection, query)
	var response struct {
		Items []struct {
			ID      string
			Snippet struct {
				Title        string
				ChannelTitle string
				Thumbnails   map[string]struct{ URL string }
			}
			ContentDetails struct{ Duration string }
		}
	}
	if reason := a.http.get(ctx, target, "", &response); reason != "" {
		return Metadata{}, reason
	}
	for _, item := range response.Items {
		if item.ID != resource.ID || textField(item.Snippet.Title) == "" {
			continue
		}
		metadata := Metadata{Title: item.Snippet.Title}
		for _, size := range []string{"maxres", "standard", "high", "medium", "default"} {
			if image := artworkURL(item.Snippet.Thumbnails[size].URL); image != "" {
				metadata.ArtworkURL = image
				break
			}
		}
		switch resource.Kind {
		case KindPlaylist, KindAlbum:
			metadata.PrimaryArtist = item.Snippet.ChannelTitle
		case KindTrack:
			metadata.DurationMS = videoDuration(item.ContentDetails.Duration)
			// An upload channel does not normally identify the performer. Topic
			// uploads use a channel name YouTube Music assigns to the artist.
			if artist, topic := strings.CutSuffix(item.Snippet.ChannelTitle, " - Topic"); topic {
				metadata.PrimaryArtist = artist
			}
		}
		return metadata, ""
	}
	return Metadata{}, ReasonNotFound
}

var isoVideoDuration = regexp.MustCompile(`^PT(?:(\d{1,4})H)?(?:(\d{1,2})M)?(?:(\d{1,2})S)?$`)

func videoDuration(input string) int {
	parts := isoVideoDuration.FindStringSubmatch(input)
	if parts == nil {
		return 0
	}
	hours, _ := strconv.Atoi(parts[1])
	minutes, _ := strconv.Atoi(parts[2])
	seconds, _ := strconv.Atoi(parts[3])
	// Durations outside the supported track and performance range add no signal.
	if hours >= 48 || minutes >= 60 || seconds >= 60 {
		return 0
	}
	return ((hours*60+minutes)*60 + seconds) * 1000
}
