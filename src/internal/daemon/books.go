package daemon

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// The books side (the books spec, build step 3): titles and their records, kept apart from the
// anime tables. An anime cleanup deletes what the anime check didn't see; a book title in those
// tables would go with it (decisions/229).

// bookStore is the book_titles table, set once at start (SetBookStore). Unset (tests, debug): the
// books side answers ErrNoBookStore.
var bookStore atomic.Pointer[files.BookStore]

// SetBookStore is called once by the daemon's main.
func SetBookStore(s *files.BookStore) { bookStore.Store(s) }

var (
	ErrNoBookStore     = errors.New("book titles are not available in this run")
	ErrBookNotFound    = errors.New("no manga or light novel has this id")
	ErrBookFollowed    = errors.New("this title is already followed")
	ErrBookNotFollowed = errors.New("this title is not followed")
	ErrBookOnList      = errors.New("this title is on a reading list: take it off the list on AniList or MyAnimeList")
	ErrNotABooksFolder = errors.New("no books download folder has this name")
	ErrBookSetting     = errors.New("auto_download must be on, off or default")
)

// The values of a title's auto-download setting in the API and the CLI.
const (
	BookSettingOn      = "on"
	BookSettingOff     = "off"
	BookSettingDefault = "default"
)

// ReadingSource is one reading list a title is on.
type ReadingSource struct {
	// Account is "anilist:<user>" or "mal:<user>".
	Account string `json:"account"`
	Status  string `json:"status"`
	// ProgressVolumes is the volumes read on that list, Progress the chapters.
	ProgressVolumes int `json:"progress_volumes"`
	Progress        int `json:"progress"`
}

// BookView is a followed title as the API shows it: its record, the reading lists it is on, and
// what AniList says of it now.
type BookView struct {
	files.BookTitle
	// Media is the title on AniList; nil when AniList couldn't be read (the record's name stands).
	Media *anilist.BookMedia `json:"media,omitempty"`
	// Lists are the reading lists the title is on, as the last book check read them.
	Lists []ReadingSource `json:"lists,omitempty"`
	// AutoDownloads is the setting the title follows, its own or the default.
	AutoDownloads bool `json:"auto_downloads"`
	// Downloads are the title's book torrents and OwnedVolumes the volumes they hold, on one title's
	// view only (GET /books/{id}).
	Downloads    []BookDownloadView `json:"downloads,omitempty"`
	OwnedVolumes []nyaa.NumberRange `json:"owned_volumes,omitempty"`
	// Missing are the volumes the last search left missing, and LastSearchAt when it ran; nil before
	// the title's first search in this run (decisions/232).
	Missing      []int      `json:"missing,omitempty"`
	LastSearchAt *time.Time `json:"last_search_at,omitempty"`
	SearchError  string     `json:"search_error,omitempty"`
	// Queued says the title has a search-queue entry, and NextSearchAt when it is due.
	Queued       bool       `json:"queued"`
	NextSearchAt *time.Time `json:"next_search_at,omitempty"`
}

// withSearches adds each title's last search and its search-queue entry.
func withSearches(views []BookView) {
	entries := map[int]files.SearchQueueEntry{}
	if s := searchQueueStore.Load(); s != nil {
		if st, err := s.Load(); err == nil {
			for _, e := range st.Entries {
				if e.Reason == files.SearchReasonBook {
					entries[e.MediaID] = e
				}
			}
		}
	}
	for i := range views {
		if r, ok := lastBookSearches.Load(views[i].MediaID); ok {
			res := r.(bookSearchResult)
			at := res.At
			views[i].Missing, views[i].LastSearchAt, views[i].SearchError = res.Missing, &at, res.Err
		}
		if e, ok := entries[views[i].MediaID]; ok {
			next := e.JoinedAt
			if e.RetryAt.After(next) {
				next = e.RetryAt
			}
			views[i].Queued, views[i].NextSearchAt = true, &next
		}
	}
}

// BooksStatus is GET /books: whether books are on, the followed titles, and the last book check.
type BooksStatus struct {
	Enabled bool       `json:"enabled"`
	Titles  []BookView `json:"titles"`
	// MediaError says AniList couldn't be read for some titles: they show their saved name.
	MediaError string `json:"media_error,omitempty"`
	// ListsReadAt is when the last book check read the reading lists; nil before the first one (or
	// with books off).
	ListsReadAt *time.Time `json:"lists_read_at,omitempty"`
	// CheckError is the last book check's error: its own, never the anime check's.
	CheckError string `json:"check_error,omitempty"`
}

// listedBook is one title of the reading lists as the last book check merged them.
type listedBook struct {
	Media anilist.BookMedia
	Lists []ReadingSource
}

// bookCheckResult is the last book check: in memory only, read again every check (decisions/225).
type bookCheckResult struct {
	At     time.Time
	Titles map[int]listedBook
	Err    string
}

var lastBookCheck atomic.Pointer[bookCheckResult]

// listsReadInFull says the last book check read every reading list, so a title on none of them is
// surely on none: false before the first book check, and after one where a list failed to read
// (decisions/239). An empty MAL manga list counts as read (decisions/230).
func listsReadInFull() bool {
	r := lastBookCheck.Load()
	return r != nil && r.Err == ""
}

// listedBooks is the last book check's titles; none before the first one or with books off.
func listedBooks() map[int]listedBook {
	if r := lastBookCheck.Load(); r != nil {
		return r.Titles
	}
	return nil
}

// BookVerification is the book check (the books spec, section 11): run right after every anime
// check, under the same lock, with its own error. It reads the reading lists of every AniList and
// MAL account in book_statuses, each at most every 30 minutes, and keeps the merged titles in
// memory. A book problem never fails the anime check. Off with books_enabled false.
func BookVerification(ctx context.Context, fileManager FileManagerInterface, backend torrents.TorrentBackend) {
	if ctx.Err() != nil {
		return
	}
	configs, err := fileManager.LoadConfigs()
	if err != nil {
		return // the anime check reports a config it can't read
	}
	if !configs.BooksEnabled {
		lastBookCheck.Store(nil)
		return
	}
	if !verificationMu.TryLock() {
		// A check or a queued search holds it: the next check reads the lists. Skipped, not waited
		// for: a queued search can hold it for minutes (decisions/230).
		logger.Logger.Debug().Msg("Book check skipped: another check or a queued search is running")
		return
	}
	defer releaseVerification()

	titles := map[int]listedBook{}
	var errs []string
	// failed are the accounts whose list wasn't read this time: their entries from the last check
	// are kept, so a failed read never reads as "this title left the list" (decisions/230).
	failed := map[string]bool{}
	add := func(account string, list []anilist.ReadingEntry) {
		for _, e := range list {
			lb := titles[e.Media.Id]
			lb.Media = e.Media
			lb.Lists = append(lb.Lists, ReadingSource{Account: account, Status: string(e.Status), ProgressVolumes: e.ProgressVolumes, Progress: e.Progress})
			titles[e.Media.Id] = lb
		}
	}
	for _, user := range configs.AnilistUsernames {
		list, err := anilist.GetReadingList(user, configs.BookStatuses)
		if err != nil && !errors.Is(err, anilist.ErrFromCache) {
			errs = append(errs, fmt.Sprintf("AniList %s: %v", user, err))
			failed["anilist:"+user] = true
			continue
		}
		add("anilist:"+user, list)
	}
	for _, user := range configs.MALUsernames {
		list, err := anilist.GetMALReadingList(user, configs.BookStatuses)
		switch {
		case errors.Is(err, anilist.ErrMALEmpty):
			// No manga on that MAL account, which many use for anime only: no titles and no error.
			// A list that went private reads the same, so its last titles are kept.
			failed["mal:"+user] = true
			continue
		case err != nil && !errors.Is(err, anilist.ErrFromCache):
			errs = append(errs, fmt.Sprintf("MyAnimeList %s: %v", user, err))
			failed["mal:"+user] = true
			continue
		}
		add("mal:"+user, list)
	}
	if prev := lastBookCheck.Load(); prev != nil && len(failed) > 0 {
		for id, lb := range prev.Titles {
			for _, src := range lb.Lists {
				if !failed[src.Account] {
					continue
				}
				cur := titles[id]
				if cur.Media.Id == 0 {
					cur.Media = lb.Media
				}
				cur.Lists = append(cur.Lists, src)
				titles[id] = cur
			}
		}
	}
	result := &bookCheckResult{At: time.Now(), Titles: titles, Err: strings.Join(errs, "; ")}
	prev := lastBookCheck.Load()
	lastBookCheck.Store(result)
	if prev != nil {
		leftBookTitles(configs, backend, prev.Titles, titles)
	}
	// The automatic volumes (decisions/232): the followed titles' search-queue entries, the daily
	// scan of a new sweep (decisions/291), which leaves the followed titles' releases alone, and
	// those matched offline in the daily sweep's Literature uploads (decisions/296).
	states := followedBookStates()
	observeBooks(configs, backend, states, result.At)
	scanDailyBooks(configs, backend, states, result.At)
	matchSweptBooks(configs, backend, states, result.At)
	logger.Logger.Info().Int("count", len(titles)).Int("failed_lists", len(errs)).Msg("Book check read the reading lists")
	if len(errs) > 0 {
		logger.Logger.Warn().Str("error", result.Err).Msg("Book check: a reading list couldn't be read")
	}
}

// followedBooks is every title the app follows: those added by hand and those on the reading lists,
// each with its record when it has one. Titles by hand first, as added; then the lists' by name.
func followedBooks(all map[int]files.BookTitle) ([]files.BookTitle, map[int]listedBook) {
	listed := listedBooks()
	var out []files.BookTitle
	for _, t := range all {
		if t.ByHand {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AddedAt.Before(out[j].AddedAt) })
	var fromLists []files.BookTitle
	for id, lb := range listed {
		if t, ok := all[id]; ok && t.ByHand {
			continue
		}
		t, ok := all[id]
		if !ok {
			t = files.BookTitle{MediaID: id}
		}
		t.Name, t.Kind = lb.Media.Name(), lb.Media.Kind()
		fromLists = append(fromLists, t)
	}
	sort.Slice(fromLists, func(i, j int) bool { return strings.ToLower(fromLists[i].Name) < strings.ToLower(fromLists[j].Name) })
	return append(out, fromLists...), listed
}

// bookViews joins each title with its lists and with what AniList says of it now; an AniList error
// leaves Media nil and is returned as text. A title on a list takes its media from the list: no
// request. priority is Disposable for the list, which repeats on its own, and Critical for one title
// someone is waiting on (decisions/072).
func bookViews(titles []files.BookTitle, listed map[int]listedBook, priority anilist.Priority) ([]BookView, string) {
	var ids []int
	for _, t := range titles {
		if _, ok := listed[t.MediaID]; !ok && !files.IsOwnBookID(t.MediaID) {
			ids = append(ids, t.MediaID)
		}
	}
	media, err := anilist.GetBooksByIDs(ids, priority)
	mediaErr := ""
	if err != nil && !errors.Is(err, anilist.ErrFromCache) {
		mediaErr = err.Error()
	}
	out := make([]BookView, len(titles))
	for i, t := range titles {
		v := BookView{BookTitle: t, Media: media[t.MediaID], AutoDownloads: t.AutoDownloads()}
		if lb, ok := listed[t.MediaID]; ok {
			m := lb.Media
			v.Media, v.Lists = &m, lb.Lists
		} else if files.IsOwnBookID(t.MediaID) {
			m := ownBookMedia(t)
			v.Media = &m
		}
		out[i] = v
	}
	return out, mediaErr
}

// ListBooks is GET /books.
func ListBooks(configs *files.Config) (BooksStatus, error) {
	store := bookStore.Load()
	if store == nil {
		return BooksStatus{}, ErrNoBookStore
	}
	all, err := store.All()
	if err != nil {
		return BooksStatus{}, err
	}
	titles, listed := followedBooks(all)
	views, mediaErr := bookViews(titles, listed, anilist.PriorityDisposable)
	if views == nil {
		views = []BookView{}
	}
	withSearches(views)
	st := BooksStatus{Enabled: configs != nil && configs.BooksEnabled, Titles: views, MediaError: mediaErr}
	if r := lastBookCheck.Load(); r != nil {
		at := r.At
		st.ListsReadAt, st.CheckError = &at, r.Err
	}
	return st, nil
}

// followedBook is one followed title, with its lists: by hand, or on a reading list.
func followedBook(all map[int]files.BookTitle, mediaID int) (files.BookTitle, map[int]listedBook, bool) {
	titles, listed := followedBooks(all)
	for _, t := range titles {
		if t.MediaID == mediaID {
			return t, listed, true
		}
	}
	return files.BookTitle{}, listed, false
}

// GetBook is one followed title, with its book torrents.
func GetBook(backend torrents.TorrentBackend, mediaID int) (BookView, error) {
	store := bookStore.Load()
	if store == nil {
		return BookView{}, ErrNoBookStore
	}
	all, err := store.All()
	if err != nil {
		return BookView{}, err
	}
	t, listed, ok := followedBook(all, mediaID)
	if !ok {
		return BookView{}, ErrBookNotFollowed
	}
	views, _ := bookViews([]files.BookTitle{t}, listed, anilist.PriorityCritical)
	views[0].Downloads, views[0].OwnedVolumes = bookDownloadsOf(backend, mediaID, t.Name, t.Kind)
	withSearches(views)
	return views[0], nil
}

// FollowedBookIDs is the set of followed titles, read from the records only: no AniList request.
func FollowedBookIDs() (map[int]bool, error) {
	store := bookStore.Load()
	if store == nil {
		return nil, ErrNoBookStore
	}
	all, err := store.All()
	if err != nil {
		return nil, err
	}
	out := map[int]bool{}
	titles, _ := followedBooks(all)
	for _, t := range titles {
		out[t.MediaID] = true
	}
	return out, nil
}

// FollowBook adds a title by hand: followed whatever the reading lists say, until removed by hand.
// The id is an AniList MANGA media (manga, one-shot or light novel) or a Kitsu title's, as the search
// shows it (decisions/296).
func FollowBook(mediaID int) (BookView, error) {
	store := bookStore.Load()
	if store == nil {
		return BookView{}, ErrNoBookStore
	}
	if files.IsOwnBookID(mediaID) {
		if mediaID >= files.NamedBookIDBase {
			return BookView{}, ErrBookNotFound
		}
		return followKitsuBook(mediaID - files.KitsuBookIDBase)
	}
	media, err := anilist.GetBooksByIDs([]int{mediaID}, anilist.PriorityCritical)
	m, read := media[mediaID]
	switch {
	case !read && err != nil:
		return BookView{}, fmt.Errorf("read the title from AniList: %w", err)
	case m == nil:
		return BookView{}, ErrBookNotFound
	}
	// Followed from Kitsu or by name already: twice, it would download its volumes twice.
	_, names := bookTitles(*m)
	if files.IsOwnBookID(followedByName(followedTitles(anilist.PriorityCritical), names, m.Kind())) {
		return BookView{}, ErrBookFollowed
	}
	all, err := store.Update(func(all map[int]files.BookTitle) error {
		t, ok := all[mediaID]
		if ok && t.ByHand {
			return ErrBookFollowed
		}
		t.MediaID, t.Name, t.Names, t.Kind, t.ByHand = mediaID, m.Name(), names, m.Kind(), true
		if !ok {
			t.AddedAt = time.Now().UTC()
		}
		all[mediaID] = t
		return nil
	})
	if err != nil {
		return BookView{}, err
	}
	adoptBookDownloads(mediaID, names, m.Kind())
	t := all[mediaID]
	v := BookView{BookTitle: t, Media: m, AutoDownloads: t.AutoDownloads()}
	if lb, ok := listedBooks()[mediaID]; ok {
		v.Lists = lb.Lists
	}
	return v, nil
}

// UnfollowBook takes away a title added by hand: its record goes, its own settings with it, unless
// the title is on a reading list too, which keeps following it (and its settings). A title only on a
// list is ErrBookOnList: the list decides. Its downloaded volumes stay.
func UnfollowBook(mediaID int) error {
	store := bookStore.Load()
	if store == nil {
		return ErrNoBookStore
	}
	_, onList := listedBooks()[mediaID]
	var removed files.BookTitle
	_, err := store.Update(func(all map[int]files.BookTitle) error {
		t, ok := all[mediaID]
		removed = t
		if !ok || !t.ByHand {
			if onList {
				return ErrBookOnList
			}
			return ErrBookNotFollowed
		}
		if !onList {
			delete(all, mediaID)
			return nil
		}
		// Still on a list: it keeps its settings, and loses the row only with none (decisions/230).
		t.ByHand = false
		if t.HasSettings() {
			all[mediaID] = t
		} else {
			delete(all, mediaID)
		}
		return nil
	})
	if err != nil || !files.IsOwnBookID(mediaID) {
		return err
	}
	// A reading list that has it too goes on following it, under AniList's id: with its volumes, or they
	// would download again (decisions/296).
	for id, lb := range listedBooks() {
		if _, ok := ownFollowOf(map[int]files.BookTitle{mediaID: removed}, lb.Media); ok {
			_, names := bookTitles(lb.Media)
			adoptBookDownloads(id, append(append([]string{removed.Name}, removed.Names...), names...), removed.Kind)
			break
		}
	}
	return nil
}

// BookSettings is the PUT body of /books/{id}/settings: nil leaves a setting as it is.
type BookSettings struct {
	// AutoDownload is BookSettingOn, BookSettingOff or BookSettingDefault.
	AutoDownload *string `json:"auto_download,omitempty"`
	// Root is a books download folder's name; "" goes back to the fill order.
	Root *string `json:"root,omitempty"`
}

// SetBookSettings changes a followed title's own settings.
func SetBookSettings(configs *files.Config, mediaID int, s BookSettings) (BookView, error) {
	store := bookStore.Load()
	if store == nil {
		return BookView{}, ErrNoBookStore
	}
	if s.AutoDownload != nil {
		switch *s.AutoDownload {
		case BookSettingOn, BookSettingOff, BookSettingDefault:
		default:
			return BookView{}, ErrBookSetting
		}
	}
	if s.Root != nil && *s.Root != "" {
		if r, ok := configs.RootNamed(*s.Root); !ok || !r.IsBooks() {
			return BookView{}, ErrNotABooksFolder
		}
	}
	lb, onList := listedBooks()[mediaID]
	all, err := store.Update(func(all map[int]files.BookTitle) error {
		t, ok := all[mediaID]
		switch {
		case ok && t.ByHand:
		case onList:
			// A title only on a list gets a record to hold its own settings.
			if !ok {
				t = files.BookTitle{MediaID: mediaID, AddedAt: time.Now().UTC()}
			}
			t.Name, t.Kind = lb.Media.Name(), lb.Media.Kind()
		default:
			return ErrBookNotFollowed
		}
		if s.AutoDownload != nil {
			switch *s.AutoDownload {
			case BookSettingDefault:
				t.AutoDownload = nil
			default:
				on := *s.AutoDownload == BookSettingOn
				t.AutoDownload = &on
			}
		}
		if s.Root != nil {
			if *s.Root == "" {
				t.Root = nil
			} else {
				// A folder that doesn't take this title's kind would never be used (decisions/295).
				if r, _ := configs.RootNamed(*s.Root); !r.TakesBook(t.Kind) {
					return fmt.Errorf("%w: %s doesn't take %s", ErrNotABooksFolder, *s.Root, bookKindWords(t.Kind))
				}
				root := *s.Root
				t.Root = &root
			}
		}
		// Back to the defaults on a list title: nothing left to keep a row for (decisions/230).
		if !t.HasSettings() {
			delete(all, mediaID)
			return nil
		}
		all[mediaID] = t
		return nil
	})
	if err != nil {
		return BookView{}, err
	}
	t, listed, _ := followedBook(all, mediaID)
	views, _ := bookViews([]files.BookTitle{t}, listed, anilist.PriorityCritical)
	return views[0], nil
}
