package resolver

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	versionOriginal      = "original"
	versionOfficialAudio = "official_audio"
	versionMusicVideo    = "music_video"
	versionLive          = "live"
	versionRemix         = "remix"
	versionCover         = "cover"
	versionAcoustic      = "acoustic"
	versionOther         = "other"
)

type matchTitle struct {
	core          string
	format        string
	officialVideo bool
	take          string
	takes         []string
	featured      []string
}

func (title matchTitle) version() string {
	if title.take != "" {
		return title.take
	}
	if title.format != "" {
		return title.format
	}
	return versionOriginal
}

var (
	bracketedTitleLabel = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]|【[^【】]*】|「[^「」]*」`)
	dashedTitleLabel    = regexp.MustCompile(`\s+[-–—|]+\s+`)
	trailingTitleLabel  = regexp.MustCompile(`(?i)\s+(official (?:music )?(?:video|audio)|lyric video|instrumental|karaoke|a\s?cappella|remix|rmx|remastered)\s*$`)
	trailingTitleCredit = regexp.MustCompile(`(?i)\s+(?:(?:feat(?:uring)?|ft)\.?|part\.)\s+.+$`)
	quotedTitleSource   = regexp.MustCompile(`(?i)^\s*from\s+["'“‘«「『]`)
)

func parseMatchTitle(raw, artist, album, version string, official bool) matchTitle {
	var title matchTitle
	switch version {
	case versionOfficialAudio, versionMusicVideo:
		title.format = version
	case versionLive, versionRemix, versionCover, versionAcoustic, versionOther:
		title.take = version
	}
	title.officialVideo = official && title.format == versionMusicVideo
	raw = strings.Map(foldMatchWidth, raw)
	// Work from the innermost labels. An unknown parenthesis can carry part
	// of the actual song name and remains in the title used for matching.
	for range 2 {
		raw = bracketedTitleLabel.ReplaceAllStringFunc(raw, func(bracket string) string {
			runes := []rune(bracket)
			if title.removeLabel(string(runes[1 : len(runes)-1])) {
				return " "
			}
			return bracket
		})
	}

	parts := dashedTitleLabel.Split(raw, -1)
	if lead := matchArtist(artist); len(parts) > 1 && lead != "" && lead == matchArtist(parts[0]) {
		parts = parts[1:]
	}
	for len(parts) > 1 && title.removeLabel(parts[len(parts)-1]) {
		parts = parts[:len(parts)-1]
	}
	raw = strings.TrimSpace(strings.Join(parts, " "))
	if credit := trailingTitleCredit.FindStringIndex(raw); credit != nil && title.removeLabel(raw[credit[0]:]) {
		raw = raw[:credit[0]]
	}
	for {
		label := trailingTitleLabel.FindStringIndex(raw)
		if label == nil || !title.removeLabel(raw[label[0]:]) {
			break
		}
		raw = raw[:label[0]]
	}
	if len(title.takes) == 0 {
		if label := albumTakeLabel(album); label != "" {
			title.addTake(label, labeledTake(label))
		}
		if title.take != "" && len(title.takes) == 0 {
			title.takes = []string{title.take}
		}
	}
	slices.Sort(title.takes)
	title.takes = slices.Compact(title.takes)
	title.core = matchText(raw)
	return title
}

// removeLabel reports whether an aside describes packaging or a known take.
// Each take keeps its full label, so two named remixes cannot become equivalent
// just because their titles both contain the word "remix".
func (title *matchTitle) removeLabel(raw string) bool {
	label := matchText(raw)
	switch label {
	case "official audio", "official music audio":
		title.setFormat(versionOfficialAudio)
		return true
	case "official video", "official music video", "official hd video", "official hd music video":
		title.setFormat(versionMusicVideo)
		title.officialVideo = title.format == versionMusicVideo
		return true
	case "video", "music video", "lyric video", "visualizer":
		title.setFormat(versionMusicVideo)
		return true
	case "audio", "lyrics", "official lyrics", "hd", "hq", "4k", "album version", "original version", "original mix":
		return true
	}
	for _, prefix := range []string{"feat ", "featuring ", "ft "} {
		if feature, found := strings.CutPrefix(label, prefix); found {
			title.featured = append(title.featured, feature)
			return true
		}
	}
	// "part." is a Portuguese guest credit only when it names someone.
	feature := strings.TrimPrefix(label, "part ")
	first, _ := utf8.DecodeRuneInString(feature)
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "part. ") && unicode.IsLetter(first) {
		title.featured = append(title.featured, feature)
		return true
	}
	switch {
	case quotedTitleSource.MatchString(raw),
		strings.HasPrefix(label, "from the motion picture "),
		strings.HasPrefix(label, "from the original motion picture "),
		strings.HasPrefix(label, "from the film "),
		strings.HasPrefix(label, "from the soundtrack "):
		return true
	}
	if version := labeledTake(label); version != "" {
		title.addTake(label, version)
		return true
	}
	return false
}

func (title *matchTitle) addTake(label, version string) {
	if title.take == "" || title.take == versionOther {
		title.take = version
	}
	title.takes = append(title.takes, label)
}

func (title *matchTitle) setFormat(format string) {
	if title.format == "" {
		title.format = format
	}
}

func albumTakeLabel(album string) string {
	album = strings.Map(foldMatchWidth, album)
	// An expressly marked live or instrumental release is evidence about an
	// otherwise unmarked row. Ordinary words in a release name stay intact.
	for _, bracket := range bracketedTitleLabel.FindAllString(album, -1) {
		if label := matchText(bracket); labeledTake(label) != "" {
			return label
		}
	}
	if parts := dashedTitleLabel.Split(album, -1); len(parts) > 1 {
		if label := matchText(parts[len(parts)-1]); labeledTake(label) != "" {
			return label
		}
	}
	label := matchText(album)
	for _, prefix := range []string{"live at ", "live from ", "live in ", "the acoustic sessions", "acoustic sessions", "instrumental edition", "karaoke version"} {
		if strings.HasPrefix(label, prefix) {
			return label
		}
	}
	return ""
}

var (
	coverLabel     = regexp.MustCompile(`\bcover\b|カバー|歌ってみた|翻唱|커버`)
	remixLabel     = regexp.MustCompile(`\b(remix|remixes|rmx|bootleg|mashup)\b|リミックス|混音|리믹스`)
	liveLabel      = regexp.MustCompile(`\b(live|concert)\b|ライブ|现场|라이브`)
	acousticLabel  = regexp.MustCompile(`\b(acoustic|unplugged)\b|アコースティック`)
	otherTakeLabel = regexp.MustCompile(`\b(instrumental|karaoke|acapella|acappella|a cappella|demo|remaster|remastered|re recorded|sped up|slowed|extended mix|extended edit|extended version|radio edit|radio version|nightcore|clean version|explicit version|reprise)\b|インスト|カラオケ`)
)

func labeledTake(label string) string {
	switch {
	case coverLabel.MatchString(label):
		return versionCover
	case remixLabel.MatchString(label):
		return versionRemix
	case liveLabel.MatchString(label):
		return versionLive
	case acousticLabel.MatchString(label):
		return versionAcoustic
	case otherTakeLabel.MatchString(label):
		return versionOther
	default:
		return ""
	}
}

func matchArtist(artist string) string {
	artist = matchText(artist)
	switch artist {
	case "unknown", "unknown artist", "various artists":
		return ""
	default:
		return artist
	}
}

// Keep letters, numbers and combining marks in any script. Punctuation and
// whitespace separate words, except apostrophes, which commonly vary by catalog.
func matchText(raw string) string {
	folded := strings.Map(func(r rune) rune {
		r = foldMatchWidth(r)
		switch {
		case r == '\'' || r == '’' || r == 'ʼ':
			return -1
		case unicode.IsLetter(r), unicode.IsNumber(r), unicode.IsMark(r), r == '&':
			return unicode.ToLower(r)
		default:
			return ' '
		}
	}, raw)
	return strings.Join(strings.Fields(strings.ReplaceAll(folded, "&", " and ")), " ")
}

func foldMatchWidth(r rune) rune {
	if r >= '！' && r <= '～' {
		return r - '！' + '!'
	}
	if r == '　' {
		return ' '
	}
	return r
}
