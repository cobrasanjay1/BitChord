package resolver

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

type Candidate struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	PrimaryArtist   string   `json:"primaryArtist,omitempty"`
	FeaturedArtists []string `json:"featuredArtists,omitempty"`
	Album           string   `json:"album,omitempty"`
	DurationMS      int      `json:"durationMs,omitempty"`
	ISRC            string   `json:"isrc,omitempty"`
	Version         string   `json:"version,omitempty"`
	Official        bool     `json:"official,omitempty"`
}

type MatchRequest struct {
	Kind       Kind        `json:"kind"`
	Metadata   Metadata    `json:"metadata"`
	Candidates []Candidate `json:"candidates"`
}

type MatchResult struct {
	Outcome    string            `json:"outcome"`
	MatchID    string            `json:"matchId,omitempty"`
	Candidates []ScoredCandidate `json:"candidates"`
}

type ScoredCandidate struct {
	ID      string `json:"id"`
	Score   int    `json:"score"`
	Version string `json:"version"`
}

const (
	exactThreshold   = 75
	ambiguityGap     = 5
	recordingIDScore = 100
)

// Match ranks rows from the client's YouTube Music search. A rank only grants
// automatic playback when the recording evidence also clears the exact threshold.
func Match(request MatchRequest) MatchResult {
	source := request.Metadata
	sourceTitle := parseMatchTitle(source.Title, source.PrimaryArtist, source.Album, source.Version, false)
	positions := make(map[string]int, len(request.Candidates))
	result := MatchResult{
		Outcome:    "fallback",
		Candidates: make([]ScoredCandidate, 0, len(request.Candidates)),
	}
	for _, candidate := range request.Candidates {
		if strings.TrimSpace(candidate.ID) == "" {
			continue
		}
		scored := ScoredCandidate{ID: candidate.ID, Version: versionOther}
		if request.Kind == KindTrack {
			title := parseMatchTitle(candidate.Title, candidate.PrimaryArtist, candidate.Album, candidate.Version, candidate.Official)
			scored.Score = scoreTrack(source, sourceTitle, candidate, title)
			scored.Version = title.version()
		} else {
			scored.Score = scoreCollection(request.Kind, source, candidate)
		}
		if position, exists := positions[candidate.ID]; exists {
			if scored.Score > result.Candidates[position].Score {
				result.Candidates[position] = scored
			}
			continue
		}
		positions[candidate.ID] = len(result.Candidates)
		result.Candidates = append(result.Candidates, scored)
	}

	sort.SliceStable(result.Candidates, func(i, j int) bool {
		return result.Candidates[i].Score > result.Candidates[j].Score
	})
	if len(result.Candidates) == 0 || result.Candidates[0].Score < exactThreshold {
		return result
	}
	top := result.Candidates[0]
	if len(result.Candidates) > 1 {
		next := result.Candidates[1]
		if next.Score >= exactThreshold && top.Score-next.Score <= ambiguityGap {
			result.Outcome = "ambiguous"
			return result
		}
	}
	result.Outcome, result.MatchID = "exact", top.ID
	return result
}

func scoreTrack(source Metadata, wanted matchTitle, candidate Candidate, found matchTitle) int {
	wantedISRC, foundISRC := matchISRC(source.ISRC), matchISRC(candidate.ISRC)
	knownISRCPair := wantedISRC != "" && foundISRC != ""
	sameISRC := knownISRCPair && wantedISRC == foundISRC
	sameTitle := wanted.core != "" && wanted.core == found.core
	if !sameISRC && !sameTitle && !relatedMatchTitle(wanted.core, found.core) {
		return 0
	}

	score := 25
	if sameTitle {
		score = 45
	}
	wantedArtist, foundArtist := matchArtist(source.PrimaryArtist), matchArtist(candidate.PrimaryArtist)
	sameArtist := wantedArtist != "" && wantedArtist == foundArtist
	wantedFeatures := matchCredits(append(slices.Clone(source.FeaturedArtists), wanted.featured...))
	foundFeatures := matchCredits(append(slices.Clone(candidate.FeaturedArtists), found.featured...))
	foundCredits := matchCredits(append(foundFeatures, foundArtist))
	sharedFeatures := creditOverlap(wantedFeatures, foundCredits)
	if sameArtist {
		score += 30
	} else if sharedFeatures > 0 || slices.Contains(foundFeatures, wantedArtist) {
		score += 12
	}
	switch {
	case sharedFeatures > 0 && sharedFeatures == len(wantedFeatures):
		score += 4
	case sharedFeatures > 0:
		score += 2
	}

	wantedAlbum, foundAlbum := matchText(source.Album), matchText(candidate.Album)
	if wantedAlbum != "" && foundAlbum != "" {
		if wantedAlbum == foundAlbum {
			score += 6
		} else {
			score -= 3
		}
	}
	switch {
	case found.format == versionOfficialAudio:
		score += 3
	case found.officialVideo:
		score++
	}

	var durationConflict bool
	if source.DurationMS > 0 && candidate.DurationMS > 0 {
		delta := max(source.DurationMS, candidate.DurationMS) - min(source.DurationMS, candidate.DurationMS)
		switch {
		case delta <= 3_000:
			score += 12
		case delta <= 10_000:
			score += 8
		case delta <= 20_000:
			score += 4
		}
		limit := 12_000
		if found.officialVideo {
			limit = 30_000
		}
		durationConflict = delta > limit
	}

	sameTake := slices.Equal(wanted.takes, found.takes)
	ordinaryVideo := found.format == versionMusicVideo && !found.officialVideo
	featureConflict := len(wantedFeatures) > 0 && len(foundFeatures) > 0 && sharedFeatures == 0
	strongIdentity := sameISRC || (sameTitle && sameArtist && !ordinaryVideo && !featureConflict)
	if durationConflict || !sameTake || (knownISRCPair && !sameISRC) || !strongIdentity {
		return min(exactThreshold-1, score)
	}
	if sameISRC {
		return recordingIDScore
	}
	// Keep corroborated metadata outside the ambiguity window of a known
	// recording ID. Two candidates sharing the ID still go to user choice.
	return min(recordingIDScore-ambiguityGap-1, score)
}

func scoreCollection(kind Kind, source Metadata, candidate Candidate) int {
	if kind != KindArtist && kind != KindAlbum && kind != KindPlaylist {
		return 0
	}
	wantedTitle, foundTitle := matchText(source.Title), matchText(candidate.Title)
	if wantedTitle == "" || wantedTitle != foundTitle {
		if relatedMatchTitle(wantedTitle, foundTitle) {
			return 30
		}
		return 0
	}
	owner := matchArtist(source.PrimaryArtist)
	if kind == KindArtist || (owner != "" && owner == matchArtist(candidate.PrimaryArtist)) {
		return 85
	}
	return 60
}

func relatedMatchTitle(wanted, found string) bool {
	if utf8.RuneCountInString(wanted) < 4 || utf8.RuneCountInString(found) < 4 {
		return false
	}
	return strings.Contains(" "+wanted+" ", " "+found+" ") || strings.Contains(" "+found+" ", " "+wanted+" ")
}

func matchCredits(credits []string) []string {
	var names []string
	for _, credit := range credits {
		if name := matchArtist(credit); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

func creditOverlap(a, b []string) int {
	count := 0
	for _, credit := range a {
		if slices.Contains(b, credit) {
			count++
		}
	}
	return count
}

var isrcPattern = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{3}[0-9]{7}$`)

func matchISRC(value string) string {
	value = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(value), "-", ""))
	if !isrcPattern.MatchString(value) {
		return ""
	}
	return value
}
