package files

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// The ways a torrent reaches the client, as a release record says it (ReleaseRecord.Origin).
const (
	// ReleaseOriginSearch: the check pass, or a standalone anime's first download, picked it from a
	// search.
	ReleaseOriginSearch = "search"
	// ReleaseOriginManual: a manual episode download picked it from a search.
	ReleaseOriginManual = "manual"
	// ReleaseOriginPicker: the user picked it in the torrent picker.
	ReleaseOriginPicker = "picker"
	// ReleaseOriginMagnet: the user pasted its magnet.
	ReleaseOriginMagnet = "magnet"
	// ReleaseOriginReview: the user accepted it on the To review page (decisions/172).
	ReleaseOriginReview = "review"
	// ReleaseOriginApproved: the user OK'd a large download the pass held (decisions/196).
	ReleaseOriginApproved = "approved"
	// ReleaseOriginFindAgain: the user's "Find again" picked it from a search (decisions/208).
	ReleaseOriginFindAgain = "find_again"
	// ReleaseOriginGetNow: the user's "Get now" on an episode waiting for the sweep or the search
	// queue picked it from a search (decisions/209).
	ReleaseOriginGetNow = "get_now"
	// ReleaseOriginFound: adopted from files already on disk by Found files (decisions/215).
	ReleaseOriginFound = "found"
)

// ReleaseRecord is what the app knew about a torrent when it added it: the release, how it came,
// and the tags its name gives (the release-filters spec §9). Keyed by info hash in the releases table:
// a pack is one torrent behind many episode records, so episodes.json is the wrong place
// (decisions/150).
type ReleaseRecord struct {
	Name      string `json:"name"`
	DetailURL string `json:"detail_url,omitempty"`
	// Size, Seeders and Leechers are the Nyaa row's when the release was chosen.
	Size       int64     `json:"size,omitempty"`
	Seeders    int       `json:"seeders,omitempty"`
	Leechers   int       `json:"leechers,omitempty"`
	UploadedAt time.Time `json:"uploaded_at,omitzero"`
	Trusted    bool      `json:"trusted,omitempty"`
	Remake     bool      `json:"remake,omitempty"`
	// Category is the Nyaa category the release came from (nyaa.CategoryEnglish…); empty for a
	// pasted magnet and for a record from before the categories, all English-translated then.
	Category string    `json:"category,omitempty"`
	AddedAt  time.Time `json:"added_at"`
	Origin   string    `json:"origin"`
	// Release is the name parsed once, at add time (nyaa.ParseRelease).
	Release nyaa.Release `json:"release"`
	// Episodes are the episodes the torrent was added for, by anime id. episodes.json says the same
	// while the torrent lives; this copy is what a removed torrent's card still shows.
	Episodes map[int][]int `json:"episodes,omitempty"`
}

// ReleaseStore is the releases table (releases.json until decisions/218): one ReleaseRecord per info
// hash, written at every add.
type ReleaseStore struct {
	table *state.Table
	mu    sync.Mutex
}

// NewReleaseStore opens the store in the database of path's folder; path is the releases.json it
// imports once.
func NewReleaseStore(path string) *ReleaseStore {
	return &ReleaseStore{table: state.ForFile(path, state.Map, state.ParseMap[string, ReleaseRecord](state.StringKey))}
}

// Record saves what the app knows about a torrent it just added. A hash already recorded keeps
// its record: a redownload re-adds the same torrent (decisions/140), and a pack is added once per
// episode it covers. Only the episodes join, so the record lists every episode added from it.
func (s *ReleaseStore) Record(hash string, rec ReleaseRecord, animeID int, episodes ...int) error {
	if s == nil || hash == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return err
	}
	if existing, ok := all[hash]; ok {
		rec = existing
	}
	if animeID != 0 && len(episodes) > 0 {
		if rec.Episodes == nil {
			rec.Episodes = map[int][]int{}
		}
		for _, ep := range episodes {
			if !slices.Contains(rec.Episodes[animeID], ep) {
				rec.Episodes[animeID] = append(rec.Episodes[animeID], ep)
			}
		}
		slices.Sort(rec.Episodes[animeID])
	}
	all[hash] = rec
	return s.saveLocked(all)
}

// All returns every record, by info hash. A missing file is an empty store.
func (s *ReleaseStore) All() (map[string]ReleaseRecord, error) {
	if s == nil {
		return map[string]ReleaseRecord{}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *ReleaseStore) loadLocked() (map[string]ReleaseRecord, error) {
	rows, err := s.table.Rows()
	if err != nil {
		return nil, fmt.Errorf("read releases: %w", err)
	}
	all, err := state.DecodeMap[string, ReleaseRecord](rows, state.ParseStringKey)
	if err != nil {
		return nil, fmt.Errorf("parse releases: %w", err)
	}
	return all, nil
}

func (s *ReleaseStore) saveLocked(all map[string]ReleaseRecord) error {
	rows, err := state.EncodeMap(all, state.StringKey)
	if err != nil {
		return err
	}
	if err := s.table.Save(rows); err != nil {
		return fmt.Errorf("write releases: %w", err)
	}
	return nil
}
