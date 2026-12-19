package nyaa

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Nyaa's Literature categories (the books spec, section 7), by the names the books side uses. Their
// own names and codes, never the anime ones: nyaa_sections and a queue's categories must not accept
// them, and an unknown anime name reads as 1_2 (decisions/231).
const (
	LiteratureEnglish    = "literature-english"     // 3_1, Literature - English-translated
	LiteratureNonEnglish = "literature-non-english" // 3_2, Literature - Non-English-translated
	LiteratureRaw        = "literature-raw"         // 3_3, Literature - Raw
)

var literatureCodes = map[string]string{
	LiteratureEnglish:    "3_1",
	LiteratureNonEnglish: "3_2",
	LiteratureRaw:        "3_3",
}

// bookSearchPages is how many pages a books search reads: most titles fit in one or two (75 rows a
// page, measured 2026-12-04), and sorted by size the packs and volumes come first.
const bookSearchPages = 2

// BookCandidate is one Literature release a books search found, with what its name says.
type BookCandidate struct {
	Row
	NyaaID  int         `json:"nyaa_id"`
	Release BookRelease `json:"release"`
}

// bookSearchURL is a Literature search page for query, sorted by size, biggest first: a weekly
// series fills its pages with chapters, and by size the volumes and packs come first (measured on
// One Piece, the books spec).
func bookSearchURL(category, query string, page int) string {
	params := url.Values{}
	params.Set("f", filterNone)
	params.Set("c", literatureCodes[category])
	params.Set("q", query)
	params.Set("s", "size")
	params.Set("o", "desc")
	if page > 1 {
		params.Set("p", strconv.Itoa(page))
	}
	return fmt.Sprintf("%s/?%s", getNyaaBaseURL(), params.Encode())
}

var (
	bookSearchMu    sync.Mutex
	bookSearchCache = map[string]bookSearchEntry{}
)

type bookSearchEntry struct {
	at   time.Time
	rows []Row
}

// bookSearchTTL keeps a books search's rows for picking one of them: the candidates' list and the
// download that follows cost one search.
const bookSearchTTL = 10 * time.Minute

// searchLiterature reads up to bookSearchPages pages of a Literature search, through fetchNyaaPage
// (the shared request gap, decisions/135).
func searchLiterature(category, query string) ([]Row, error) {
	key := category + "\x00" + strings.ToLower(query)
	bookSearchMu.Lock()
	if e, ok := bookSearchCache[key]; ok && time.Since(e.at) < bookSearchTTL {
		bookSearchMu.Unlock()
		return e.rows, nil
	}
	bookSearchMu.Unlock()
	var rows []Row
	for page := 1; page <= bookSearchPages; page++ {
		doc, err := fetchNyaaPage(bookSearchURL(category, query, page))
		if err != nil {
			if page == 1 {
				return nil, err
			}
			break
		}
		got := listRows(doc, category)
		rows = append(rows, got...)
		if len(got) < 75 {
			break
		}
	}
	bookSearchMu.Lock()
	if len(bookSearchCache) > 200 {
		bookSearchCache = map[string]bookSearchEntry{}
	}
	bookSearchCache[key] = bookSearchEntry{at: time.Now(), rows: rows}
	bookSearchMu.Unlock()
	return rows, nil
}

// SearchBookReleases searches Literature (English-translated until the per-title categories of
// build step 7) for each of queries and keeps the releases whose name, read by ParseBookRelease,
// matches one of titles. Bundles, video releases filed there by mistake and audiobooks (build step
// 9) are left out. Biggest first, each release once.
func SearchBookReleases(queries, titles []string) ([]BookCandidate, error) {
	var rows []Row
	var firstErr error
	for _, q := range queries {
		if strings.TrimSpace(q) == "" {
			continue
		}
		got, err := searchLiterature(LiteratureEnglish, q)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		rows = append(rows, got...)
	}
	out := MatchBookCandidates(ParseBookRows(rows), titles)
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// ParseBookRows reads each Literature row's name once, leaving out bundles, video releases filed
// there by mistake and audiobooks (build step 9). The online search and the daily sweep's offline
// matching share it, so the two can't drift (decisions/190's one matcher).
func ParseBookRows(rows []Row) []BookCandidate {
	out := make([]BookCandidate, 0, len(rows))
	for _, r := range rows {
		rel := ParseBookRelease(r.Name)
		if rel.Bundle || rel.Video || rel.Audiobook {
			continue
		}
		out = append(out, BookCandidate{Row: r, NyaaID: ParseNyaaID(r.DetailURL), Release: rel})
	}
	return out
}

// MatchBookCandidates keeps the parsed rows whose release matches one of titles: each release once
// (by magnet), biggest first.
func MatchBookCandidates(parsed []BookCandidate, titles []string) []BookCandidate {
	seen := map[string]bool{}
	var out []BookCandidate
	for _, c := range parsed {
		if seen[c.Magnet] || !BookReleaseMatches(c.Release, titles) {
			continue
		}
		seen[c.Magnet] = true
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b BookCandidate) int {
		switch {
		case a.Size > b.Size:
			return -1
		case a.Size < b.Size:
			return 1
		}
		return 0
	})
	return out
}

// IsLiteratureCategory says whether a row's category is one of the Literature ones: the anime side
// never judges those rows (decisions/232).
func IsLiteratureCategory(category string) bool {
	_, ok := literatureCodes[category]
	return ok
}

// BookReleaseMatches says whether a release's titles match one of the title's names, with the anime
// matcher's token rules applied to the parsed titles (never to the whole name, which carries
// volumes and groups).
func BookReleaseMatches(rel BookRelease, titles []string) bool {
	names := append([]string{rel.Title}, rel.AltTitles...)
	for _, n := range names {
		if strings.TrimSpace(n) == "" {
			continue
		}
		for _, t := range titles {
			if strings.TrimSpace(t) != "" && (TitleMatchesQuery(n, t) || TitleMatchesQuery(t, n)) {
				return true
			}
		}
	}
	return false
}

// FindBookCandidate is the cached search row with this Nyaa id, from a search of the last
// bookSearchTTL: what a download picked from the candidates' list adds.
func FindBookCandidate(nyaaID int) (Row, bool) {
	bookSearchMu.Lock()
	defer bookSearchMu.Unlock()
	for _, e := range bookSearchCache {
		if time.Since(e.at) >= bookSearchTTL {
			continue
		}
		for _, r := range e.rows {
			if ParseNyaaID(r.DetailURL) == nyaaID {
				return r, true
			}
		}
	}
	return Row{}, false
}

// ResetBookSearchCache forgets every books search, for tests.
func ResetBookSearchCache() {
	bookSearchMu.Lock()
	bookSearchCache = map[string]bookSearchEntry{}
	bookSearchMu.Unlock()
}

// LiteratureMaxPages is the deepest page Nyaa lists: page 101 of English Literature sorted by
// seeders answered 403 while page 1 still answered (measured 2026-12-19), so a listing shows at
// most 7500 releases.
const LiteratureMaxPages = 100

// LiteratureBySeeders is one page of English Literature sorted by seeders, most first, optionally
// narrowed by query: the past book scan's read (decisions/292). A page past LiteratureMaxPages is
// never asked for.
func LiteratureBySeeders(query string, page int) ([]Row, error) {
	if page < 1 || page > LiteratureMaxPages {
		return nil, fmt.Errorf("page %d is outside Nyaa's 1-%d", page, LiteratureMaxPages)
	}
	params := url.Values{}
	params.Set("f", filterNone)
	params.Set("c", literatureCodes[LiteratureEnglish])
	params.Set("q", query)
	params.Set("s", "seeders")
	params.Set("o", "desc")
	if page > 1 {
		params.Set("p", strconv.Itoa(page))
	}
	doc, err := fetchNyaaPage(fmt.Sprintf("%s/?%s", getNyaaBaseURL(), params.Encode()))
	if err != nil {
		return nil, fmt.Errorf("reading English Literature by seeders, page %d: %w", page, err)
	}
	return listRows(doc, LiteratureEnglish), nil
}
