package nyaa

import (
	"regexp"
	"slices"
	"strings"
)

// Release is what a release name says about the torrent: its group and its tags, in the release
// filters' vocabulary (lowercase: "web-dl", "h.264", "aac", "2.0", ISO 639-1 languages). One parse
// read by the anime page's torrent cards today, and by the filters and the picker later (the
// release-filters spec §1).
//
// A field the name leaves out stays empty, except the few with a smart default: those are filled
// and listed in Assumed, so a reader can say "assumed" instead of presenting a guess as read.
type Release struct {
	Group             string   `json:"group,omitempty"`
	Resolution        string   `json:"resolution,omitempty"`
	Source            string   `json:"source,omitempty"`
	Service           string   `json:"service,omitempty"`
	VideoCodec        string   `json:"video_codec,omitempty"`
	BitDepth          int      `json:"bit_depth,omitempty"`
	AudioCodec        string   `json:"audio_codec,omitempty"`
	AudioChannels     string   `json:"audio_channels,omitempty"`
	AudioLanguages    []string `json:"audio_languages,omitempty"`
	SubtitleLanguages []string `json:"subtitle_languages,omitempty"`
	Hardsub           bool     `json:"hardsub,omitempty"`
	Container         string   `json:"container,omitempty"`
	// Version is 1 unless the name says v2…v9; Repack is REPACK or PROPER.
	Version    int  `json:"version,omitempty"`
	Repack     bool `json:"repack,omitempty"`
	Uncensored bool `json:"uncensored,omitempty"`
	Batch      bool `json:"batch,omitempty"`
	// Assumed names the fields filled by a smart default rather than read from the name:
	// "source", "audio_languages", "subtitle_languages".
	Assumed []string `json:"assumed,omitempty"`
}

// The smart defaults (decisions/181): no source marker reads as WEB-DL, as the ranking already does
// (decisions/107), and no audio marker is the Japanese track, in every category. No subtitle marker
// is English subtitles only in Nyaa's English-translated category: a raw has none, and a
// non-English release's language is unknown when its name doesn't say it.
const (
	defaultSource           = "web-dl"
	defaultAudioLanguage    = "ja"
	defaultSubtitleLanguage = "en"
)

var (
	// The services, matched case-sensitively as whole words: "CR" and "NF" in lowercase are too
	// common inside other words to read.
	reServices = []struct {
		re      *regexp.Regexp
		service string
	}{
		{regexp.MustCompile(`\bCR\b|(?i:\bcrunchyroll\b)`), "cr"},
		{regexp.MustCompile(`\bNF\b|(?i:\bnetflix\b)`), "nf"},
		{regexp.MustCompile(`\bAMZN\b|(?i:\bamazon\b)`), "amzn"},
		{regexp.MustCompile(`\bDSNP\b|(?i:\bdisney\+)`), "dsnp"},
		{regexp.MustCompile(`\bADN\b`), "adn"},
		{regexp.MustCompile(`(?i)\bb-global\b|\bbilibili\b`), "b-global"},
		{regexp.MustCompile(`\bHIDI\b|(?i:\bhidive\b)`), "hidi"},
		{regexp.MustCompile(`(?i)\bhulu\b`), "hulu"},
	}

	reBitDepth10 = regexp.MustCompile(`(?i)\b10[-\s]?bits?\b|\bhi10p?\b`)
	reBitDepth8  = regexp.MustCompile(`(?i)\b8[-\s]?bits?\b`)

	// The channel count, also glued to its codec ("AAC2.0", "DDP5.1"). The digit before the dot must
	// not be part of a longer number, so "H.264" and "1080.0" read nothing.
	reAudioChannels = regexp.MustCompile(`(?:^|[^\d.])([257]\.[01])(?:[^\d]|$)`)

	// DUAL and MULTi are scene tags, matched in their own case: "Dual" or "Multi" can be a title word.
	reDualAudio  = regexp.MustCompile(`(?i:\bdual[-\s]?audio\b)|\bDUAL\b`)
	reMultiAudio = regexp.MustCompile(`(?i:\bmulti[-\s]?audio\b)|\bMULTi\b|\bMULTI\b`)
	reDub        = regexp.MustCompile(`(?i)\b(?:english[-\s]?)?dub(?:bed|s)?\b`)
	reJapanese   = regexp.MustCompile(`(?i)\bJPN\b|\bjapanese[-\s]audio\b`)

	// reAudioTag is a bracketed tag with a dub, audio or DUAL word, which may list the tracks'
	// languages: "[Dub - Japanese , English , Arabic]", "(Japanese, German/Deutsch, English Dubs)",
	// "[DUAL JPN PT-BR]". A "[Sub - English , Japanese]" list has none of those words. A tag that
	// names its languages is read for them, not as dual or as an English dub (decisions/233).
	reAudioTag    = regexp.MustCompile(`[\[(][^\[\]()]*(?:(?i:\bdub(?:bed|s)?\b|\baudio\b)|\bDUAL\b)[^\[\]()]*[\])]`)
	reTagJapanese = regexp.MustCompile(`(?i)\b(?:japanese|jpn|jap)\b`)
	reTagEnglish  = regexp.MustCompile(`(?i)\b(?:english|eng)\b`)
	// reTagOtherLanguage is Portuguese or Latin American Spanish, which the subtitle reader knows by
	// markers only. Its other markers say subtitles ("VOSTFR", "legendado") and aren't read here.
	reTagOtherLanguage = regexp.MustCompile(`(?i)\b(?:pt[-_]?br|portuguese|português|portugues|es[-_]?la|spanish|español|espanol|castellano)\b`)
	// reTagSub is a subtitle word inside an audio tag: "(Dual Audio, English Subs)" names its
	// subtitles, so its languages can't be told apart from the audio's.
	reTagSub = regexp.MustCompile(`(?i)sub(?:s|bed|titles?|titled)?\b`)

	// A subtitle marker that says nothing about the languages beyond "several".
	reMultiSub   = regexp.MustCompile(`(?i)\bmulti[-\s]?subs?\b`)
	reEnglishSub = regexp.MustCompile(`(?i)\be-?subs?\b|\beng(?:lish)?[-\s]?subs?\b`)
	reHardsub    = regexp.MustCompile(`(?i:\bhard[-\s]?sub(?:bed|s)?\b)|\bHC\b`)

	reContainer = regexp.MustCompile(`(?i)\.(mkv|mp4)\s*$|\b(MKV|MP4)\b`)
	reVersion   = regexp.MustCompile(`(?i)(?:\d|\b)v([2-9])\b`)
	reRepack    = regexp.MustCompile(`(?i)\b(?:repack|proper)\b`)
)

// canonicalSources maps ExtractSource's labels to the filters' vocabulary.
var canonicalSources = map[string]string{
	"BDRemux": "bdremux", "BDRip": "bdrip", "BD": "bd", "WEB-DL": "web-dl", "WEBRip": "webrip",
	"HDTV": "hdtv", "TV": "tv", "DVD": "dvd",
}

// releaseAudioCodecs reads the audio codec in the filters' vocabulary. It is its own list, not
// extractAudio's: the ranking's tokens are the Priorities page's (ddp, dts-hd), and its order keeps
// "DTS + AAC" ranking as AAC, while here a DTS track is a DTS track whatever else the name says.
// E-AC-3 is Dolby Digital Plus (eac3) and DTS-HD a DTS track. First match wins, in this order.
var releaseAudioCodecs = []struct {
	re    *regexp.Regexp
	codec string
}{
	{regexp.MustCompile(`(?i)FLAC`), "flac"},
	{regexp.MustCompile(`(?i)DTS-HD|\bDTS\b`), "dts"},
	{regexp.MustCompile(`(?i)TrueHD`), "truehd"},
	{regexp.MustCompile(`(?i)DDP|Dolby\s*Digital\s*Plus|\bE-?AC-?3`), "eac3"},
	{regexp.MustCompile(`(?i)AAC`), "aac"},
	{regexp.MustCompile(`(?i)AC3|Dolby\s*Digital`), "ac3"},
	{regexp.MustCompile(`(?i)MP3`), "mp3"},
	{regexp.MustCompile(`(?i)\bOpus\b`), "opus"},
}

func releaseAudioCodec(name string) string {
	for _, a := range releaseAudioCodecs {
		if a.re.MatchString(name) {
			return a.codec
		}
	}
	return ""
}

// ParseRelease reads a release name from Nyaa's category (CategoryEnglish, CategoryNonEnglish,
// CategoryRaw; "" is English-translated, where every release came from before the setting and
// what a pasted magnet is read as). It never fails: what it can't read stays empty.
func ParseRelease(name, category string) Release {
	// The tags read the name with underscores as spaces (underscoresAsSpaces); the group keeps the
	// raw name, since a group name can contain underscores.
	tags := underscoresAsSpaces(name)
	r := Release{
		Group:      extractFansub(name),
		Resolution: ExtractResolution(name),
		Source:     canonicalSources[ExtractSource(name)],
		VideoCodec: strings.ToLower(ExtractCodec(name)),
		AudioCodec: releaseAudioCodec(tags),
		Version:    1,
		Repack:     reRepack.MatchString(tags),
		Uncensored: isUncensored(tags),
		Batch:      IsBatch(name),
	}
	for _, s := range reServices {
		if s.re.MatchString(tags) {
			r.Service = s.service
			break
		}
	}
	switch {
	case reBitDepth10.MatchString(tags):
		r.BitDepth = 10
	case reBitDepth8.MatchString(tags):
		r.BitDepth = 8
	}
	if m := reAudioChannels.FindStringSubmatch(tags); m != nil {
		r.AudioChannels = m[1]
	}
	if m := reContainer.FindStringSubmatch(tags); m != nil {
		r.Container = strings.ToLower(m[1] + m[2])
	}
	if m := reVersion.FindStringSubmatch(tags); m != nil {
		r.Version = int(m[1][0] - '0')
	}

	r.AudioLanguages = audioLanguages(name)
	r.SubtitleLanguages, r.Hardsub = subtitleLanguages(name, category == CategoryNonEnglish)

	if r.Source == "" {
		r.Source = defaultSource
		r.Assumed = append(r.Assumed, "source")
	}
	if len(r.AudioLanguages) == 0 {
		r.AudioLanguages = []string{defaultAudioLanguage}
		r.Assumed = append(r.Assumed, "audio_languages")
	}
	if len(r.SubtitleLanguages) == 0 && !r.Hardsub && (category == "" || category == CategoryEnglish) {
		r.SubtitleLanguages = []string{defaultSubtitleLanguage}
		r.Assumed = append(r.Assumed, "subtitle_languages")
	}
	return r
}

// audioLanguages reads the audio markers: dual audio is Japanese and English, multi audio adds
// "multi" (more languages, unnamed), a dub is English, JPN is Japanese. A "Multi-Subs" marker is
// about subtitles and doesn't count. An audio tag that lists its languages is read for those alone
// (audioTagLanguages), where "multi" is any language other than Japanese and English. Underscores
// read as spaces, as for the other tags: `\b` counts "_" as a word character, so "[Dual_Audio]"
// and "_DUAL_" read as nothing, and a dual release ranked last (decisions/233).
func audioLanguages(name string) []string {
	name = underscoresAsSpaces(name)
	var out []string
	add := func(langs ...string) {
		for _, l := range langs {
			if !slices.Contains(out, l) {
				out = append(out, l)
			}
		}
	}
	// The tag is taken out of the name once read, so its DUAL isn't read again as Japanese and
	// English, nor its Dub as English: "[DUAL JPN PT-BR]" is a Portuguese dub.
	name = reAudioTag.ReplaceAllStringFunc(name, func(tag string) string {
		langs := audioTagLanguages(tag)
		if len(langs) == 0 {
			return tag
		}
		add(langs...)
		return " "
	})
	if reDualAudio.MatchString(name) {
		add("ja", "en")
	}
	// "MULTI-Subs" is a subtitle marker: taken out first, so its "MULTI" isn't read as audio.
	if reMultiAudio.MatchString(reMultiSub.ReplaceAllString(name, " ")) {
		add("ja", "en", "multi")
	}
	if reDub.MatchString(name) {
		add("en")
	}
	if reJapanese.MatchString(name) {
		add("ja")
	}
	return out
}

// audioTagLanguages reads the languages an audio tag names (decisions/233): Japanese, English, and
// "multi" for any other language, by the subtitle reader's names and capital codes
// (subtitleLanguageList) or reTagOtherLanguage. A dual or multi audio marker in the tag keeps the
// Japanese original: "(English Dubbed Dual Audio)" is Japanese and English. It returns nil when the
// tag names no language, or has a sub word too: then its DUAL or Dub is read as before.
func audioTagLanguages(tag string) []string {
	if reTagSub.MatchString(tag) {
		return nil
	}
	ja, en := reTagJapanese.MatchString(tag), reTagEnglish.MatchString(tag)
	other := reTagOtherLanguage.MatchString(tag) || slices.ContainsFunc(subtitleLanguageMatchers, func(l subtitleLanguageMatcher) bool {
		return l.lang != "ja" && ((l.name != nil && l.name.MatchString(tag)) || (l.bareCode != nil && l.bareCode.MatchString(tag)))
	})
	if !ja && !en && !other {
		return nil
	}
	var out []string
	if ja || reDualAudio.MatchString(tag) || reMultiAudio.MatchString(tag) {
		out = append(out, "ja")
	}
	if en {
		out = append(out, "en")
	}
	if other {
		out = append(out, "multi")
	}
	return out
}

// subtitleLanguages reads the subtitle markers: "MultiSub" is English and more ("multi"), an
// English subtitle marker is English, every other language's markers name it
// (subtitleLanguageList), and a hardsub marker sets hardsub. bare reads a language named alone as
// its subtitles: true in the Non-English-translated category.
func subtitleLanguages(name string, bare bool) ([]string, bool) {
	var out []string
	if reMultiSub.MatchString(name) {
		out = append(out, "en", "multi")
	} else if reEnglishSub.MatchString(name) {
		out = append(out, "en")
	}
	tags, lower := underscoresAsSpaces(name), strings.ToLower(name)
	for _, l := range subtitleLanguageMatchers {
		if l.reads(tags, lower, bare) {
			out = append(out, l.lang)
		}
	}
	return out, reHardsub.MatchString(name)
}
