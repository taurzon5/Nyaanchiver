package anilist

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

// The reading lists: the titles an account reads, from AniList's MANGA list and MAL's manga list
// (the books spec, section 3). Kept apart from the anime lists' caches, which key by user and
// statuses and would be overwritten by a manga list read with the same statuses (decisions/229).

// ReadingEntry is one title on a reading list, mapped to its AniList MANGA media id.
type ReadingEntry struct {
	Media  BookMedia       `json:"media"`
	Status MediaListStatus `json:"status"`
	// ProgressVolumes is the volumes read, Progress the chapters read.
	ProgressVolumes int `json:"progressVolumes"`
	Progress        int `json:"progress"`
}

var (
	// readingListCache holds each account's reading list, by source, user and statuses: read at most
	// every bookListTTL, and the expired copy serves while the source is down. In memory only.
	readingListCache = newTTLCache[[]ReadingEntry]()
	// malMangaListCache holds MAL's raw manga entries by user; malMangaIDMapCache maps a MAL manga id
	// to its AniList id (0: none). MAL's anime and manga ids are separate namespaces that overlap, so
	// they never share the anime caches (decisions/229).
	malMangaListCache  = newTTLCache[[]malMangaEntry]()
	malMangaIDMapCache = newTTLCache[int]()
)

// bookListTTL is how often a reading list is read: the lists change when the user edits them, and
// every read is a request against AniList's 30 a minute (decisions/230).
const bookListTTL = 30 * time.Minute

func readingListKey(source, user string, statuses []string) string {
	return source + "\x00" + user + "\x00" + strings.Join(statuses, "\x00")
}

// GetReadingList is an AniList account's MANGA list in statuses: manga, one-shots and light novels,
// with the volumes and chapters read. An empty statuses reads nothing. On failure the expired copy
// serves, with ErrFromCache.
func GetReadingList(user string, statuses []string) ([]ReadingEntry, error) {
	if len(statuses) == 0 {
		return nil, nil
	}
	key := readingListKey("anilist", user, statuses)
	if cached, ok := readingListCache.get(key); ok {
		return slices.Clone(cached), nil
	}
	query := `
		query GetReadingList($userName: String, $statuses: [MediaListStatus], $page: Int) {
			Page(page: $page, perPage: ` + strconv.Itoa(anilistMaxPerPage) + `) {
				pageInfo {
					hasNextPage
				}
				mediaList(userName: $userName, type: MANGA, status_in: $statuses) {
					status
					progress
					progressVolumes
					media {` + bookFields + `}
				}
			}
		}
	`
	list, err := fetchMediaListPages[ReadingEntry](query, RequestVariables{"userName": user, "statuses": statuses}, PriorityCritical)
	if err != nil {
		if stale, ok := readingListCache.getStale(key); ok {
			return slices.Clone(stale), ErrFromCache
		}
		return nil, err
	}
	for i := range list {
		b := list[i].Media
		bookByIDCache.set(strconv.Itoa(b.Id), &b, bookByIDTTL)
	}
	readingListCache.set(key, list, bookListTTL)
	return slices.Clone(list), nil
}

// malMangaListURL is the endpoint MAL's own manga list page loads from, as malListURL for anime.
// Its fields were measured on 2026-12-05 on a public list: manga_id, manga_title, status (1 reading,
// 2 completed, 3 on hold, 4 dropped, 6 plan to read), num_read_volumes, num_read_chapters,
// is_rereading (an int there; read as anything, as is_rewatching).
var malMangaListURL = "https://myanimelist.net/mangalist/%s/load.json?status=7&offset=%d"

type malMangaEntry struct {
	MalID    int
	Status   MediaListStatus
	Volumes  int
	Chapters int
}

// fetchMALMangaList reads the whole manga list as fetchMALList reads the anime one: every page until
// a short one, all or nothing, and an error past maxMALListPages so the caller serves its stale copy
// (decisions/118).
func fetchMALMangaList(user string) ([]malMangaEntry, error) {
	type item struct {
		MangaID         int `json:"manga_id"`
		Status          int `json:"status"`
		NumReadVolumes  int `json:"num_read_volumes"`
		NumReadChapters int `json:"num_read_chapters"`
		IsRereading     any `json:"is_rereading"`
	}
	var entries []malMangaEntry
	for pagesRead := 0; ; pagesRead++ {
		if pagesRead == maxMALListPages {
			return nil, fmt.Errorf("myanimelist: manga list of %q still has more pages after %d pages", user, maxMALListPages)
		}
		offset := pagesRead * malPageSize
		req, err := http.NewRequest(http.MethodGet, fmt.Sprintf(malMangaListURL, url.PathEscape(user), offset), nil)
		if err != nil {
			return nil, fmt.Errorf("error creating MAL request: %w", err)
		}
		resp, err := httpDo(req)
		if err != nil {
			return nil, fmt.Errorf("error requesting MAL manga list: %w", err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("error reading MAL manga list: %w", err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("myanimelist returned %d for user %q", resp.StatusCode, user)
		}
		var page []item
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("error decoding MAL manga list: %w", err)
		}
		for _, it := range page {
			status, ok := malStatus(it.Status, fmt.Sprint(it.IsRereading) == "1")
			if !ok || it.MangaID == 0 {
				continue
			}
			entries = append(entries, malMangaEntry{MalID: it.MangaID, Status: status, Volumes: it.NumReadVolumes, Chapters: it.NumReadChapters})
		}
		if len(page) < malPageSize {
			break
		}
	}
	if len(entries) == 0 {
		return nil, ErrMALEmpty
	}
	return entries, nil
}

// mapMALMangaIDs resolves MAL manga ids to AniList MANGA ids through idMal_in, 50 per query; 0 =
// AniList has no counterpart. Its own cache: a MAL manga id is not the MAL anime id of the same
// number.
func mapMALMangaIDs(malIDs []int, priority Priority) (map[int]int, error) {
	mapped := make(map[int]int, len(malIDs))
	var missing []int
	for _, id := range malIDs {
		if mediaID, ok := malMangaIDMapCache.get(strconv.Itoa(id)); ok {
			mapped[id] = mediaID
			continue
		}
		missing = append(missing, id)
	}
	query := `
		query MapMALMangaIDs($ids: [Int]) {
			Page(perPage: ` + strconv.Itoa(anilistMaxPerPage) + `) {
				media(idMal_in: $ids, type: MANGA) {
					id
					idMal
				}
			}
		}
	`
	type response struct {
		Data struct {
			Page struct {
				Media []struct {
					ID    int  `json:"id"`
					IDMal *int `json:"idMal"`
				} `json:"media"`
			} `json:"Page"`
		} `json:"data"`
	}
	for start := 0; start < len(missing); start += anilistMaxPerPage {
		chunk := missing[start:min(start+anilistMaxPerPage, len(missing))]
		resp, err := sendAnilistRequest[response](query, RequestVariables{"ids": chunk}, priority)
		if err != nil {
			fromCache := false
			for _, id := range missing[start:] {
				if stale, ok := malMangaIDMapCache.getStale(strconv.Itoa(id)); ok {
					mapped[id] = stale
					fromCache = true
				}
			}
			if fromCache {
				return mapped, ErrFromCache
			}
			return mapped, err
		}
		for _, m := range resp.Data.Page.Media {
			if m.IDMal != nil {
				malMangaIDMapCache.set(strconv.Itoa(*m.IDMal), m.ID, malIDMapTTL)
				mapped[*m.IDMal] = m.ID
			}
		}
		for _, id := range chunk {
			if _, ok := mapped[id]; !ok {
				malMangaIDMapCache.set(strconv.Itoa(id), 0, malIDMapTTL)
				mapped[id] = 0
			}
		}
	}
	return mapped, nil
}

// GetMALReadingList is a MAL account's manga list in statuses, mapped to AniList MANGA media and
// read through GetBooksByIDs. An entry AniList has no counterpart for is left out. A list that maps
// to nothing is ErrMALEmpty: a failed read, never "reads nothing" (as for anime, decisions/095).
func GetMALReadingList(user string, statuses []string) ([]ReadingEntry, error) {
	if len(statuses) == 0 {
		return nil, nil
	}
	key := readingListKey("mal", user, statuses)
	if cached, ok := readingListCache.get(key); ok {
		return slices.Clone(cached), nil
	}
	stale := func(err error) ([]ReadingEntry, error) {
		if s, ok := readingListCache.getStale(key); ok {
			return slices.Clone(s), ErrFromCache
		}
		return nil, err
	}
	raw, ok := malMangaListCache.get(user)
	if !ok {
		var err error
		raw, err = fetchMALMangaList(user)
		switch {
		case errors.Is(err, ErrMALEmpty):
			// Kept like a list read: an account used for anime only has no manga, and would otherwise
			// be fetched on every check instead of every bookListTTL (decisions/230).
			raw = []malMangaEntry{}
		case err != nil:
			return stale(err)
		}
		malMangaListCache.set(user, raw, bookListTTL)
	}
	if len(raw) == 0 {
		return stale(ErrMALEmpty)
	}
	var wanted []malMangaEntry
	for _, e := range raw {
		if slices.Contains(statuses, string(e.Status)) {
			wanted = append(wanted, e)
		}
	}
	malIDs := make([]int, len(wanted))
	for i, e := range wanted {
		malIDs[i] = e.MalID
	}
	mapped, err := mapMALMangaIDs(malIDs, PriorityCritical)
	if err != nil && !errors.Is(err, ErrFromCache) {
		return stale(err)
	}
	var ids []int
	for _, e := range wanted {
		if id := mapped[e.MalID]; id != 0 {
			ids = append(ids, id)
		}
	}
	media, err := GetBooksByIDs(ids, PriorityCritical)
	if err != nil && !errors.Is(err, ErrFromCache) {
		return stale(err)
	}
	var out []ReadingEntry
	for _, e := range wanted {
		if m := media[mapped[e.MalID]]; m != nil {
			out = append(out, ReadingEntry{Media: *m, Status: e.Status, ProgressVolumes: e.Volumes, Progress: e.Chapters})
		}
	}
	if len(out) == 0 && len(wanted) > 0 {
		return stale(ErrMALEmpty)
	}
	readingListCache.set(key, out, bookListTTL)
	return slices.Clone(out), nil
}
