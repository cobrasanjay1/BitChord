package resolver

import (
	"slices"
	"testing"
)

func TestMatchTrackPrefersRecordingEvidence(t *testing.T) {
	result := Match(MatchRequest{
		Kind: KindTrack,
		Metadata: Metadata{
			Title: "Don’t Go", PrimaryArtist: "Ａrtist & Band",
			FeaturedArtists: []string{"Guest"}, Album: "In Motion", DurationMS: 210_000,
		},
		Candidates: []Candidate{
			{ID: "live", Title: "Don't Go", PrimaryArtist: "Artist and Band", Album: "Live at Arena", DurationMS: 210_000},
			{ID: "video", Title: "Artist & Band - Don't Go [Official Music Video]", PrimaryArtist: "Artist and Band", DurationMS: 236_000},
			{ID: "audio", Title: "Don't Go (feat. Guest) (Official Audio)", PrimaryArtist: "Artist and Band", Album: "In Motion", DurationMS: 211_000},
			{ID: "cover", Title: "Don't Go (Cover)", PrimaryArtist: "Another Band", DurationMS: 210_000},
			{ID: "other", Title: "Gone", PrimaryArtist: "Artist and Band", DurationMS: 210_000},
		},
	})
	if result.Outcome != "exact" || result.MatchID != "audio" {
		t.Fatalf("expected a confident exact recording, got %+v", result)
	}
	if got := []string{result.Candidates[0].ID, result.Candidates[1].ID, result.Candidates[2].ID}; !slices.Equal(got, []string{"audio", "video", "live"}) {
		t.Errorf("expected official audio ahead of video and live alternatives, got %q", got)
	}
	for _, candidate := range result.Candidates {
		wantVersion := map[string]string{
			"audio": "official_audio", "video": "music_video", "live": "live", "cover": "cover", "other": "original",
		}[candidate.ID]
		if candidate.Version != wantVersion || candidate.Score < 0 || candidate.Score > 100 {
			t.Errorf("unexpected scored candidate %+v (want version %q)", candidate, wantVersion)
		}
	}
}

func TestMatchTrackRetainsAmbiguousEditions(t *testing.T) {
	result := Match(MatchRequest{
		Kind:     KindTrack,
		Metadata: Metadata{Title: "Horizons", PrimaryArtist: "Nomad", DurationMS: 218_000},
		Candidates: []Candidate{
			{ID: "first", Title: "Horizons", PrimaryArtist: "Nomad", Album: "Collection", DurationMS: 218_000},
			{ID: "second", Title: "Horizons", PrimaryArtist: "Nomad", Album: "Horizons", DurationMS: 220_000},
			{ID: "first", Title: "Horizons", PrimaryArtist: "Nomad", Album: "Collection", DurationMS: 218_000},
			{ID: "acoustic", Title: "Horizons (Acoustic)", PrimaryArtist: "Nomad", DurationMS: 218_000},
		},
	})
	if result.Outcome != "ambiguous" || result.MatchID != "" {
		t.Fatalf("close releases must be presented as choices: %+v", result)
	}
	want := []ScoredCandidate{
		{ID: "first", Score: 87, Version: "original"},
		{ID: "second", Score: 87, Version: "original"},
		{ID: "acoustic", Score: 74, Version: "acoustic"},
	}
	if !slices.Equal(result.Candidates, want) {
		t.Errorf("expected stable, deduplicated alternatives %v, got %v", want, result.Candidates)
	}
}

func TestMatchTrackDoesNotAutoSelectDifferentTakes(t *testing.T) {
	const title = "Morning"
	source := Metadata{Title: title, PrimaryArtist: "Daylight", DurationMS: 180_000}
	tests := []struct {
		name      string
		source    Metadata
		candidate Candidate
		version   string
	}{
		{"different remix", Metadata{Title: "Morning (North Remix)", PrimaryArtist: "Daylight"}, Candidate{Title: "Morning (South Remix)", PrimaryArtist: "Daylight"}, "remix"},
		{"original for a remix", Metadata{Title: "Morning (North Remix)", PrimaryArtist: "Daylight"}, Candidate{Title: title, PrimaryArtist: "Daylight"}, "original"},
		{"remix for an original", source, Candidate{Title: "Morning - South Remix", PrimaryArtist: "Daylight", DurationMS: 180_000}, "remix"},
		{"live edition", source, Candidate{Title: title, PrimaryArtist: "Daylight", Album: "Coliseum (Live)", DurationMS: 180_000}, "live"},
		{"acoustic edition", source, Candidate{Title: "Morning [Acoustic]", PrimaryArtist: "Daylight", DurationMS: 180_000}, "acoustic"},
		{"instrumental edition", source, Candidate{Title: "Morning Instrumental", PrimaryArtist: "Daylight", DurationMS: 180_000}, "other"},
		{"music video without official evidence", source, Candidate{Title: title, PrimaryArtist: "Daylight", Version: "music_video", DurationMS: 180_000}, "music_video"},
		{"longer recording", source, Candidate{Title: title, PrimaryArtist: "Daylight", DurationMS: 192_001}, "original"},
		{"a different singer", source, Candidate{Title: title, PrimaryArtist: "Nightfall", DurationMS: 180_000}, "original"},
		{"different title part", Metadata{Title: "Morning (Part. 1)", PrimaryArtist: "Daylight"}, Candidate{Title: "Morning (Part. 2)", PrimaryArtist: "Daylight"}, "original"},
		{"literal from subtitle", Metadata{Title: "Morning (From Home)", PrimaryArtist: "Daylight"}, Candidate{Title: title, PrimaryArtist: "Daylight"}, "original"},
		{"different guest", Metadata{Title: "Morning (feat. Sunrise)", PrimaryArtist: "Daylight"}, Candidate{Title: "Morning (feat. First Light)", PrimaryArtist: "Daylight"}, "original"},
		{"different feature credits", Metadata{Title: title, PrimaryArtist: "Daylight", FeaturedArtists: []string{"Sunrise"}}, Candidate{Title: title, PrimaryArtist: "Daylight", FeaturedArtists: []string{"First Light"}}, "original"},
		{"placeholder artist", Metadata{Title: title, PrimaryArtist: "Unknown artist"}, Candidate{Title: title, PrimaryArtist: "Unknown Artist"}, "original"},
		{"title only", Metadata{Title: title}, Candidate{Title: title, PrimaryArtist: "Daylight"}, "original"},
		{"no title", Metadata{PrimaryArtist: "Daylight"}, Candidate{Title: title, PrimaryArtist: "Daylight"}, "original"},
		{"unrelated search result", source, Candidate{Title: "Evening", PrimaryArtist: "Daylight"}, "original"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.candidate.ID = "row"
			result := Match(MatchRequest{Kind: KindTrack, Metadata: test.source, Candidates: []Candidate{test.candidate}})
			if result.Outcome != "fallback" || result.MatchID != "" || len(result.Candidates) != 1 {
				t.Fatalf("expected the manual result, got %+v", result)
			}
			if got := result.Candidates[0]; got.Version != test.version || got.Score >= 75 {
				t.Errorf("expected fallback version %q below threshold, got %+v", test.version, got)
			}
		})
	}
}

func TestMatchTrackAcceptsRequestedVersionAndVerifiedVideo(t *testing.T) {
	tests := []struct {
		name      string
		source    Metadata
		candidate Candidate
		version   string
	}{
		{
			name:      "same remix",
			source:    Metadata{Title: "Morning (North Remix)", PrimaryArtist: "Daylight"},
			candidate: Candidate{Title: "Morning - North Remix (Official Audio)", PrimaryArtist: "Daylight"},
			version:   "remix",
		},
		{
			name:      "verified video allows intro",
			source:    Metadata{Title: "Morning", PrimaryArtist: "Daylight", DurationMS: 180_000},
			candidate: Candidate{Title: "Morning", PrimaryArtist: "Daylight", DurationMS: 210_000, Version: "music_video", Official: true},
			version:   "music_video",
		},
		{
			name:      "featuring credit in title",
			source:    Metadata{Title: "O Mundo É Mal", PrimaryArtist: "Djonga", FeaturedArtists: []string{"Clara Lima"}},
			candidate: Candidate{Title: "O Mundo É Mal (part. Clara Lima)", PrimaryArtist: "Djonga"},
			version:   "original",
		},
		{
			name:      "soundtrack packaging",
			source:    Metadata{Title: "Morning (From \"A New Day\")", PrimaryArtist: "Daylight"},
			candidate: Candidate{Title: "Morning", PrimaryArtist: "Daylight"},
			version:   "original",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.candidate.ID = "row"
			result := Match(MatchRequest{Kind: KindTrack, Metadata: test.source, Candidates: []Candidate{test.candidate}})
			if result.Outcome != "exact" || result.MatchID != "row" || result.Candidates[0].Version != test.version {
				t.Fatalf("expected a matching %s, got %+v", test.version, result)
			}
		})
	}
}

func TestMatchTrackUsesValidISRC(t *testing.T) {
	source := Metadata{
		Title: "Daybreak", PrimaryArtist: "Daylight", ISRC: "US-ABC-24-12345",
		Album: "Morning", DurationMS: 200_000, FeaturedArtists: []string{"Noon"},
	}
	candidates := []Candidate{
		{ID: "different", Title: "Daybreak", PrimaryArtist: "Daylight", ISRC: "USABC2412346"},
		{ID: "recording", Title: "Dawn", PrimaryArtist: "D L", ISRC: "usabc2412345"},
		{ID: "similar", Title: "Daybreak (Official Audio)", PrimaryArtist: "Daylight", Album: "Morning", DurationMS: 200_000, FeaturedArtists: []string{"Noon"}},
	}
	result := Match(MatchRequest{Kind: KindTrack, Metadata: source, Candidates: candidates})
	if result.Outcome != "exact" || result.MatchID != "recording" || result.Candidates[0].Score != 100 || result.Candidates[2].Score >= 75 {
		t.Fatalf("expected the identical recording code to win against similar metadata and a conflicting code: %+v", result)
	}

	source.ISRC, candidates[1].ISRC = "invalid", "invalid"
	result = Match(MatchRequest{Kind: KindTrack, Metadata: source, Candidates: candidates[1:2]})
	if result.Outcome != "fallback" {
		t.Fatalf("identical malformed codes are not evidence: %+v", result)
	}
}

func TestMatchCollections(t *testing.T) {
	metadata := Metadata{Title: "Star Shape", PrimaryArtist: "BitChord"}
	candidates := []Candidate{
		{ID: "other-owner", Title: "Star Shape", PrimaryArtist: "Another"},
		{ID: "same-owner", Title: "Star Shape", PrimaryArtist: "BitChord"},
	}
	for _, kind := range []Kind{KindAlbum, KindPlaylist} {
		if got := Match(MatchRequest{Kind: kind, Metadata: metadata, Candidates: candidates}); got.Outcome != "exact" || got.MatchID != "same-owner" {
			t.Errorf("%s should require an exact name and curator or artist, got %+v", kind, got)
		}
		if got := Match(MatchRequest{Kind: kind, Metadata: Metadata{Title: metadata.Title}, Candidates: candidates}); got.Outcome != "fallback" {
			t.Errorf("%s with no curator or artist should require user choice, got %+v", kind, got)
		}
	}
	if got := Match(MatchRequest{Kind: KindArtist, Metadata: metadata, Candidates: candidates}); got.Outcome != "ambiguous" {
		t.Errorf("artist name collisions should require user choice, got %+v", got)
	}
}

func TestMatchEmptyResults(t *testing.T) {
	got := Match(MatchRequest{Kind: KindTrack, Metadata: Metadata{Title: "Morning", PrimaryArtist: "Daylight"}})
	if got.Outcome != "fallback" || got.MatchID != "" || got.Candidates == nil || len(got.Candidates) != 0 {
		t.Errorf("empty search requires fallback with an empty array, got %+v", got)
	}
}
