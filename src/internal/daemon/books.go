package daemon

import (
	"errors"
	"fmt"
	"sort"
	"sync/atomic"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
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
	ErrBookNotFound    = errors.New("AniList knows no manga or light novel with this id")
	ErrBookFollowed    = errors.New("this title was already added by hand")
	ErrBookNotFollowed = errors.New("this title is not followed")
	ErrNotABooksFolder = errors.New("no books download folder has this name")
	ErrBookSetting     = errors.New("auto_download must be on, off or default")
)

// The values of a title's auto-download setting in the API and the CLI.
const (
	BookSettingOn      = "on"
	BookSettingOff     = "off"
	BookSettingDefault = "default"
)

// BookView is a followed title as the API shows it: its record and what AniList says of it now.
type BookView struct {
	files.BookTitle
	// Media is the title on AniList; nil when AniList couldn't be read (the record's name stands).
	Media *anilist.BookMedia `json:"media,omitempty"`
	// AutoDownloads is the setting the title follows, its own or the default.
	AutoDownloads bool `json:"auto_downloads"`
}

// BooksStatus is GET /books: whether books are on, and the followed titles.
type BooksStatus struct {
	Enabled bool       `json:"enabled"`
	Titles  []BookView `json:"titles"`
	// MediaError says AniList couldn't be read for some titles: they show their saved name.
	MediaError string `json:"media_error,omitempty"`
}

// followedBooks is every title the app follows: those added by hand. The reading lists join in the
// book check (build step 3, slice 3).
func followedBooks(all map[int]files.BookTitle) []files.BookTitle {
	var out []files.BookTitle
	for _, t := range all {
		if t.ByHand {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AddedAt.Before(out[j].AddedAt) })
	return out
}

// bookViews joins each title with what AniList says of it now; an AniList error leaves Media nil
// and is returned as text. priority is Disposable for the list, which repeats on its own, and
// Critical for one title someone is waiting on (decisions/072).
func bookViews(titles []files.BookTitle, priority anilist.Priority) ([]BookView, string) {
	ids := make([]int, len(titles))
	for i, t := range titles {
		ids[i] = t.MediaID
	}
	media, err := anilist.GetBooksByIDs(ids, priority)
	mediaErr := ""
	if err != nil && !errors.Is(err, anilist.ErrFromCache) {
		mediaErr = err.Error()
	}
	out := make([]BookView, len(titles))
	for i, t := range titles {
		out[i] = BookView{BookTitle: t, Media: media[t.MediaID], AutoDownloads: t.AutoDownloads()}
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
	views, mediaErr := bookViews(followedBooks(all), anilist.PriorityDisposable)
	if views == nil {
		views = []BookView{}
	}
	return BooksStatus{Enabled: configs != nil && configs.BooksEnabled, Titles: views, MediaError: mediaErr}, nil
}

// GetBook is one followed title.
func GetBook(mediaID int) (BookView, error) {
	store := bookStore.Load()
	if store == nil {
		return BookView{}, ErrNoBookStore
	}
	all, err := store.All()
	if err != nil {
		return BookView{}, err
	}
	t, ok := all[mediaID]
	if !ok || !t.ByHand {
		return BookView{}, ErrBookNotFollowed
	}
	views, _ := bookViews([]files.BookTitle{t}, anilist.PriorityCritical)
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
	for _, t := range followedBooks(all) {
		out[t.MediaID] = true
	}
	return out, nil
}

// FollowBook adds a title by hand: followed whatever the reading lists say, until removed by hand.
// The id must be an AniList MANGA media (manga, one-shot or light novel).
func FollowBook(mediaID int) (BookView, error) {
	store := bookStore.Load()
	if store == nil {
		return BookView{}, ErrNoBookStore
	}
	media, err := anilist.GetBooksByIDs([]int{mediaID}, anilist.PriorityCritical)
	m, read := media[mediaID]
	switch {
	case !read && err != nil:
		return BookView{}, fmt.Errorf("read the title from AniList: %w", err)
	case m == nil:
		return BookView{}, ErrBookNotFound
	}
	all, err := store.Update(func(all map[int]files.BookTitle) error {
		t, ok := all[mediaID]
		if ok && t.ByHand {
			return ErrBookFollowed
		}
		t.MediaID, t.Name, t.Kind, t.ByHand = mediaID, m.Name(), m.Kind(), true
		if !ok {
			t.AddedAt = time.Now().UTC()
		}
		all[mediaID] = t
		return nil
	})
	if err != nil {
		return BookView{}, err
	}
	t := all[mediaID]
	return BookView{BookTitle: t, Media: m, AutoDownloads: t.AutoDownloads()}, nil
}

// UnfollowBook takes away a title added by hand. Its downloaded volumes stay (build step 3 keeps
// them by default; slice 5 reads book_left_list).
func UnfollowBook(mediaID int) error {
	store := bookStore.Load()
	if store == nil {
		return ErrNoBookStore
	}
	_, err := store.Update(func(all map[int]files.BookTitle) error {
		t, ok := all[mediaID]
		if !ok || !t.ByHand {
			return ErrBookNotFollowed
		}
		delete(all, mediaID)
		return nil
	})
	return err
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
	all, err := store.Update(func(all map[int]files.BookTitle) error {
		t, ok := all[mediaID]
		if !ok || !t.ByHand {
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
				root := *s.Root
				t.Root = &root
			}
		}
		all[mediaID] = t
		return nil
	})
	if err != nil {
		return BookView{}, err
	}
	views, _ := bookViews([]files.BookTitle{all[mediaID]}, anilist.PriorityCritical)
	return views[0], nil
}
