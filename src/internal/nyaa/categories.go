package nyaa

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// Nyaa's anime categories the search can read, by the names config.json uses (decisions/180).
// Nyaa's fourth anime category, Anime Music Video (1_1), is left out: it holds OP/EDs, trailers and
// mis-filed episodes, and OP/EDs get a search of their own, which reads the whole section
// (opedSearchURL, decisions/211).
const (
	CategoryEnglish    = "english"     // 1_2, Anime - English-translated
	CategoryNonEnglish = "non-english" // 1_3, Anime - Non-English-translated
	CategoryRaw        = "raw"         // 1_4, Anime - Raw
)

// categoryCodes is each category's c= value, in the fallback order: a later category is searched
// only when the earlier ones found nothing (decisions/180).
var categoryCodes = []struct{ name, code string }{
	{CategoryEnglish, "1_2"},
	{CategoryNonEnglish, "1_3"},
	{CategoryRaw, "1_4"},
}

// Nyaa's f= values, read from its filter select: 0 No filter, 1 No remakes, 2 Trusted only.
const (
	filterNone        = "0"
	filterTrustedOnly = "2"
)

// Sections is which of Nyaa's anime categories a search reads, and whether it keeps the trusted
// uploaders only: config.json's nyaa_sections, and a download queue's own when it has some
// (decisions/180). The list is a set: the fallback order is fixed (Scopes).
type Sections struct {
	Categories  []string `json:"categories"`
	TrustedOnly bool     `json:"trusted_only"`
}

// DefaultSections is what the app searched before the setting: English-translated, every uploader.
func DefaultSections() Sections { return Sections{Categories: []string{CategoryEnglish}} }

// Validate refuses a category name Nyaa's anime section doesn't have here. An empty list is valid
// and reads as English-translated (Scopes): a PUT /config from a tab older than the setting sends
// none.
func (s Sections) Validate() error {
	for _, c := range s.Categories {
		if !slices.ContainsFunc(categoryCodes, func(k struct{ name, code string }) bool { return k.name == c }) {
			return fmt.Errorf("unknown Nyaa category %q: use %s", c, strings.Join(CategoryNames(), ", "))
		}
	}
	return nil
}

// KnownCategory is c when it names a category, else "" (English-translated): a category from a
// client is only a label for the release parser, never trusted as is.
func KnownCategory(c string) string {
	if slices.ContainsFunc(categoryCodes, func(k struct{ name, code string }) bool { return k.name == c }) {
		return c
	}
	return ""
}

// CategoryNames is every category name, in the fallback order.
func CategoryNames() []string {
	out := make([]string, len(categoryCodes))
	for i, k := range categoryCodes {
		out[i] = k.name
	}
	return out
}

// Normalized is the categories on in the fallback order, each once; none on (or none known) is
// English-translated.
func (s Sections) Normalized() Sections {
	out := Sections{TrustedOnly: s.TrustedOnly}
	for _, k := range categoryCodes {
		if slices.Contains(s.Categories, k.name) {
			out.Categories = append(out.Categories, k.name)
		}
	}
	if len(out.Categories) == 0 {
		out.Categories = []string{CategoryEnglish}
	}
	return out
}

// Scopes is one search per category on, in the fallback order.
func (s Sections) Scopes() []Scope {
	n := s.Normalized()
	out := make([]Scope, len(n.Categories))
	for i, c := range n.Categories {
		out[i] = Scope{Category: c, TrustedOnly: n.TrustedOnly}
	}
	return out
}

// Scope is where one search reads on Nyaa: one category, and every uploader or the trusted ones.
type Scope struct {
	Category    string
	TrustedOnly bool
	// offline, when set, is the stored rows the search judges instead of fetching Nyaa's pages
	// (WithOffline).
	offline *Offline
	// batchCeiling is the pack ceiling this search flags packs above, in bytes (0 = off), when
	// batchCeilingSet; else the pushed global one (decisions/197).
	batchCeiling    int64
	batchCeilingSet bool
	// counts, when set, says whether a matched row counts toward the pagination floor: the anime's
	// filters accept it (decisions/200). A row it refuses is still returned. Behind a pointer so a
	// Scope stays comparable.
	counts *func(TorrentResult) bool
	// noIgnoreList, when set, keeps the rows the ignore list drops (WithoutIgnoreList).
	noIgnoreList bool
}

// WithoutIgnoreList is the scope whose search keeps the releases the ignore list drops: the found
// files' search, which only reads which torrents hold the user's files and downloads nothing
// (decisions/288). Every other search keeps the list.
func (sc Scope) WithoutIgnoreList() Scope {
	sc.noIgnoreList = true
	return sc
}

// ignores reports whether the scope's search drops a release by name: the ignore list
// (ShouldIgnore), unless the scope is WithoutIgnoreList.
func (sc Scope) ignores(name string) bool { return !sc.noIgnoreList && ShouldIgnore(name) }

// WithCounts is the scope whose pagination floor counts only the rows counts accepts.
func (sc Scope) WithCounts(counts func(TorrentResult) bool) Scope {
	sc.counts = &counts
	return sc
}

// floorCount is how many results count toward the pagination floor: sure matches (decisions/172)
// under the pack ceiling (decisions/197) that the scope's counts accepts (decisions/200).
func (sc Scope) floorCount(results []TorrentResult) int {
	n := 0
	for _, r := range results {
		if !r.Unsure && !r.AboveCeiling && (sc.counts == nil || (*sc.counts)(r)) {
			n++
		}
	}
	return n
}

// WithBatchCeiling is the scope with its own pack ceiling, in GiB (<= 0 = off): a download queue's
// own limit, so the pagination floor counts what that queue can download (decisions/080).
func (sc Scope) WithBatchCeiling(gb float64) Scope {
	sc.batchCeilingSet = true
	sc.batchCeiling = 0
	if gb > 0 {
		sc.batchCeiling = int64(gb * (1 << 30))
	}
	return sc
}

// batchTooBig reports whether a pack exceeds the scope's ceiling. Size 0 (not parsed) passes, the
// same rule as daemon.filterBySize — a size that couldn't be read is no reason to drop it.
func (sc Scope) batchTooBig(size int64) bool {
	max := maxBatchSizeBytes.Load()
	if sc.batchCeilingSet {
		max = sc.batchCeiling
	}
	return max > 0 && size > 0 && size > max
}

// EnglishScope is the search the app made before the setting, and what a scope with no category
// reads as.
var EnglishScope = Scope{Category: CategoryEnglish}

// code is the scope's c= value; an unknown category reads as English-translated.
func (sc Scope) code() string {
	for _, k := range categoryCodes {
		if k.name == sc.Category {
			return k.code
		}
	}
	return categoryCodes[0].code
}

// searchURL is the search page for query in the scope, sorted by seeders (page 1; fetchSearchPages
// adds &p=N).
func searchURL(sc Scope, query string) string {
	params := url.Values{}
	params.Set("f", filterNone)
	if sc.TrustedOnly {
		params.Set("f", filterTrustedOnly)
	}
	params.Set("c", sc.code())
	params.Set("q", query)
	params.Set("s", "seeders")
	params.Set("o", "desc")
	return fmt.Sprintf("%s/?%s", getNyaaBaseURL(), params.Encode())
}

// category is the name a result of the scope records; a scope with no category is
// English-translated, as code() reads it.
func (sc Scope) category() string {
	if sc.Category == "" {
		return CategoryEnglish
	}
	return sc.Category
}
