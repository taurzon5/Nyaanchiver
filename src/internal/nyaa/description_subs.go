package nyaa

import (
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// The subtitle languages a release's Nyaa description lists, for a name that doesn't say them
// (decisions/216): "Multi-Subs" without naming them, or a Non-English-translated release that names
// none. Erai-raws writes "`Subtitles Info:` **English** (CR) ASS **Portuguese** (Brazilian_CR)
// ASS ...", ToonsHub "**Subtitles:** English, Arabic, ..."; SubsPlease and most fansubs write
// nothing, and their reading stays the name's.

var (
	// reSubtitleLabel opens a subtitle segment of a description line: "Subtitles", "Subs",
	// "Subtitle Info", "Softsubs".
	reSubtitleLabel = regexp.MustCompile(`(?i)\b(?:soft)?sub(?:title)?s?\b`)
	// reOtherLabel ends a segment that runs over several lines: the next "Audio:", "Video:" or any
	// "Label:" line.
	reOtherLabel = regexp.MustCompile(`(?i)^[\s*_` + "`" + `#>-]*[a-z][a-z ]{1,24}:`)
	// reEnglishName is English named alone, which inside a subtitle segment is its subtitles.
	reEnglishName = regexp.MustCompile(`(?i)\b(?:english|eng)\b`)
	// descriptionCodes reads a language's codes in capitals, any length, inside a subtitle segment,
	// where a short code is a language and not a tag: DKB's "ENG(US) ES(LA) FR PT(BR) ARA ITA".
	descriptionCodes = compileDescriptionCodes()
)

type descriptionCode struct {
	lang string
	re   *regexp.Regexp
}

func compileDescriptionCodes() []descriptionCode {
	out := []descriptionCode{
		{"pt-br", regexp.MustCompile(`\bPT[\s(_-]*BR\b`)},
		{"es-la", regexp.MustCompile(`\bES[\s(_-]*(?:LA|LATAM|MX)\b`)},
	}
	for _, l := range subtitleLanguageList {
		var codes []string
		for _, c := range l.codes {
			codes = append(codes, regexp.QuoteMeta(strings.ToUpper(c)))
		}
		if len(codes) > 0 {
			out = append(out, descriptionCode{l.lang, regexp.MustCompile(`\b(?:` + strings.Join(codes, "|") + `)\b`)})
		}
	}
	return out
}

// descriptionSubs keeps each release's reading by Nyaa id: the languages found (nil when the page
// lists none). A view page's subtitle listing doesn't change once uploaded, so it is read once per
// run; a failed read is not kept, so a network blip isn't a verdict.
var (
	descriptionSubsMu sync.Mutex
	descriptionSubs   = map[int][]string{}
)

// fetchDescription loads a view page's description text, keeping the file list it carries
// (decisions/163) as FetchTorrentDetail does. A variable so tests can stand in for Nyaa.
var fetchDescription = func(nyaaID int) (string, error) {
	doc, err := fetchViewPage(nyaaID)
	if err != nil {
		return "", err
	}
	storeFileList(nyaaID, flattenTorrentFiles(doc))
	return doc.Find("#torrent-description").Text(), nil
}

// SetDescriptionFetcher replaces the view page read for tests and returns a restore function that
// also forgets every kept reading.
func SetDescriptionFetcher(fn func(nyaaID int) (string, error)) (restore func()) {
	prev := fetchDescription
	fetchDescription = fn
	forget := func() {
		descriptionSubsMu.Lock()
		descriptionSubs = map[int][]string{}
		descriptionSubsMu.Unlock()
	}
	forget()
	return func() { fetchDescription = prev; forget() }
}

// DescriptionSubtitleLanguages is the subtitle languages nyaaID's description lists, in the filters'
// vocabulary. read says whether there is a reading: kept from earlier, or read now when fetch is
// true. A reading with no language (the page lists none) is a reading too: the name's stands.
func DescriptionSubtitleLanguages(nyaaID int, fetch bool) (langs []string, read bool) {
	if nyaaID <= 0 {
		return nil, false
	}
	descriptionSubsMu.Lock()
	langs, read = descriptionSubs[nyaaID]
	descriptionSubsMu.Unlock()
	if read || !fetch {
		return langs, read
	}
	text, err := fetchDescription(nyaaID)
	if err != nil {
		logger.Logger.Debug().Err(err).Int("nyaa_id", nyaaID).Msg("Could not read a release's description for its subtitle languages")
		return nil, false
	}
	langs = subtitleLanguagesInDescription(text)
	descriptionSubsMu.Lock()
	descriptionSubs[nyaaID] = langs
	descriptionSubsMu.Unlock()
	return langs, true
}

// subtitleLanguagesInDescription reads the languages named in a description's subtitle segments:
// the rest of a line from its subtitle label, and, when the label stands alone, the lines after it
// up to a blank line or the next label. Elsewhere a language name is audio, a title or chatter.
func subtitleLanguagesInDescription(text string) []string {
	var out []string
	add := func(l string) {
		for _, have := range out {
			if have == l {
				return
			}
		}
		out = append(out, l)
	}
	read := func(segment string) {
		if reEnglishName.MatchString(segment) {
			add("en")
		}
		tags, lower := underscoresAsSpaces(segment), strings.ToLower(segment)
		for _, l := range subtitleLanguageMatchers {
			if l.reads(tags, lower, true) {
				add(l.lang)
			}
		}
		for _, c := range descriptionCodes {
			if c.re.MatchString(tags) {
				add(c.lang)
			}
		}
	}
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		at := reSubtitleLabel.FindStringIndex(lines[i])
		if at == nil {
			continue
		}
		rest := lines[i][at[1]:]
		read(rest)
		if strings.Trim(rest, " \t:*_`#>-|") != "" {
			continue
		}
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" && !reOtherLabel.MatchString(lines[i+1]) {
			i++
			read(lines[i])
		}
	}
	// In the name reading's order: English, then subtitleLanguageList's.
	rank := func(l string) int {
		if l == "en" {
			return -1
		}
		return slices.IndexFunc(subtitleLanguageList, func(x subtitleLanguage) bool { return x.lang == l })
	}
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}
