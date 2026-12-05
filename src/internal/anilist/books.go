package anilist

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The books side of AniList (the books spec, section 3): its MANGA media, which hold manga,
// one-shots and light novels (format NOVEL). Kept apart from the anime reads on purpose: every
// anime query asks for type ANIME, and its caches key by bare media id or by user, so a manga read
// through them would be stored as "AniList doesn't know this anime" and the two lists would
// overwrite each other (decisions/229).

// BookMedia is one AniList MANGA media: what the books side reads of a title.
type BookMedia struct {
	Id     int         `json:"id"`
	IdMal  *int        `json:"idMal,omitempty"`
	Status MediaStatus `json:"status"`
	Format MediaFormat `json:"format"`
	Title  Title       `json:"title"`
	// Synonyms are AniList's other names of the title, read when matching release names.
	Synonyms []string `json:"synonyms"`
	// Volumes and Chapters are AniList's counts, set once the title is finished; nil while it runs.
	Volumes    *int       `json:"volumes"`
	Chapters   *int       `json:"chapters"`
	CoverImage CoverImage `json:"coverImage"`
	StartDate  FuzzyDate  `json:"startDate"`
}

// FuzzyDate is AniList's date with parts that may be unknown.
type FuzzyDate struct {
	Year *int `json:"year"`
}

// The kinds of book (the books spec, section 2).
const (
	BookKindManga      = "manga"
	BookKindLightNovel = "light_novel"
)

// Kind is the title's kind from its AniList format: a NOVEL is a light novel, MANGA and ONE_SHOT
// are manga. The release's files decide the kind of each download, not this.
func (b BookMedia) Kind() string {
	if b.Format == MediaFormatNovel {
		return BookKindLightNovel
	}
	return BookKindManga
}

// Name is the title to show: English, else romaji, else native.
func (b BookMedia) Name() string {
	for _, t := range []*string{b.Title.English, b.Title.Romaji, b.Title.Native} {
		if t != nil && strings.TrimSpace(*t) != "" {
			return strings.TrimSpace(*t)
		}
	}
	return "#" + strconv.Itoa(b.Id)
}

const bookFields = `
	id
	idMal
	status
	format
	title {
		english
		romaji
		native
	}
	synonyms
	volumes
	chapters
	coverImage {
		large
		medium
	}
	startDate {
		year
	}
`

var (
	// bookByIDCache holds the titles read by id, keyed by id: one read serves the book list, a
	// title's page and the book check. Volume counts change rarely, so it lives an hour, and the
	// expired entry serves while AniList is down. Not saved to disk: the book records keep each
	// title's name for when AniList can't be read (decisions/225).
	bookByIDCache = newTTLCache[*BookMedia]()
	// bookSearchCache holds book searches by lowercased term, as searchCache does for anime.
	bookSearchCache = newTTLCache[[]BookMedia]()
)

const (
	bookByIDTTL          = time.Hour
	bookSearchTTL        = 10 * time.Minute
	bookSearchMaxEntries = 1000
)

// SearchBooks searches AniList's MANGA media by term: manga, one-shots and light novels, 20 at
// most, with a bookSearchTTL cache. A cancelled or unreleased title is kept: its volumes may be out.
func SearchBooks(term string) ([]BookMedia, error) {
	key := strings.ToLower(strings.TrimSpace(term))
	if cached, ok := bookSearchCache.get(key); ok {
		return slices.Clone(cached), nil
	}
	query := `
		query SearchBooks($q: String) {
			Page(perPage: 20) {
				media(search: $q, type: MANGA, sort: SEARCH_MATCH) {` + bookFields + `}
			}
		}
	`
	type response struct {
		Data struct {
			Page struct {
				Media []BookMedia `json:"media"`
			} `json:"Page"`
		} `json:"data"`
	}
	resp, err := sendAnilistRequest[response](query, RequestVariables{"q": term}, PriorityDisposable)
	if err != nil {
		if errors.Is(err, ErrBudgetLow) {
			if stale, ok := bookSearchCache.getStale(key); ok {
				return slices.Clone(stale), nil
			}
		}
		return nil, err
	}
	if bookSearchCache.size() >= bookSearchMaxEntries {
		bookSearchCache.clear()
	}
	bookSearchCache.set(key, resp.Data.Page.Media, bookSearchTTL)
	return slices.Clone(resp.Data.Page.Media), nil
}

// GetBooksByIDs reads several titles by AniList MANGA media id in one query per 50, as
// GetMediaByIDs does for anime, with its three outcomes per id: a value (read), nil (AniList doesn't
// know the id, or it is no MANGA media), and absent (couldn't read; only then an error). An expired
// entry serves when AniList fails, with ErrFromCache.
func GetBooksByIDs(ids []int, priority Priority) (map[int]*BookMedia, error) {
	found := make(map[int]*BookMedia, len(ids))
	seen := make(map[int]bool, len(ids))
	var missing []int
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if cached, ok := bookByIDCache.get(strconv.Itoa(id)); ok {
			found[id] = copyBookMedia(cached)
			continue
		}
		missing = append(missing, id)
	}
	query := `
		query GetBooksByIDs($ids: [Int]) {
			Page(perPage: ` + strconv.Itoa(anilistMaxPerPage) + `) {
				media(id_in: $ids, type: MANGA) {` + bookFields + `}
			}
		}
	`
	type response struct {
		Data struct {
			Page struct {
				Media []BookMedia `json:"media"`
			} `json:"Page"`
		} `json:"data"`
	}
	for start := 0; start < len(missing); start += anilistMaxPerPage {
		chunk := missing[start:min(start+anilistMaxPerPage, len(missing))]
		resp, err := sendAnilistRequest[response](query, RequestVariables{"ids": chunk}, priority)
		if err != nil {
			fromCache := false
			for _, id := range missing[start:] {
				if stale, ok := bookByIDCache.getStale(strconv.Itoa(id)); ok {
					found[id] = copyBookMedia(stale)
					fromCache = true
				}
			}
			if fromCache {
				return found, ErrFromCache
			}
			return found, err
		}
		for i := range resp.Data.Page.Media {
			b := resp.Data.Page.Media[i]
			bookByIDCache.set(strconv.Itoa(b.Id), &b, bookByIDTTL)
			found[b.Id] = copyBookMedia(&b)
		}
		for _, id := range chunk {
			if _, ok := found[id]; !ok {
				bookByIDCache.set(strconv.Itoa(id), nil, bookByIDTTL)
				found[id] = nil
			}
		}
	}
	return found, nil
}

// copyBookMedia is a copy the caller may change without touching the cache.
func copyBookMedia(b *BookMedia) *BookMedia {
	if b == nil {
		return nil
	}
	c := *b
	c.Synonyms = slices.Clone(b.Synonyms)
	return &c
}
