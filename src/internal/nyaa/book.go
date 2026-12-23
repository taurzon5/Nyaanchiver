package nyaa

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// BookRelease is what a name in Nyaa's Literature categories says (the books spec, §4): the
// volumes and chapters it holds, its edition and source, who made it, and the hints that stand for
// its kind until its file list is read (§2). Not wired in yet: the titles and library step reads it.
//
// The name is a hint only. Which kind a release is comes from its files; which chapters a volume
// covers comes from nowhere (MangaDex was measured and doesn't know it).
type BookRelease struct {
	// Title is the name's first title. AltTitles are the others: "A | B" and "A / B", a parenthesis
	// next to the title ("(Gimai Seikatsu)"), a raw release's bracketed romaji
	// ("[Zettai ni … vol 01-14]") and a long parenthesis after the markers.
	Title     string   `json:"title"`
	AltTitles []string `json:"alt_titles,omitempty"`

	Volumes  []NumberRange `json:"volumes,omitempty"`
	Chapters []NumberRange `json:"chapters,omitempty"`
	// VolumeChapter says the name is one chapter of the volume it names ("Vol.01 Ch.003", "c003
	// (v01)"): it doesn't hold the volume. False for a volume listing its chapters
	// ("v01 (c001-008)") and for chapters joined to it ("v01 + 006") (decisions/226).
	VolumeChapter bool `json:"volume_chapter,omitempty"`
	// Unmarked is a bare number the name doesn't call a volume or a chapter: "One Piece 1150" (a
	// chapter), "[EHJR] Liar Liar 01 (LN)" (a volume), "Dementia 21" (the title's own number). Read
	// only when the name marks no volume and no chapter. The caller decides with what the name can't
	// say: a serialized title's number past its volumes is a chapter, a number that ends the AniList
	// title is the title's (decisions/226).
	Unmarked []NumberRange `json:"unmarked,omitempty"`
	// Extras are side volumes that aren't numbered with the rest, as written: "SS1-2", "GT15",
	// "LIGHT!", "Spin-off", "Extra Episode 001-002".
	Extras []string `json:"extras,omitempty"`

	// Edition is "colored", "omnibus", "premium" or the word before "Edition" ("perfect", "deluxe");
	// empty is the regular edition.
	Edition string `json:"edition,omitempty"`
	// Source is "digital" (an official digital release: "(Digital)", "DL版") or "scan"; empty when
	// the name says neither.
	Source    string   `json:"source,omitempty"`
	Publisher string   `json:"publisher,omitempty"`
	FanTL     bool     `json:"fan_tl,omitempty"`
	Groups    []string `json:"groups,omitempty"`
	Completed bool     `json:"completed,omitempty"`

	// Bundle is a release of many titles at once: weekly and monthly updates, a magazine issue, a
	// site archive in parts. It belongs to no title and is skipped; nothing else is read.
	Bundle bool `json:"bundle,omitempty"`
	// Video is a video release filed in Literature by mistake: skipped; nothing else is read.
	Video bool `json:"video,omitempty"`

	// The name's hints of the kind (§2), used only until the file list is read: "[Audiobook]",
	// "[LN]", "(Novel)", and the formats the name lists, in the order it lists them.
	Audiobook  bool     `json:"audiobook,omitempty"`
	LightNovel bool     `json:"light_novel,omitempty"`
	Formats    []string `json:"formats,omitempty"`
}

// NumberRange is a run of volumes or chapters, From to To; a single one has From == To. Decimal for
// the chapters released in parts ("1151.5"). Written as "1-16" or "1151.5" in JSON.
type NumberRange struct {
	From float64
	To   float64
}

func (r NumberRange) String() string {
	from := strconv.FormatFloat(r.From, 'f', -1, 64)
	if r.From == r.To {
		return from
	}
	return from + "-" + strconv.FormatFloat(r.To, 'f', -1, 64)
}

func (r NumberRange) MarshalJSON() ([]byte, error) { return json.Marshal(r.String()) }

func (r *NumberRange) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	from, to, isRange := strings.Cut(s, "-")
	var err error
	if r.From, err = strconv.ParseFloat(from, 64); err != nil {
		return fmt.Errorf("number range %q: %w", s, err)
	}
	r.To = r.From
	if isRange {
		if r.To, err = strconv.ParseFloat(to, 64); err != nil {
			return fmt.Errorf("number range %q: %w", s, err)
		}
	}
	return nil
}

const bookNumber = `(\d{1,4}(?:\.\d{1,2})?)`

var (
	// A bracket group: (…), […], {…}, 【…】. Not nested: "[Akuyaku Reijo (Kari) No Funto vol 01-04]"
	// is one bracket. Full-width parentheses are left alone: Japanese titles use them
	// ("悪役令嬢（仮）の奮闘").
	reBookToken = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]|\{[^{}]*\}|【[^【】]*】`)

	reBookExtension = regexp.MustCompile(`(?i)\.(?:epub|pdf|mobi|azw3|cbz|cbr|zip|rar|m4b|mp3)\s*$`)
	// A version date ("[v2024.12.08]"), stripped first: it isn't volume 2024.
	reBookVersionDate = regexp.MustCompile(`(?i)\bv\d{4}\.\d{1,2}\.\d{1,2}\b`)
	// A release's version in braces ("{v1.0}", "{2.0}", "{r3}"), stripped first too: "{v1.0}" read
	// as volume 1 (VLT's One Piece Re-Translation, v012-023 read as 1 and 12-23). Braces hold the
	// release's own tags, never its volumes; a version in a parenthesis or a bracket is left alone,
	// where "v1.5" can be a side volume.
	reBookVersionTag = regexp.MustCompile(`(?i)\{\s*[vr]?\d{1,2}(?:\.\d{1,2})*\s*\}`)

	reBookVolume = regexp.MustCompile(`(?i)\b(?:v|vol\.?|volumes?|band|books?)\s*` + bookNumber +
		`(?:\s*(?:-|~|&|‐|–)\s*(?:v|vol\.?)?\s*` + bookNumber + `\b)?`)
	// A list after a volume marker: "(Volumes 1, 2, 3, 76, 77, 78, 79, 80, 81, 82)". reBookVolume
	// reads only its first number. Only the measured shape: single whole numbers of up to three
	// digits, the list closing its bracket or ending the name. A range or a word after a comma is
	// not one: "Kingdom v01-70, 760-780" puts chapters there, "Vol. 3, 10th Anniversary" an
	// edition, and "v01-13, 99.9" a side volume (reBookCommaExtra).
	reBookVolumeList     = regexp.MustCompile(`(?i)\b(?:v|vol\.?|volumes?)\s*(\d{1,3}(?:\s*,\s*\d{1,3})+)\s*(?:[)\]}]|$)`)
	reBookVolumeJapanese = regexp.MustCompile(`第\s*` + bookNumber + `(?:\s*[-‐–~～]\s*` + bookNumber + `)?\s*巻`)
	// The number must end a word: "(c2c)" (cover to cover) is no chapter 2. Its version or extra part may
	// follow it ("c003v2", "c015x1"), or the "_" a file name has for a colon ("Chapter 3_ The Start").
	reBookChapter = regexp.MustCompile(`(?i)\b(?:ch(?:apters?)?\.?\s*|c)` + bookNumber +
		`(?:\s*[-~]\s*(?:ch\.?\s*|c)?` + bookNumber + `)?(?:[vx]\d{1,2})?(?:\b|_)`)
	// A chapter marker no title or tag looks like: "Ch. 3", "Chapter 3", "c15", "C003"; not "C3" (a
	// title's own) nor "(C102)" (the Comiket a doujin was sold at).
	reBookSureChapter = regexp.MustCompile(`^(?:(?i:ch)|C0|c)`)
	// A version in its own brackets: "c003 [v2]", "v05 (v2)" (blankVersion).
	reBookVersion = regexp.MustCompile(`(?i)\[v\d\]|\(v\d\)`)
	// "v001-111 + 1134-1176": after the volumes, a bare range joined with "+" is the chapters past them.
	reBookPlusChapters = regexp.MustCompile(`\+\s*` + bookNumber + `(?:\s*-\s*` + bookNumber + `)?\b`)
	// A bracket that holds only a range is volumes: "Demon Slayer (01-23)", "[LR] RAINBOW (01-22)".
	reBookBracketRange = regexp.MustCompile(`^\s*(\d{1,3})\s*-\s*(\d{1,3})\s*$`)
	reBookYear         = regexp.MustCompile(`^\s*(?:19|20)\d{2}(?:\s*-\s*(?:19|20)\d{2})?\s*$`)
	// A bare number: "One Piece 1150", "NeuN 01-49". Not one that names a season or a part.
	reBookBareNumber  = regexp.MustCompile(`(?:^|\s)` + bookNumber + `(?:\s*-\s*` + bookNumber + `)?(?:\s|$)`)
	reBookNumberNamer = regexp.MustCompile(`(?i)(?:season|part|arc|episode|phase|stage|act|no\.?|#)\s*$`)

	reBookExtras = regexp.MustCompile(`(?i)\bSS\s*\d+(?:\s*-\s*\d+)?\b|\bSS\b|\bGT\s*\d+\b|` +
		`\bextra\s+episodes?\s+\d+(?:\s*-\s*\d+)?|\bspin-?off\b|\bside\s+stor(?:y|ies)\b|\+\s*[A-Z]{2,}!`)
	// "v01-13, SS1-2, 99.9": a number after a comma, past the volumes, is a side volume.
	reBookCommaExtra = regexp.MustCompile(`,\s*(\d{1,4}\.\d{1,2})\b`)

	// The words that end a title in the bare text: a format, a kind, an edition, a source, a status.
	reBookMarkerWord = regexp.MustCompile(`(?i)\b(?:epubs?|pdf|mobi|azw3|cbz|cbr|docx|` +
		`light[- ]?novels?|web ?novels?|digital|colou?red|full[- ]colou?r|[a-z']+\s+edition|omnibus|` +
		`completed?|batch|audio ?books?|fan[- ]?(?:tl|translat\w*)|scanlations?|` +
		`(?:manga|manhwa|manhua)\s+(?:fr|de|es|it|pt|en))\b`)
	reBookLN = regexp.MustCompile(`\bLN\b`)
	reBookBy = regexp.MustCompile(`(?i)\bby\s+(kodansha|yen press|seven seas|viz media|viz|vertical|` +
		`j-novel club|square enix)\b`)

	// What a bracket holds besides a title or a group, stripped to see what is left.
	reBookTokenMarker = regexp.MustCompile(`(?i)\b(?:epubs?|pdf|mobi|azw3|cbz|cbr|docx|m4b|mp3|flac|only|` +
		`light[- ]?novels?|web ?novels?|novels?|ln|wn|` +
		`(?:digital|scan)(?:\s*sp)?(?:\s*-\s*\d+)?|colou?red(?:\s+comics)?|full[- ]colou?r|semi-couleur|couleur|` +
		`[a-z']+\s+edition|omnibus|premium|completed?|batch|audio ?books?|fan[- ]?(?:tl|translat\w*)|` +
		`manga|manhwa|manhua)\b|\b(?:ENG?|FR|DE|ES|IT|PT-?BR)\b|コミック|DL版|雑誌`)

	reBookEdition = regexp.MustCompile(`(?i)\b(?:(colou?red|semi-couleur|couleur|full[- ]colou?r)|(omnibus)|` +
		`(premium)|([a-z']+)\s+edition)\b`)
	reBookDigital   = regexp.MustCompile(`(?i)\bdigital\b|DL版`)
	reBookScan      = regexp.MustCompile(`(?i)\bscan(?:s|lations?)?\b`)
	reBookFanTL     = regexp.MustCompile(`(?i)fan[- ]?(?:tl|translat)|translations?\b|scanlations?`)
	reBookTLCredit  = regexp.MustCompile(`\bTLS?\b|[a-z]TL\b`)
	reBookCompleted = regexp.MustCompile(`(?i)\bcompleted?\b`)
	reBookAudiobook = regexp.MustCompile(`(?i)\baudio ?books?\b`)
	reBookNovel     = regexp.MustCompile(`(?i)\b(?:light[- ]?novels?|web ?novels?|novels?)\b`)
	reBookJNovel    = regexp.MustCompile(`(?i)\bj-novel\b`)

	reBookBundle = regexp.MustCompile(`(?i)\b(?:weekly|monthly)\b.*\bupdates?\b|\bebook collection\b|` +
		`\[雑誌\]|\d{4}年\s*\d+\s*号|\b\d{4}\s+No\.\s*\d+|\(\s*\d+\s*/\s*\d+\s*\)|` +
		// An author's collection that lists its titles ("Akira Toriyama Complete Collection … [Dr.
		// Slump, Dragon Ball, …]") and the many-series light novel packs ("Officially Translated
		// Light Novels (LNs) v24.02"), read live 2026-12-19.
		`\bcomplete collection\b[^\[]*\[[^\]]*,[^\]]*\]|\bofficially translated light novels\b|\(LNs\)`)
	reBookVideo = regexp.MustCompile(`(?i)\b(?:480|540|576|720|1080|2160)p\b|\b(?:x26[45]|hevc|avc|h\.?26[45])\b|` +
		`\bweb-?(?:rip|dl)\b`)

	reBookTitleSplit   = regexp.MustCompile(`\s*\|\s*|\s+/\s+`)
	reBookGroupSplit   = regexp.MustCompile(`\s*,\s*|\s+&\s+`)
	reBookTrailingKind = regexp.MustCompile(`(?i)\s+(?:light\s+)?novels?$`)
	reBookTrailingTag  = regexp.MustCompile(`\s-\s+([\p{L}\p{N}][\p{L}\p{N}._-]*)\s*$`)
)

// bookFormats are the formats a name can list (§2's table), as written in file extensions.
var bookFormats = []string{"epub", "pdf", "mobi", "azw3", "cbz", "cbr", "docx", "m4b", "mp3", "flac"}

// bookPublishers are the publishers a bracket can name, matched on the whole bracket, with their
// imprints under the parent's name: an audiobook from Yen Audio is a Yen Press release.
var bookPublishers = []struct {
	re   *regexp.Regexp
	name string
}{
	{regexp.MustCompile(`(?i)^(?:yen ?press|yen audio|yen on)$`), "yen press"},
	{regexp.MustCompile(`(?i)^(?:seven seas(?: entertainment| siren)?|airship|ghost ship)$`), "seven seas"},
	{regexp.MustCompile(`(?i)^(?:j-?novel club|jnc)$`), "j-novel club"},
	{regexp.MustCompile(`(?i)^kodansha(?: usa| comics)?$`), "kodansha"},
	{regexp.MustCompile(`(?i)^viz(?: media)?$`), "viz media"},
	{regexp.MustCompile(`(?i)^vertical$`), "vertical"},
	{regexp.MustCompile(`(?i)^cross infinite world$`), "cross infinite world"},
	{regexp.MustCompile(`(?i)^tokyo ?pop$`), "tokyopop"},
	{regexp.MustCompile(`(?i)^square enix(?: manga)?$`), "square enix"},
	{regexp.MustCompile(`(?i)^dark horse$`), "dark horse"},
	{regexp.MustCompile(`(?i)^one peace books$`), "one peace books"},
	{regexp.MustCompile(`(?i)^tantor media$`), "tantor media"},
	{regexp.MustCompile(`(?i)^dreamscape (?:media|lore)$`), "dreamscape media"},
	{regexp.MustCompile(`(?i)^random house audio$`), "random house audio"},
}

func bookPublisher(s string) string {
	s = strings.TrimSpace(s)
	for _, p := range bookPublishers {
		if p.re.MatchString(s) {
			return p.name
		}
	}
	return ""
}

// bookToken is one bracket group of the name.
type bookToken struct {
	start, end int
	open       byte // '(' for a parenthesis, '[' for a bracket, 【 and a brace included
	content    string
	leading    bool // at the start of the name, before the title
	brace      bool // written in braces: a tag (an arc, a version) more often than the group

	marker    bool   // holds only markers: a format, a kind, a year, a range, an edition…
	publisher string // the whole bracket names a publisher
	numbered  string // holds a volume or chapter marker and a title: the title, the marker stripped
}

// ParseBookRelease reads a release name from Nyaa's Literature categories. It never fails: what it
// can't read stays empty. Pinned by the golden set in testdata/book-names.json.
func ParseBookRelease(name string) BookRelease {
	var r BookRelease
	r.Formats = bookNameFormats(name)

	name = reBookExtension.ReplaceAllString(name, "")
	name = reBookVersionDate.ReplaceAllString(name, "")
	name = reBookVersionTag.ReplaceAllString(name, "")
	tokens := bookTokens(name)
	bare := maskBookTokens(name, tokens)

	if bundle, video := reBookBundle.MatchString(name), reBookVideo.MatchString(name); bundle || video {
		return BookRelease{Title: collapseSpaces(bare), Bundle: bundle, Video: video && !bundle}
	}

	r.Audiobook = reBookAudiobook.MatchString(name)
	// "J-Novel Club" is a publisher's name, and it publishes manga too: not a hint.
	r.LightNovel = reBookNovel.MatchString(reBookJNovel.ReplaceAllString(name, "")) || reBookLN.MatchString(name)
	r.Completed = reBookCompleted.MatchString(name)
	r.FanTL = reBookFanTL.MatchString(name) || reBookTLCredit.MatchString(name)
	switch {
	case reBookDigital.MatchString(name):
		r.Source = "digital"
	case reBookScan.MatchString(name):
		r.Source = "scan"
	}
	if m := reBookEdition.FindStringSubmatch(name); m != nil {
		switch {
		case m[1] != "":
			r.Edition = "colored"
		case m[2] != "":
			r.Edition = "omnibus"
		case m[3] != "":
			r.Edition = "premium"
		case !strings.EqualFold(m[4], "digital"):
			r.Edition = strings.ToLower(m[4])
		}
	}

	numbered := blankVersion(name)
	r.Volumes, r.Chapters = bookNumbers(numbered, tokens)
	r.VolumeChapter = isVolumeChapter(numbered, r.Volumes)

	titleStart := 0
	for _, t := range tokens {
		if t.leading {
			titleStart = t.end
		}
	}
	// A title can follow its volume: "(shiina) Vol 1 - I've Became Able to …".
	titleEnd, numberAt := bookTitleEnd(bare, tokens, titleStart)
	if trimBookTitle(bare[titleStart:titleEnd]) == "" && numberAt >= 0 {
		titleStart = numberAt
		titleEnd, _ = bookTitleEnd(bare, tokens, titleStart)
	}

	if len(r.Volumes) == 0 && len(r.Chapters) == 0 {
		if at, n, ok := bookBareNumber(bare, titleStart); ok {
			r.Unmarked = []NumberRange{n}
			titleEnd = min(titleEnd, at)
		}
	}

	titles := bookTitles(bare[titleStart:titleEnd])
	// "Ascendance of a Bookworm + Fanbooks + Short Stories": what follows " + " is side books, not the
	// title (read live 2026-12-19). Kept apart and added to the extras once those are read.
	var plusExtras []string
	for i, t := range titles {
		if parts := strings.Split(t, " + "); len(parts) > 1 && strings.TrimSpace(parts[0]) != "" {
			titles[i] = strings.TrimSpace(parts[0])
			for _, p := range parts[1:] {
				if p = strings.TrimSpace(p); p != "" {
					plusExtras = append(plusExtras, p)
				}
			}
		}
	}
	if len(titles) > 0 {
		r.Title, r.AltTitles = titles[0], titles[1:]
	}

	// braceGroups are the groups read from braces: an arc tag ("{Alabasta}") sits after the group's
	// parenthesis, so a brace is the group only when nothing else names one, a leading bracket
	// included ("{Digital} {Coco}").
	var groups, braceGroups [][]string
	for i, t := range tokens {
		switch {
		case t.publisher != "":
			if r.Publisher == "" {
				r.Publisher = t.publisher
			}
		case t.numbered != "":
			r.AltTitles = append(r.AltTitles, t.numbered)
		case t.marker, t.leading:
			// A marker was read above. A leading bracket is the group only when no other is.
		case reBookTLCredit.MatchString(t.content) || reBookFanTL.MatchString(t.content):
			groups = append(groups, bookGroupNames(t.content))
		case t.start < titleEnd && t.open == '(':
			// A parenthesis beside the title is another title ("(Gimai Seikatsu)"), unless it is a
			// one-word author followed by the year: "Dandara (Kira) (2022)".
			if !isBookAuthor(t, tokens[i+1:], name) {
				r.AltTitles = append(r.AltTitles, strings.TrimSpace(t.content))
			}
		case t.start >= titleEnd && len(strings.Fields(t.content)) >= 3 && !strings.ContainsAny(t.content, ",&"):
			r.AltTitles = append(r.AltTitles, strings.TrimSpace(t.content))
		case t.brace:
			braceGroups = append(braceGroups, bookGroupNames(t.content))
		default:
			groups = append(groups, bookGroupNames(t.content))
		}
	}
	if m := reBookTrailingTag.FindStringSubmatch(bare[titleEnd:]); m != nil && len(tokens) > 0 &&
		tokens[len(tokens)-1].end <= len(name)-len(m[0]) {
		groups = append(groups, []string{strings.ToLower(m[1])})
	}
	if len(groups) > 0 {
		r.Groups = groups[len(groups)-1]
	} else {
		for _, t := range tokens {
			if t.leading && !t.marker && !t.brace && t.open == '[' && !strings.ContainsFunc(t.content, unicode.IsSpace) {
				r.Groups = []string{strings.ToLower(t.content)}
				break
			}
		}
		if r.Groups == nil && len(braceGroups) > 0 {
			r.Groups = braceGroups[len(braceGroups)-1]
		}
	}
	if r.Publisher == "" {
		if m := reBookBy.FindStringSubmatch(bare); m != nil {
			r.Publisher = bookPublisher(m[1])
		}
	}

	r.Extras = bookExtras(name[titleEnd:], len(r.Volumes) > 0)
	r.Extras = append(r.Extras, plusExtras...)
	r.AltTitles = dedupeBookTitles(r.Title, r.AltTitles)
	if r.Title == "" && len(r.AltTitles) > 0 {
		r.Title, r.AltTitles = r.AltTitles[0], r.AltTitles[1:]
	}
	if len(r.AltTitles) == 0 {
		r.AltTitles = nil
	}
	return r
}

// bookTokens finds the name's bracket groups and reads what each one is, apart from where it sits.
func bookTokens(name string) []bookToken {
	var out []bookToken
	leading := true
	prev := 0
	for _, loc := range reBookToken.FindAllStringIndex(name, -1) {
		if strings.TrimSpace(name[prev:loc[0]]) != "" {
			leading = false
		}
		prev = loc[1]
		raw := name[loc[0]:loc[1]]
		t := bookToken{start: loc[0], end: loc[1], open: '[', leading: leading, brace: raw[0] == '{'}
		switch {
		case raw[0] == '(':
			t.open = '('
			t.content = raw[1 : len(raw)-1]
		case strings.HasPrefix(raw, "【"):
			t.content = strings.TrimSuffix(strings.TrimPrefix(raw, "【"), "】")
		default:
			t.content = raw[1 : len(raw)-1]
		}
		t.publisher = bookPublisher(t.content)
		// unnumbered is the bracket without its volume or chapter marker: the title a raw release
		// writes beside it ("Zettai ni … vol 01-14"). Whether anything but markers is left is
		// read with every marker stripped.
		unnumbered := t.content
		hasNumber := false
		for _, re := range []*regexp.Regexp{reBookVolume, reBookVolumeJapanese, reBookChapter} {
			if re.MatchString(unnumbered) {
				hasNumber = true
				unnumbered = re.ReplaceAllString(unnumbered, " ")
			}
		}
		stripped := reBookExtras.ReplaceAllString(unnumbered, " ")
		stripped = reBookTokenMarker.ReplaceAllString(stripped, " ")
		left := strings.Trim(collapseSpaces(stripped), " -–—:,|~/+.!")
		switch {
		case t.publisher != "":
		case reBookYear.MatchString(t.content), reBookBracketRange.MatchString(t.content):
			t.marker = true
		case !strings.ContainsFunc(left, unicode.IsLetter):
			t.marker = true
		case hasNumber:
			t.numbered = trimBookTitle(collapseSpaces(unnumbered))
		}
		out = append(out, t)
	}
	return out
}

// maskBookTokens blanks the bracket groups out of the name, byte for byte, so that positions in the
// bare text are positions in the name.
func maskBookTokens(name string, tokens []bookToken) string {
	b := []byte(name)
	for _, t := range tokens {
		for i := t.start; i < t.end; i++ {
			b[i] = ' '
		}
	}
	return string(b)
}

// bookTitleEnd is where the title ends in the bare text, from start: the first volume or chapter
// marker, the first marker word, "by <publisher>", or the first bracket that holds only markers or a
// publisher. numberAt is where the text past the first volume or chapter marker starts, or -1.
func bookTitleEnd(bare string, tokens []bookToken, start int) (end, numberAt int) {
	end, numberAt = len(bare), -1
	for _, re := range []*regexp.Regexp{reBookVolume, reBookVolumeJapanese, reBookChapter} {
		if loc := re.FindStringIndex(bare[start:]); loc != nil && start+loc[0] < end {
			end, numberAt = start+loc[0], start+loc[1]
		}
	}
	for _, re := range []*regexp.Regexp{reBookMarkerWord, reBookLN, reBookBy} {
		if loc := re.FindStringIndex(bare[start:]); loc != nil && start+loc[0] < end {
			end = start + loc[0]
		}
	}
	for _, t := range tokens {
		if t.start >= start && t.start < end && !t.leading && (t.marker || t.publisher != "") {
			end = t.start
			break
		}
	}
	return end, numberAt
}

// bookBareNumber is the first bare number in the bare text after the title starts and before the
// first marker word: "One Piece 1150", "Naruto Hiden Series (2015) 1-6". Not one at the very start,
// which is the title's ("86 Eighty-Six"), nor one that names a season or a part.
func bookBareNumber(bare string, start int) (int, NumberRange, bool) {
	stop := len(bare)
	for _, re := range []*regexp.Regexp{reBookMarkerWord, reBookLN} {
		if loc := re.FindStringIndex(bare[start:]); loc != nil {
			stop = min(stop, start+loc[0])
		}
	}
	region := bare[start:stop]
	for _, m := range reBookBareNumber.FindAllStringSubmatchIndex(region, -1) {
		before := region[:m[2]]
		if strings.TrimSpace(before) == "" || reBookNumberNamer.MatchString(before) {
			continue
		}
		return start + m[2], bookRange(region, m[2:6]), true
	}
	return 0, NumberRange{}, false
}

// bookNumbers reads the volumes and chapters the whole name marks, brackets included.
func bookNumbers(name string, tokens []bookToken) (volumes, chapters []NumberRange) {
	firstVolume := -1
	for _, re := range []*regexp.Regexp{reBookVolume, reBookVolumeJapanese} {
		for _, m := range re.FindAllStringSubmatchIndex(name, -1) {
			volumes = append(volumes, bookRange(name, m[2:6]))
			if firstVolume < 0 || m[0] < firstVolume {
				firstVolume = m[0]
			}
		}
	}
	for _, m := range reBookVolumeList.FindAllStringSubmatch(name, -1) {
		for _, item := range strings.Split(m[1], ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(item)); err == nil {
				volumes = append(volumes, NumberRange{From: float64(n), To: float64(n)})
			}
		}
	}
	for _, t := range tokens {
		if m := reBookBracketRange.FindStringSubmatchIndex(t.content); m != nil {
			volumes = append(volumes, bookRange(t.content, m[2:6]))
		}
	}
	for _, m := range reBookChapter.FindAllStringSubmatchIndex(name, -1) {
		chapters = append(chapters, bookRange(name, m[2:6]))
	}
	if firstVolume >= 0 {
		for _, m := range reBookPlusChapters.FindAllStringSubmatchIndex(name[firstVolume:], -1) {
			chapters = append(chapters, bookRange(name[firstVolume:], m[2:6]))
		}
	}
	return mergeBookRanges(volumes), mergeBookRanges(chapters)
}

// sureChapters are the places of the chapters written as one (reBookSureChapter), as
// FindAllStringSubmatchIndex gives them.
func sureChapters(name string) [][]int {
	var out [][]int
	for _, m := range reBookChapter.FindAllStringSubmatchIndex(name, -1) {
		if reBookSureChapter.MatchString(name[m[0]:m[1]]) {
			out = append(out, m)
		}
	}
	return out
}

// firstVolume is where the name's first volume marker is, or nil.
func firstVolume(name string) []int {
	var first []int
	for _, re := range []*regexp.Regexp{reBookVolume, reBookVolumeJapanese} {
		if m := re.FindStringIndex(name); m != nil && (first == nil || m[0] < first[0]) {
			first = m
		}
	}
	return first
}

// blankVersion blanks the version a volume or a chapter has after it, "[v2]", which is no volume: in
// square brackets always, in a parenthesis when the name has its volume elsewhere ("v01 c003 (v2)";
// alone, "c003 (v2)" is chapter 3 of volume 2). The rest of the name keeps its places.
func blankVersion(name string) string {
	first := firstVolume(name)
	if chapters := sureChapters(name); len(chapters) > 0 && (first == nil || chapters[0][0] < first[0]) {
		first = chapters[0]
	}
	if first == nil {
		return name
	}
	after := first[1]
	for _, m := range reBookVersion.FindAllStringIndex(name[after:], -1) {
		from, to := after+m[0], after+m[1]
		blanked := name[:from] + strings.Repeat(" ", to-from) + name[to:]
		if name[from] == '[' || firstVolume(blanked) != nil {
			name = blanked
		}
	}
	return name
}

// isVolumeChapter says whether the name is one chapter of the volume it names (VolumeChapter): one
// chapter, one volume, and nothing joining the two ("v01 + c006" is the volume and a chapter past
// it). Only a chapter written as one counts: a whole volume misread here would never download.
func isVolumeChapter(name string, volumes []NumberRange) bool {
	at := firstVolume(name)
	if at == nil || len(volumes) != 1 || volumes[0].From != volumes[0].To {
		return false
	}
	places := sureChapters(name)
	var chapters []NumberRange
	for _, m := range places {
		chapters = append(chapters, bookRange(name, m[2:6]))
	}
	if chapters = mergeBookRanges(chapters); len(chapters) != 1 || chapters[0].From != chapters[0].To {
		return false
	}
	from, to := min(at[1], places[0][1]), max(at[0], places[0][0])
	if from >= to {
		return true
	}
	// "&" joins only right before the second marker: a chapter's title has its own ("Wine & Cheese").
	between := name[from:to]
	return !strings.Contains(between, "+") && !strings.HasSuffix(strings.TrimRight(between, " (["), "&")
}

// bookRange reads a number and an optional end from a submatch's two index pairs.
func bookRange(s string, idx []int) NumberRange {
	from, _ := strconv.ParseFloat(s[idx[0]:idx[1]], 64)
	r := NumberRange{From: from, To: from}
	if idx[2] >= 0 {
		to, _ := strconv.ParseFloat(s[idx[2]:idx[3]], 64)
		if to >= from {
			r.To = to
		}
	}
	return r
}

// MergeNumberRanges sorts the ranges and joins those that overlap or touch: "V1" and "v000-v105"
// are 0-105.
func MergeNumberRanges(in []NumberRange) []NumberRange { return mergeBookRanges(slices.Clone(in)) }

// mergeBookRanges sorts the ranges in place and joins those that overlap or touch.
func mergeBookRanges(in []NumberRange) []NumberRange {
	if len(in) == 0 {
		return nil
	}
	sort.Slice(in, func(i, j int) bool { return in[i].From < in[j].From })
	out := []NumberRange{in[0]}
	for _, r := range in[1:] {
		last := &out[len(out)-1]
		if r.From <= last.To+1 {
			last.To = max(last.To, r.To)
			continue
		}
		out = append(out, r)
	}
	return out
}

// bookTitles splits the bare text before the markers into its titles: "A | B", "A / B".
func bookTitles(s string) []string {
	var out []string
	for _, part := range reBookTitleSplit.Split(collapseSpaces(s), -1) {
		part = trimBookTitle(reBookTrailingKind.ReplaceAllString(trimBookTitle(part), ""))
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// isBookAuthor says whether a parenthesis beside the title is its author: one Latin word, then the
// year — "Contes du Japon d'autrefois (Hanawa) (2008)", the French uploads' layout.
func isBookAuthor(t bookToken, after []bookToken, name string) bool {
	if strings.ContainsFunc(t.content, unicode.IsSpace) || strings.ContainsFunc(t.content, isCJK) {
		return false
	}
	return len(after) > 0 && reBookYear.MatchString(after[0].content) &&
		strings.TrimSpace(name[t.end:after[0].start]) == ""
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// bookGroupNames splits a group bracket into its members: "(1r0n, Rillant)", "[Stick & Oak]".
func bookGroupNames(s string) []string {
	var out []string
	for _, part := range reBookGroupSplit.Split(s, -1) {
		part = strings.ToLower(strings.TrimSpace(part))
		if strings.ContainsFunc(part, unicode.IsLetter) {
			out = append(out, part)
		}
	}
	return out
}

// bookExtras reads the side volumes past the title, in the order the name lists them.
func bookExtras(tail string, hasVolumes bool) []string {
	type found struct {
		at   int
		text string
	}
	var all []found
	for _, loc := range reBookExtras.FindAllStringIndex(tail, -1) {
		all = append(all, found{loc[0], strings.TrimSpace(strings.TrimPrefix(collapseSpaces(tail[loc[0]:loc[1]]), "+"))})
	}
	if hasVolumes {
		for _, m := range reBookCommaExtra.FindAllStringSubmatchIndex(tail, -1) {
			all = append(all, found{m[2], tail[m[2]:m[3]]})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].at < all[j].at })
	var out []string
	for _, f := range all {
		if !slices.Contains(out, f.text) {
			out = append(out, f.text)
		}
	}
	return out
}

// bookNameFormats lists the formats a name names, in its order: "(EPUB + PDF)", "pdf&epub", ".epub".
// Whole words only: the group "SpicyEPUBs" names none.
func bookNameFormats(name string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		w = strings.ToLower(w)
		if !slices.Contains(bookFormats, w) {
			w = strings.TrimSuffix(w, "s")
		}
		if slices.Contains(bookFormats, w) && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

func dedupeBookTitles(title string, alts []string) []string {
	var out []string
	seen := map[string]bool{strings.ToLower(title): true}
	for _, a := range alts {
		a = strings.TrimSpace(a)
		if a == "" || seen[strings.ToLower(a)] {
			continue
		}
		seen[strings.ToLower(a)] = true
		out = append(out, a)
	}
	return out
}

func collapseSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

// trimBookTitle takes the separators off a title's ends: "Silver Mountain -", "Rhapsody,",
// "- I've Became Able". A dash glued to a word is the title's own and stays:
// "Re ZERO -Starting Life in Another World-", "フラワーナイトガール -prequel-".
func trimBookTitle(s string) string {
	s = strings.TrimSpace(s)
	for s != "" {
		first, _ := utf8.DecodeRuneInString(s)
		last, size := utf8.DecodeLastRuneInString(s)
		switch {
		case strings.ContainsRune(":,|/+", last),
			strings.ContainsRune("-–—", last) && (len(s) == size || strings.HasSuffix(strings.TrimRight(s[:len(s)-size], "-–—"), " ")):
			s = strings.TrimSpace(s[:len(s)-size])
		case strings.ContainsRune(":,|/+", first),
			strings.ContainsRune("-–—", first) && strings.HasPrefix(strings.TrimLeft(s, "-–—"), " "):
			s = strings.TrimSpace(s[utf8.RuneLen(first):])
		default:
			return s
		}
	}
	return s
}
