package nyaa

import (
	"regexp"
	"slices"
	"strings"
)

// subtitleLanguage is one language whose subtitle markers the release parser reads, in the
// filters' vocabulary: ISO 639-1, plus the August subtitle spec's pt-br and es-la. English isn't
// here: it is reEnglishSub, and the English-translated category's default (decisions/181).
type subtitleLanguage struct {
	lang string
	// markers are subtitle markers on their own, found anywhere in the lowercased name: scene words
	// ("vostfr", "vietsub"), other scripts ("简体", "субтитры"), and the August spec's aliases kept
	// as they were ("[PT-BR]", "legendado").
	markers []string
	// names are the language's names, read as whole words: next to "sub", "subs", "subbed" or
	// "subtitles" in any category, alone only in the Non-English-translated one (a bare language
	// name there is the translation), and never right before "dub" or "audio".
	names []string
	// codes are short codes, read glued to or next to "sub" in any category ("subITA", "GER-Sub",
	// "sub ESP"). A code of three letters or more, in capitals, also reads alone in the
	// Non-English-translated category ("[CHT]", "[ITA]"), never before "dub" or "audio". Codes that
	// are words or tags too ("no", "hi", "it", "id") are left out.
	codes []string
}

// subtitleLanguageList is every language read, in the order a release's languages are listed.
// Its names and capital codes also give the other languages of an audio tag, which rank releases
// (audioTagLanguages, decisions/233).
var subtitleLanguageList = []subtitleLanguage{
	{lang: "pt-br", markers: []string{"pt-br", "ptbr", "pt_br", "legendado", "portuguese", "português", "portugues"}},
	{lang: "es-la", markers: []string{"es-la", "esla", "castellano", "español", "espanol", "spanish", "subtitulado"}, codes: []string{"esp", "spa"}},
	{lang: "fr", markers: []string{"vostfr", "subfrench"}, names: []string{"french", "français", "francais"}, codes: []string{"fra", "fre", "fr"}},
	{lang: "zh", markers: []string{"简体", "繁體", "繁体", "简繁", "繁简", "简中", "繁中", "中字", "中文字幕", "内封"}, names: []string{"chinese"}, codes: []string{"chs", "cht", "big5", "chi", "zho", "zh"}},
	{lang: "it", names: []string{"italian", "italiano"}, codes: []string{"ita"}},
	{lang: "de", names: []string{"german", "deutsch"}, codes: []string{"ger", "deu", "de"}},
	{lang: "ru", markers: []string{"субтитры"}, names: []string{"russian"}, codes: []string{"rus", "ru"}},
	{lang: "ar", markers: []string{"مترجم", "ترجمة"}, names: []string{"arabic"}, codes: []string{"ara", "ar"}},
	{lang: "id", names: []string{"indonesian", "indonesia"}, codes: []string{"indo", "ind"}},
	{lang: "vi", markers: []string{"vietsub"}, names: []string{"vietnamese"}, codes: []string{"viet", "vie", "vi"}},
	{lang: "pl", markers: []string{"napisy"}, names: []string{"polish", "polski"}, codes: []string{"pol", "pl"}},
	{lang: "hu", markers: []string{"felirat"}, names: []string{"hungarian", "magyar"}, codes: []string{"hun", "hu"}},
	{lang: "tr", markers: []string{"altyazı", "altyazi"}, names: []string{"turkish", "türkçe", "turkce"}, codes: []string{"tur", "tr"}},
	{lang: "th", markers: []string{"ซับไทย"}, names: []string{"thai"}, codes: []string{"tha", "th"}},
	{lang: "ko", markers: []string{"한글자막"}, names: []string{"korean"}, codes: []string{"kor", "ko"}},
	{lang: "ja", markers: []string{"日本語字幕"}, names: []string{"japanese"}, codes: []string{"jpn", "jap", "jp"}},
	{lang: "ms", names: []string{"malay", "melayu"}, codes: []string{"msa", "may"}},
	{lang: "tl", names: []string{"tagalog", "filipino"}, codes: []string{"fil", "tgl"}},
	{lang: "el", names: []string{"greek"}, codes: []string{"gre", "ell"}},
	{lang: "nl", names: []string{"dutch", "nederlands"}, codes: []string{"dut", "nld", "nl"}},
	{lang: "sv", names: []string{"swedish", "svenska"}, codes: []string{"swe", "sv"}},
	{lang: "fi", names: []string{"finnish", "suomi"}},
	{lang: "no", names: []string{"norwegian", "norsk"}},
	{lang: "da", names: []string{"danish", "dansk"}},
	{lang: "cs", names: []string{"czech", "česky", "cesky"}, codes: []string{"cze", "ces", "cz"}},
	{lang: "sk", names: []string{"slovak"}, codes: []string{"slk", "sk"}},
	{lang: "ro", names: []string{"romanian"}, codes: []string{"rum", "ron", "ro"}},
	{lang: "bg", names: []string{"bulgarian"}, codes: []string{"bul", "bg"}},
	{lang: "hr", names: []string{"croatian", "hrvatski"}, codes: []string{"hrv", "hr"}},
	{lang: "sr", names: []string{"serbian", "srpski"}, codes: []string{"srp", "sr"}},
	{lang: "uk", names: []string{"ukrainian"}, codes: []string{"ukr"}},
	{lang: "he", names: []string{"hebrew"}, codes: []string{"heb"}},
	{lang: "hi", names: []string{"hindi"}, codes: []string{"hin"}},
	{lang: "fa", names: []string{"persian", "farsi"}, codes: []string{"per", "fas"}},
	{lang: "ca", names: []string{"catalan", "català"}},
	{lang: "lt", names: []string{"lithuanian"}},
	{lang: "lv", names: []string{"latvian"}},
	{lang: "et", names: []string{"estonian"}},
}

// subtitleLanguageMatcher is a subtitleLanguage compiled once.
type subtitleLanguageMatcher struct {
	lang     string
	markers  []string
	name     *regexp.Regexp // the names as whole words
	subCode  *regexp.Regexp // a code glued to or next to "sub"
	bareCode *regexp.Regexp // a capital code of three letters or more, alone
}

var (
	// reBeforeSub / reAfterSub are a subtitle word right before / right after a language name.
	reBeforeSub = regexp.MustCompile(`(?i)\bsub(?:s|bed|titles?)?[-_ ]*$`)
	reAfterSub  = regexp.MustCompile(`(?i)^[-_ ]*sub(?:s|bed|titles?)?\b`)
	// reAfterAudio is "dub" or "audio" right after a language name: the name is the audio's.
	reAfterAudio = regexp.MustCompile(`(?i)^[-_ ]*(?:dub(?:bed|s)?|audio)\b`)

	subtitleLanguageMatchers = compileSubtitleLanguages(subtitleLanguageList)
)

func compileSubtitleLanguages(list []subtitleLanguage) []subtitleLanguageMatcher {
	out := make([]subtitleLanguageMatcher, len(list))
	for i, l := range list {
		m := subtitleLanguageMatcher{lang: l.lang, markers: l.markers}
		if len(l.names) > 0 {
			m.name = regexp.MustCompile(`(?i)\b(?:` + quoteAll(l.names) + `)\b`)
		}
		if len(l.codes) > 0 {
			codes := quoteAll(l.codes)
			m.subCode = regexp.MustCompile(`(?i)\bsubs?[-_ ]?(?:` + codes + `)\b|\b(?:` + codes + `)[-_ ]?sub(?:s|bed)?\b`)
			var long []string
			for _, c := range l.codes {
				if len(c) >= 3 {
					long = append(long, regexp.QuoteMeta(strings.ToUpper(c)))
				}
			}
			if len(long) > 0 {
				m.bareCode = regexp.MustCompile(`\b(?:` + strings.Join(long, "|") + `)\b`)
			}
		}
		out[i] = m
	}
	return out
}

func quoteAll(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = regexp.QuoteMeta(w)
	}
	return strings.Join(q, "|")
}

// reads reports whether name carries this language's subtitles. bare is true in the
// Non-English-translated category, where a language named alone is the translation.
func (m subtitleLanguageMatcher) reads(name, lower string, bare bool) bool {
	if slices.ContainsFunc(m.markers, func(marker string) bool { return strings.Contains(lower, marker) }) {
		return true
	}
	if m.subCode != nil && m.subCode.MatchString(name) {
		return true
	}
	if m.name != nil {
		for _, at := range m.name.FindAllStringIndex(name, -1) {
			before, after := name[:at[0]], name[at[1]:]
			if reAfterAudio.MatchString(after) {
				continue
			}
			if bare || reBeforeSub.MatchString(before) || reAfterSub.MatchString(after) {
				return true
			}
		}
	}
	if bare && m.bareCode != nil {
		for _, at := range m.bareCode.FindAllStringIndex(name, -1) {
			if !reAfterAudio.MatchString(name[at[1]:]) {
				return true
			}
		}
	}
	return false
}
