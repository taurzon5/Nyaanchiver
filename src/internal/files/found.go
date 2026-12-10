package files

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// FoundFilesFileName is the file the found_files table imports once (decisions/218): the video
// files the user asked the app to match to their Nyaa torrents
// (decisions/215): files already on disk, downloaded outside the app and maybe renamed, that the app
// adopts and seeds once it finds the torrent each came from.
const FoundFilesFileName = "found_files.json"

// A found file's state.
const (
	// FoundNoAnime: no anime's name matches the file's or its folders' names; the user picks one.
	FoundNoAnime = "no_anime"
	// FoundWaiting: the anime is known, the search for its torrent hasn't run yet.
	FoundWaiting = "waiting"
	// FoundUnmatched: searched, and no torrent holds a file of exactly this size and bytes.
	FoundUnmatched = "unmatched"
	// FoundFailed: a torrent matched but adopting it failed (Reason says why); retried by hand.
	FoundFailed = "failed"
	// FoundAdopted: matched, recorded and added to qBittorrent over the file.
	FoundAdopted = "adopted"
)

// FoundFile is one video file of a scan.
type FoundFile struct {
	// ID is derived from Path: scanning the folder again finds the same entry.
	ID   string `json:"id"`
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Folder is the folder the scan was asked for, which Path is under.
	Folder    string `json:"folder"`
	AnimeID   int    `json:"anime_id,omitempty"`
	AnimeName string `json:"anime_name,omitempty"`
	// AnimeByUser marks an anime the user picked: a scan never changes it.
	AnimeByUser bool   `json:"anime_by_user,omitempty"`
	State       string `json:"state"`
	// Reason says why a file is unmatched or failed.
	Reason string `json:"reason,omitempty"`
	// NyaaID is a torrent the user named for the file: the match tries it alone, with no search.
	NyaaID int `json:"nyaa_id,omitempty"`
	// OfflineTried marks a waiting file whose anime was looked for in the stored sweeps already:
	// what's left needs an online search (decisions/191's budget).
	OfflineTried bool `json:"offline_tried,omitempty"`
	// The torrent it was matched to, once adopted (or failed after matching).
	TorrentName string    `json:"torrent_name,omitempty"`
	InfoHash    string    `json:"info_hash,omitempty"`
	TorrentPath string    `json:"torrent_path,omitempty"`
	TorrentNyaa int       `json:"torrent_nyaa_id,omitempty"`
	Episodes    []int     `json:"episodes,omitempty"`
	FoundAt     time.Time `json:"found_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// FoundFileID is the id of the entry for path.
func FoundFileID(path string) string {
	sum := sha1.Sum([]byte(path))
	return hex.EncodeToString(sum[:6])
}

// ErrFoundFileNotFound is an id the store doesn't hold.
var ErrFoundFileNotFound = errors.New("found file not found")

// FoundCandidatesFileName names the found_candidates table (decisions/271). No such file ever
// existed: the table's one-time import finds none.
const FoundCandidatesFileName = "found_candidates.json"

// FoundCandidate is a Nyaa upload that may hold some of an anime's found files: its rounded size is
// all a listing tells.
type FoundCandidate struct {
	NyaaID int    `json:"nyaa_id"`
	Name   string `json:"name,omitempty"`
	Size   int64  `json:"size,omitempty"`
	// Online marks a candidate the online search brought, not a stored sweep's row: only a match of
	// one of those ends the category walk (decisions/279).
	Online bool `json:"online,omitempty"`
}

// FoundCandidates are an anime's candidate torrents for its found files, from the stored sweeps and
// its online search: one row per anime in the found_candidates table, so a restart doesn't search
// Nyaa again (decisions/271). Which ones were read already is not kept: their .torrent files are.
type FoundCandidates struct {
	AnimeID int              `json:"anime_id"`
	List    []FoundCandidate `json:"list,omitempty"`
	// SearchedAt is when the set was started; the set answers for 12 hours from then.
	SearchedAt time.Time `json:"searched_at"`
	// Walked is the Nyaa categories the online search has searched, in the fallback order; Matched
	// marks a file matched by a torrent it brought. Once the set is all read, what's left is
	// unmatched if a file matched or no category is left; else the next category is searched in a
	// later slot (decisions/279).
	Walked  []string `json:"walked,omitempty"`
	Matched bool     `json:"matched,omitempty"`
	// Asked is, per category walked, the episodes whose singles its searches asked for: a waiting
	// file of another episode has the category searched again for it (decisions/287). A row from
	// before has none, so its walked categories ask again once.
	Asked map[string][]int `json:"asked,omitempty"`
}

// FoundStore is the found_files table, one row per file by id (found_files.json until
// decisions/218), and the found_candidates table beside it. Every change of the files goes through
// it under one lock.
type FoundStore struct {
	table *state.Table
	cands *state.Table
	mu    sync.Mutex
}

func foundFileKey(_ int, f FoundFile) string { return f.ID }

// NewFoundStore opens the store in the database of path's folder; path is the found_files.json it
// imports once.
func NewFoundStore(path string) *FoundStore {
	return &FoundStore{
		table: state.ForFile(path, state.List, state.ParseList(foundFileKey)),
		cands: state.ForFile(filepath.Join(filepath.Dir(path), FoundCandidatesFileName), state.Map,
			state.ParseMap[int, FoundCandidates](state.IntKey)),
	}
}

// Candidates is every anime's stored candidates, by anime id.
func (s *FoundStore) Candidates() (map[int]FoundCandidates, error) {
	rows, err := s.cands.Rows()
	if err != nil {
		return nil, fmt.Errorf("read found candidates: %w", err)
	}
	out, err := state.DecodeMap[int, FoundCandidates](rows, state.ParseIntKey)
	if err != nil {
		return nil, fmt.Errorf("parse found candidates: %w", err)
	}
	return out, nil
}

// PutCandidates writes one anime's candidates: its row alone, never the table.
func (s *FoundStore) PutCandidates(c FoundCandidates) error {
	body, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := s.cands.Put(state.IntKey(c.AnimeID), body); err != nil {
		return fmt.Errorf("write found candidates: %w", err)
	}
	return nil
}

// DeleteCandidates drops these anime's candidates.
func (s *FoundStore) DeleteCandidates(animeIDs ...int) error {
	keys := make([]string, len(animeIDs))
	for i, id := range animeIDs {
		keys[i] = state.IntKey(id)
	}
	if err := s.cands.Delete(keys...); err != nil {
		return fmt.Errorf("delete found candidates: %w", err)
	}
	return nil
}

func (s *FoundStore) loadLocked() ([]FoundFile, error) {
	rows, err := s.table.Rows()
	if err != nil {
		return nil, fmt.Errorf("read found files: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	list, err := state.Decode[FoundFile](rows)
	if err != nil {
		return nil, fmt.Errorf("parse found files: %w", err)
	}
	return list, nil
}

func (s *FoundStore) saveLocked(list []FoundFile) error {
	rows, err := state.Encode(list, foundFileKey)
	if err != nil {
		return err
	}
	if err := s.table.Save(rows); err != nil {
		return fmt.Errorf("write found files: %w", err)
	}
	return nil
}

// All is every found file, in the order found.
func (s *FoundStore) All() ([]FoundFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

// Get is the entry of id.
func (s *FoundStore) Get(id string) (FoundFile, error) {
	list, err := s.All()
	if err != nil {
		return FoundFile{}, err
	}
	i := slices.IndexFunc(list, func(f FoundFile) bool { return f.ID == id })
	if i < 0 {
		return FoundFile{}, ErrFoundFileNotFound
	}
	return list[i], nil
}

// Update applies change to the whole list and saves it.
func (s *FoundStore) Update(change func([]FoundFile) []FoundFile) ([]FoundFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	list = change(list)
	if err := s.saveLocked(list); err != nil {
		return nil, err
	}
	return list, nil
}

// Edit changes the entry of id and saves it. ErrFoundFileNotFound for an id it doesn't hold.
func (s *FoundStore) Edit(id string, change func(*FoundFile) error) (FoundFile, error) {
	var out FoundFile
	missing := false
	var changeErr error
	_, err := s.Update(func(list []FoundFile) []FoundFile {
		i := slices.IndexFunc(list, func(f FoundFile) bool { return f.ID == id })
		if i < 0 {
			missing = true
			return list
		}
		if changeErr = change(&list[i]); changeErr == nil {
			list[i].UpdatedAt = time.Now()
		}
		out = list[i]
		return list
	})
	switch {
	case err != nil:
		return FoundFile{}, err
	case missing:
		return FoundFile{}, ErrFoundFileNotFound
	case changeErr != nil:
		return FoundFile{}, changeErr
	}
	return out, nil
}

// Forget drops the entry of id. The file itself is never touched.
func (s *FoundStore) Forget(id string) error {
	missing := false
	_, err := s.Update(func(list []FoundFile) []FoundFile {
		i := slices.IndexFunc(list, func(f FoundFile) bool { return f.ID == id })
		if i < 0 {
			missing = true
			return list
		}
		return slices.Delete(list, i, i+1)
	})
	if err == nil && missing {
		return ErrFoundFileNotFound
	}
	return err
}
