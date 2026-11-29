package files

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
)

// ListsFileName is the lists' store in the data folder. Not in config.json, for the queues' reason:
// PUT /config writes the whole config the Settings page loaded, so a list made in another tab would
// be lost (decisions/164, decisions/199).
const ListsFileName = "lists.json"

// The AniList list statuses a list source can name. MyAnimeList's statuses arrive mapped onto
// these (anilist.FilterMALEntries).
var ListStatuses = []string{"CURRENT", "PLANNING", "COMPLETED", "DROPPED", "PAUSED", "REPEATING"}

// AnimeList is a list made in the app (decisions/199): the anime a filter applies to. Not an
// AniList or MyAnimeList list, though it is built from them: its anime are those of its sources,
// plus the ones picked one by one, minus the exceptions.
type AnimeList struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Sources bring every anime of an account's status list, an AniList custom list, or the anime
	// added by hand. A source only brings anime the app fetches at all: a status list counts only
	// when that status is in download_statuses, a custom list for its entries in those statuses or
	// when it is a download custom list.
	Sources []ListSource `json:"sources,omitempty"`
	// Anime are AniList media ids picked one by one.
	Anime []int `json:"anime,omitempty"`
	// Except are media ids the list leaves out even when a source brings them.
	Except []int `json:"except,omitempty"`
}

// ListSource is one source of a list: exactly one of an account's status list (Account + Status),
// an AniList account's custom list (Account + CustomList) or the anime added by hand (AddedByHand).
// Account is the notifications.AccountSource key: "anilist:<user>" or "mal:<user>".
type ListSource struct {
	Account     string `json:"account,omitempty"`
	Status      string `json:"status,omitempty"`
	CustomList  string `json:"custom_list,omitempty"`
	AddedByHand bool   `json:"added_by_hand,omitempty"`
}

// Validate refuses a source that names none or several kinds, an unknown status, a custom list on a
// MyAnimeList account (MAL has none) or an account that isn't anilist:/mal:.
func (s ListSource) Validate() error {
	kinds := 0
	if s.Status != "" {
		kinds++
	}
	if strings.TrimSpace(s.CustomList) != "" {
		kinds++
	}
	if s.AddedByHand {
		kinds++
	}
	if kinds != 1 {
		return fmt.Errorf("a list source is exactly one of an account's status, an AniList custom list or added_by_hand")
	}
	if s.AddedByHand {
		if s.Account != "" {
			return fmt.Errorf("added_by_hand takes no account")
		}
		return nil
	}
	kind, user, ok := strings.Cut(s.Account, ":")
	if !ok || strings.TrimSpace(user) == "" || (kind != "anilist" && kind != "mal") {
		return fmt.Errorf(`account must be "anilist:<user>" or "mal:<user>", got %q`, s.Account)
	}
	if s.Status != "" && !slices.Contains(ListStatuses, s.Status) {
		return fmt.Errorf("unknown list status %q (one of %s)", s.Status, strings.Join(ListStatuses, ", "))
	}
	if s.CustomList != "" && kind != "anilist" {
		return fmt.Errorf("custom lists are AniList's: MyAnimeList has none")
	}
	return nil
}

// Validate refuses a list with no name or a bad source.
func (l AnimeList) Validate() error {
	if strings.TrimSpace(l.Name) == "" {
		return fmt.Errorf("a list needs a name")
	}
	for i, s := range l.Sources {
		if err := s.Validate(); err != nil {
			return fmt.Errorf("source %d: %w", i+1, err)
		}
	}
	return nil
}

// ListStore is lists.json. Every change goes through it under one lock.
type ListStore struct {
	path string
	mu   sync.Mutex
}

// NewListStore opens the store at path (created on the first save).
func NewListStore(path string) *ListStore { return &ListStore{path: path} }

// All is the lists, in the order they were made.
func (s *ListStore) All() ([]AnimeList, error) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *ListStore) loadLocked() ([]AnimeList, error) {
	var list []AnimeList
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("read lists: %w", err)
	case len(data) > 0:
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, fmt.Errorf("parse lists: %w", err)
		}
	}
	return list, nil
}

// Update runs change over the saved lists and saves what it returns, unless it returns an error.
func (s *ListStore) Update(change func([]AnimeList) ([]AnimeList, error)) ([]AnimeList, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	next, err := change(list)
	if err != nil {
		return nil, err
	}
	if next == nil {
		next = []AnimeList{}
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return nil, err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return nil, fmt.Errorf("write lists: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return nil, fmt.Errorf("write lists: %w", err)
	}
	return next, nil
}

// ListID makes a stable id from a list's name, unique against taken. Renaming keeps it, so the
// filters that name the list keep pointing at it.
func ListID(name string, taken func(string) bool) string {
	return slugID(name, "list", "", taken)
}

// FindList is the list with that id.
func FindList(list []AnimeList, id string) (AnimeList, bool) {
	i := slices.IndexFunc(list, func(l AnimeList) bool { return l.ID == id })
	if i < 0 {
		return AnimeList{}, false
	}
	return list[i], true
}
