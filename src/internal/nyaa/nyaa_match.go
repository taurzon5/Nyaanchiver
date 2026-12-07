package nyaa

import (
	"regexp"
	"slices"
	"strings"
)

// titleTechnicalTokens are tokens found in torrent names that are NOT part of the anime title.
// Only unambiguous technical terms are included to avoid accidentally filtering title words.
// reXJoiner is an "x" or "×" between two words of a title: "Hunter×Hunter", "Hunter x Hunter".
var reXJoiner = regexp.MustCompile(`(?i)[\p{L}\p{N}]\s*×\s*[\p{L}\p{N}]|[\p{L}\p{N}]\s+x\s+[\p{L}\p{N}]`)

var titleTechnicalTokens = map[string]bool{
	// Video codecs
	"hevc": true, "x265": true, "x264": true, "h264": true, "h265": true,
	"av1": true, "xvid": true, "avc": true,
	// Rip sources (multi-char only to avoid ambiguity)
	"bdrip": true, "bdremux": true, "webdl": true, "webrip": true, "hdtv": true, "bluray": true,
	// WEB-DL splits into "web" + "dl" after stripping hyphens; add both
	"web": true, "dl": true, "rip": true,
	// Audio codecs
	"flac": true, "aac": true, "dts": true, "ddp": true, "ac3": true,
	"opus": true, "truehd": true, "mp3": true,
	// Versioned audio codec tags (e.g. AAC2.0 → "aac2", DDP2.0 → "ddp2", EAC3)
	"eac3": true, "aac2": true, "ddp2": true,
	// Encoding details
	"remux": true, "hi10": true, "hi10p": true, "10bit": true, "8bit": true,
	// Language tags (unambiguous 3-char codes)
	"eng": true, "jpn": true,
	// Streaming service source tags
	"nf": true, "amzn": true, "cr": true,
	// Known fansubs
	"subsplease": true, "erai": true, "raws": true, "judas": true,
	"toonshub": true, "asw": true, "ember": true,
	// Season/episode/structure keywords
	"season": true, "episode": true, "cour": true, "part": true,
	// Batch/collection markers (type already checked by IsBatch/isMovie)
	"batch": true, "complete": true, "movie": true, "ova": true, "ona": true, "special": true, "film": true,
	// Subtitle/audio track tags
	"multisub": true, "multi": true, "subs": true, "dual": true, "audio": true,
	// Release type tags
	"repack": true,
	// Misc unambiguous tags
	"uncensored": true,
	// Old releases, which often name no episode (decisions/171): DVD sources, the container as a word
	// ("_DVDrip_x264_AAC", "(R2DVD x264 AAC MKV)"), "HD" and the plural of season ("(Seasons 1-2 + OVA)").
	"dvd": true, "dvdrip": true, "r2dvd": true, "bd": true, "bdmv": true,
	"mkv": true, "mp4": true, "avi": true, "hd": true, "seasons": true, "12bit": true,
}

var (
	reMatchNonAlpha   = regexp.MustCompile(`[^a-z0-9]+`)
	reMatchAllDigits  = regexp.MustCompile(`^\d+$`)
	reMatchVersionSfx = regexp.MustCompile(`^\d+v\d+$`)            // 03v2
	reMatchSxEx       = regexp.MustCompile(`^s\d+e\d+$`)           // s01e05
	reMatchSeasonOnly = regexp.MustCompile(`^s\d+$`)               // s1, s2, s01
	reMatchEpPrefix   = regexp.MustCompile(`^ep\d+$`)              // ep05, ep015
	reMatchEpShort    = regexp.MustCompile(`^e\d+$`)               // e05, e015
	reMatchResToken   = regexp.MustCompile(`^\d{3,4}p$`)           // 1080p, 720p
	reMatchOrdinal    = regexp.MustCompile(`^\d+(?:st|nd|rd|th)$`) // 1st, 2nd
	reMatchHexHash    = regexp.MustCompile(`^[0-9a-f]{6,10}$`)
	reMatchVersion    = regexp.MustCompile(`^v\d{1,2}$`)        // v2
	reMatchFrameSize  = regexp.MustCompile(`^\d{3,4}x\d{3,4}$`) // 1024x576
	// reCodecSplit and reBitSplit glue the codec and bit-depth tags a name spells with a separator
	// ("H.264", "x 265", "10-bit") into the one word titleTechnicalTokens knows; split, "h" and "bit"
	// were left as title words (decisions/018 met the "h").
	reCodecSplit     = regexp.MustCompile(`\b([hx])[ .]?(26[45])\b`)
	reBitSplit       = regexp.MustCompile(`\b(8|10|12)[ .-]?bits?\b`)
	reCurlyGroup     = regexp.MustCompile(`\{([^}]*)\}`)
	reLeadingBracket = regexp.MustCompile(`^\s*(?:\[[^\]]*\]|\([^)]*\))\s*`)
	reBracketGroup   = regexp.MustCompile(`\[[^\]]*\]`)
	reParenGroup     = regexp.MustCompile(`\(([^)]*)\)`)
)

// firstMarkerIndex returns the index of the earliest season/episode marker in the name
// (S01E05, " - 05", "Episode 3", "Season 2", etc), or -1 when there is none.
func firstMarkerIndex(name string) int {
	earliest := -1
	for _, p := range reEpisodePatterns {
		if loc := p.re.FindStringIndex(name); loc != nil && (earliest == -1 || loc[0] < earliest) {
			earliest = loc[0]
		}
	}
	for _, p := range reSeasonPatterns {
		if loc := seasonMatch(p, name); loc != nil && (earliest == -1 || loc[0] < earliest) {
			earliest = loc[0]
		}
	}
	if loc := reCourMarker.FindStringIndex(name); loc != nil && (earliest == -1 || loc[0] < earliest) {
		earliest = loc[0]
	}
	return earliest
}

// truncateAtFirstMarker cuts a torrent name at the earliest season/episode marker. Most of what
// follows is episode title, resolution, codec and fansub noise that inflates the Jaccard union
// enough to sink genuine matches, so it's dropped rather than tokenized.
//
// CAUTION: the cut is NOT always safe. Several groups write an alternative anime title AFTER the
// marker — EMBER puts the marker inside "(Season 2 | Part 2)" and the full romaji three groups
// later. That's why title matching doesn't rely on this cut alone: titleMatchesQuery also tries the
// candidates from altTitleCandidates.
//
// A name with NO marker ("[man] Azumanga Daioh [BD 1080p HEVC FLAC]", an unlabeled pack) has
// nothing to cut at, so its bracket groups go instead: there they hold the source and the codecs,
// the same noise the cut drops elsewhere. The leading fansub tag is stripped later by titleTokens.
func truncateAtFirstMarker(name string) string {
	if earliest := firstMarkerIndex(name); earliest > 0 {
		return name[:earliest]
	}
	if loc := reLeadingBracket.FindStringIndex(name); loc != nil {
		return name[:loc[1]] + reBracketGroup.ReplaceAllString(name[loc[1]:], " ")
	}
	return reBracketGroup.ReplaceAllString(name, " ")
}

// altTitleCandidates extracts, from the text AFTER the marker, the anime's alternative titles: the
// content of each parenthesized group and each slash-separated segment. Brackets and loose text are
// left out on purpose — they're episode title, resolution, codec and release tag.
//
// ONE CANDIDATE PER SEGMENT, not a single bag of tokens. EMBER puts the English title before the
// marker and the romaji after; merging both into one set dilutes both in the Jaccard (measured:
// 0.78, against 1.00 for the romaji alone). Kept apart, each title is compared as a title, and a
// segment from another anime doesn't lend tokens to its neighbor.
func altTitleCandidates(tail string) []string {
	tail = reBracketGroup.ReplaceAllString(tail, " ")

	var out []string
	for _, m := range reParenGroup.FindAllStringSubmatch(tail, -1) {
		out = append(out, strings.Split(m[1], "|")...)
	}
	// Bars OUTSIDE parentheses: Diddy, NTRX and Fuchs write the romaji after a loose "|". The first
	// segment is the rest of the marker, not a title — hence [1:].
	if parts := strings.Split(reParenGroup.ReplaceAllString(tail, " "), "|"); len(parts) > 1 {
		out = append(out, parts[1:]...)
	}
	return out
}

// reCJKWord is a run of Japanese, Chinese or Korean script: one word of a native title. Japanese
// writes no spaces between words, so the run between two separators (a space, punctuation, a Latin
// word) is the unit compared: "NARUTO -ナルト- 疾風伝" has the words ナルト and 疾風伝.
var reCJKWord = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}\p{Hangul}ー々〆ヶ]+`)

// reJapaneseMarker is a Japanese episode marker: 第01話, 第2期, 全26話, #547, ＃308, ♯522. It cuts a
// name for its native-script words only; the Latin cut (firstMarkerIndex) doesn't use it.
var reJapaneseMarker = regexp.MustCompile(`第\s*[0-9０-９]+\s*[話期章部巻]|[0-9０-９]+\s*話|[#＃♯]\s*[0-9０-９]+`)

// cjkTitleTokens returns the native-script words of a name or title, cut at the first episode
// marker (Latin or Japanese) like extractTitleTokens: "名探偵コナン 第617話「ホームズの黙示録」" is
// [名探偵コナン]. A Latin title has none, and a Latin query never looks at these: before the native
// title was matched, every non-ASCII character was dropped, and mixed names ("[SanKyuu] 名探偵コナン |
// Detective Conan 0230") still match the romaji or English title exactly as they did.
//
// The leading bracket is dropped only when it holds no native script: it is the group's tag
// ("[Koi-Raws]"), while "[名探偵コナン] Meitantei Conan …" puts the title there.
func cjkTitleTokens(name string) []string {
	cut := len(name)
	if m := firstMarkerIndex(name); m > 0 {
		cut = m
	}
	if loc := reJapaneseMarker.FindStringIndex(name); loc != nil && loc[0] > 0 && loc[0] < cut {
		cut = loc[0]
	}
	name = name[:cut]
	if loc := reLeadingBracket.FindStringIndex(name); loc != nil && !reCJKWord.MatchString(name[:loc[1]]) {
		name = name[loc[1]:]
	}
	var out []string
	for _, w := range reCJKWord.FindAllString(name, -1) {
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// extractTitleTokens returns meaningful title tokens from a torrent name or anime title,
// stripping technical metadata (resolution, codec, fansub, episode/season numbers, etc.), and apart
// the plain numbers it left out (titleWords).
func extractTitleTokens(name string) (words, numbers []string) {
	return titleWords(truncateAtFirstMarker(name))
}

func titleTokens(name string) []string {
	words, _ := titleWords(name)
	return words
}

// titleWords is titleTokens plus, apart, the plain numbers it leaves out as episode numbers: a
// title made only of numbers is matched on them (titleNumbers, decisions/250).
func titleWords(name string) (words, numbers []string) {
	// A leading fansub tag ("[SubsPlease] ", "(Erai-raws) ") survives truncation
	// since it sits before the marker; strip it so it doesn't count as a title token.
	name = reLeadingBracket.ReplaceAllString(name, "")
	lower := strings.ToLower(name)
	lower = reBitSplit.ReplaceAllString(reCodecSplit.ReplaceAllString(lower, "$1$2"), "${1}bit")
	cleaned := reMatchNonAlpha.ReplaceAllString(lower, " ")
	parts := strings.Fields(cleaned)

	seen := make(map[string]bool, len(parts))
	words = make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if reMatchAllDigits.MatchString(p) {
			numbers = append(numbers, p)
			continue
		}
		if isTitleTechnicalToken(p) {
			continue
		}
		words = append(words, p)
	}
	return words, numbers
}

func isTitleTechnicalToken(s string) bool {
	if titleTechnicalTokens[s] {
		return true
	}
	if reMatchAllDigits.MatchString(s) {
		return true
	}
	if reMatchVersionSfx.MatchString(s) {
		return true
	}
	if reMatchSxEx.MatchString(s) {
		return true
	}
	if reMatchSeasonOnly.MatchString(s) {
		return true
	}
	if reMatchEpPrefix.MatchString(s) {
		return true
	}
	if reMatchEpShort.MatchString(s) {
		return true
	}
	if reMatchResToken.MatchString(s) {
		return true
	}
	if reMatchOrdinal.MatchString(s) {
		return true
	}
	if reMatchHexHash.MatchString(s) {
		return true
	}
	if reMatchVersion.MatchString(s) || reMatchFrameSize.MatchString(s) {
		return true
	}
	return false
}

func jaccardSimilarity(aTokens, bTokens []string) float64 {
	if len(aTokens) == 0 && len(bTokens) == 0 {
		return 1.0
	}
	if len(aTokens) == 0 || len(bTokens) == 0 {
		return 0.0
	}

	aSet := make(map[string]bool, len(aTokens))
	for _, t := range aTokens {
		aSet[t] = true
	}

	bSet := make(map[string]bool, len(bTokens))
	for _, t := range bTokens {
		bSet[t] = true
	}

	intersection := 0
	for t := range aSet {
		if bSet[t] {
			intersection++
		}
	}
	union := len(aSet) + len(bSet) - intersection
	if union == 0 {
		return 0.0
	}
	return float64(intersection) / float64(union)
}

// jaccardThreshold returns the Jaccard threshold based on query length.
// Short queries (≤3 tokens) need a high threshold to prevent spinoffs like
// "SAO" matching "SAO Alternative Gun Gale Online". Long queries (≥4 tokens)
// can use a lower threshold because some fansubs embed both the English and
// Japanese title in the torrent name, inflating the union without indicating
// a wrong match (e.g. ToonsHub including both titles in parentheses).
func jaccardThreshold(queryLen int) float64 {
	if queryLen >= 4 {
		return 0.4
	}
	return 0.8
}

// titleMatchesQuery checks if a torrent name matches a search query using two complementary checks:
//  1. All query title tokens must be present in the torrent title (prevents partial-title matches
//     like "Chinmoku no Majo" matching a query that also requires "Silent Witch")
//  2. Jaccard similarity >= threshold (prevents spinoffs/sequels with extra title words,
//     e.g. "SAO Alternative Gun Gale Online" for a "SAO" query)
//
// A query written in Japanese, Chinese or Korean script (AniList's native title) is compared against
// the name's words in that script only (cjkTitleTokens), with the same two checks.
func titleMatchesQuery(torrentName, query string) bool {
	name, q := partsOf(torrentName), partsOf(query)
	if cjkQuery := q.cjk; len(cjkQuery) > 0 {
		return tokensMatchQuery(name.cjk, cjkQuery)
	}
	// A title with no word of its own is matched on its numbers ("22/7"), and one with neither
	// matches nothing: it used to match every release (decisions/250).
	queryTokens, titleNumbers := q.queryWords()
	if len(queryTokens) == 0 {
		return false
	}
	xOptional := xJoinerOptional(query, queryTokens)

	if tokensMatchQueryX(withTitleNumbers(name.cut, name.cutNumbers, titleNumbers), queryTokens, xOptional) {
		return true
	}

	// Only then the alternative titles after the marker, one at a time. Trying this ONLY when the cut
	// fails is what keeps today's behavior intact: the cut at the marker is what protects a short
	// query from sinking in the Jaccard, and EMBER's Kimetsu no Yaiba pack (3-token query) matches on
	// the cut and never gets here.
	for i, alt := range name.alts {
		if tokensMatchQueryX(withTitleNumbers(alt, name.altNumbers[i], titleNumbers), queryTokens, xOptional) {
			return true
		}
	}
	return false
}

// secondAttemptCandidates are the titles titleMatchesQuery tries one at a time after the cut name
// failed: the alternative titles after the marker (decisions/075), or, for a name with no marker,
// unmarkedCandidates. A name whose marker opens it (index 0) has none.
func secondAttemptCandidates(name string) []string {
	switch marker := firstMarkerIndex(name); {
	case marker > 0:
		return altTitleCandidates(name[marker:])
	case marker < 0:
		return unmarkedCandidates(name)
	}
	return nil
}

// unmarkedCandidates are the second attempt for a name with NO episode marker — a whole-series
// release, mostly old anime ("[BBT-RMX] Shingetsutan Tsukihime | Lunar Legend Tsukihime (DVD x264
// 10-bit 1024x576 FLAC 2.0)"). The cut has nothing to cut there, so #75's alternative titles were
// never tried (decisions/171). The candidates:
//
//   - each "|" segment of the name, its tag-only "(…)"/"{…}" groups left out first: a group with
//     title words stays in its segment, so "Kimetsu no Yaiba (Hashira Geiko-hen) | …" never yields a
//     bare "Kimetsu no Yaiba";
//   - each group holding title words, on its own ("{Mahou Tsukai Tai!}", "(Garasu no Kantai)").
//
// The leading "[Group]" stays on the first segment: titleTokens strips it, and only it.
func unmarkedCandidates(name string) []string {
	var groups []string
	for _, re := range []*regexp.Regexp{reParenGroup, reCurlyGroup} {
		name = re.ReplaceAllStringFunc(name, func(g string) string {
			inner := re.FindStringSubmatch(g)[1]
			if len(titleTokens(inner)) == 0 {
				return " "
			}
			groups = append(groups, strings.Split(inner, "|")...)
			return g
		})
	}
	var out []string
	if parts := strings.Split(name, "|"); len(parts) > 1 {
		out = parts
	}
	return append(out, groups...)
}

// xJoinerOptional says whether a standalone "x" may be left out on either side (decisions/166).
// "SPY×FAMILY" is released as "Spy x Family", "SPY×FAMILY" and "Spy Family": the "×" splits into
// two tokens, and the extra "x" of the others sank the short title under its Jaccard bar (140960 had
// no candidate at all). Allowed when two title words are left without the "x"; with one left, only
// when the "x" joins two words in the title itself ("Hunter×Hunter" tokenizes to "hunter"). An "x"
// that ends the title is a word of it ("Sonic X", "Rockman X"), and a plain "Hunter" query never
// takes "Hunter x Hunter".
func xJoinerOptional(query string, queryTokens []string) bool {
	if len(slices.DeleteFunc(slices.Clone(queryTokens), func(t string) bool { return t == "x" })) >= 2 {
		return true
	}
	return reXJoiner.MatchString(query)
}

// tokensMatchQueryX is tokensMatchQuery, retried with every standalone "x" dropped from both sides
// when the joiner is optional (xJoinerOptional).
func tokensMatchQueryX(torrentTokens, queryTokens []string, xOptional bool) bool {
	if tokensMatchQuery(torrentTokens, queryTokens) {
		return true
	}
	if !xOptional {
		return false
	}
	isX := func(t string) bool { return t == "x" }
	bareTorrent := slices.DeleteFunc(slices.Clone(torrentTokens), isX)
	bareQuery := slices.DeleteFunc(slices.Clone(queryTokens), isX)
	if len(bareTorrent) == len(torrentTokens) && len(bareQuery) == len(queryTokens) {
		return false
	}
	return len(bareQuery) > 0 && tokensMatchQuery(bareTorrent, bareQuery)
}

// tokensMatchQuery applies the two title-match checks to an already built token set.
func tokensMatchQuery(torrentTokens, queryTokens []string) bool {
	if len(torrentTokens) == 0 {
		return false
	}

	torrentSet := make(map[string]bool, len(torrentTokens))
	for _, t := range torrentTokens {
		torrentSet[t] = true
	}

	// All query tokens must be present in the torrent title
	for _, qt := range queryTokens {
		if !torrentSet[qt] {
			return false
		}
	}

	// Jaccard similarity prevents accepting spinoffs/sequels with many extra title words
	return jaccardSimilarity(torrentTokens, queryTokens) >= jaccardThreshold(len(queryTokens))
}

// TitleMatchesQuery is the exported version for testing.
func TitleMatchesQuery(torrentName, query string) bool {
	return titleMatchesQuery(torrentName, query)
}
