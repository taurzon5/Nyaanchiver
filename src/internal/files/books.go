package files

import (
	"fmt"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// BookTitlesFileName names the book_titles table (a table of state.db; no JSON file ever held it):
// the book titles the app follows that need a record of their own (decisions/229). A title on a
// reading list has one only when it was added by hand too or has its own settings; the lists say
// the rest each check.
const BookTitlesFileName = "book_titles.json"

// BookTitle is one book title's record: an AniList MANGA media id, kept apart from the anime tables
// (decisions/229).
type BookTitle struct {
	MediaID int `json:"media_id"`
	// Name is the title's name when it was added, for when AniList can't be read.
	Name string `json:"name"`
	// Kind is anilist.BookKindManga or anilist.BookKindLightNovel, from its AniList format.
	Kind string `json:"kind"`
	// ByHand is set for a title added from the books search: followed whatever the lists say,
	// until removed by hand.
	ByHand  bool      `json:"by_hand,omitempty"`
	AddedAt time.Time `json:"added_at"`
	// AutoDownload is the title's own switch; nil follows the default (on: the spec, section 3).
	AutoDownload *bool `json:"auto_download,omitempty"`
	// Root is the books download folder the title goes to, by name; nil takes the fill order.
	Root *string `json:"root,omitempty"`
}

// AutoDownloads says whether the title's volumes are downloaded on their own.
func (t BookTitle) AutoDownloads() bool { return t.AutoDownload == nil || *t.AutoDownload }

// HasSettings says whether the record holds anything but the title: a title only on a list keeps
// its record while it does.
func (t BookTitle) HasSettings() bool { return t.ByHand || t.AutoDownload != nil || t.Root != nil }

// BookStore is the book_titles table: one BookTitle per media id. A change writes that row only.
type BookStore struct {
	table *state.Table
	mu    sync.Mutex
}

// NewBookStore opens the store in the database of path's folder.
func NewBookStore(path string) *BookStore {
	return &BookStore{table: state.ForFile(path, state.Map, state.ParseMap[int, BookTitle](state.IntKey))}
}

// All returns every title, by media id.
func (s *BookStore) All() (map[int]BookTitle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

// Update runs change over the saved titles and saves the rows it changed. change returning an error
// saves nothing.
func (s *BookStore) Update(change func(map[int]BookTitle) error) (map[int]BookTitle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	if err := change(all); err != nil {
		return all, err
	}
	rows, err := state.EncodeMap(all, state.IntKey)
	if err != nil {
		return all, err
	}
	if err := s.table.Save(rows); err != nil {
		return all, fmt.Errorf("write book titles: %w", err)
	}
	return all, nil
}

func (s *BookStore) loadLocked() (map[int]BookTitle, error) {
	rows, err := s.table.Rows()
	if err != nil {
		return nil, fmt.Errorf("read book titles: %w", err)
	}
	all, err := state.DecodeMap[int, BookTitle](rows, state.ParseIntKey)
	if err != nil {
		return nil, fmt.Errorf("parse book titles: %w", err)
	}
	return all, nil
}
