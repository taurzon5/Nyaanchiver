package files

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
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

// FoundStore is the found_files table, one row per file by id (found_files.json until
// decisions/218). Every change goes through it under one lock.
type FoundStore struct {
	table *state.Table
	mu    sync.Mutex
}

func foundFileKey(_ int, f FoundFile) string { return f.ID }

// NewFoundStore opens the store in the database of path's folder; path is the found_files.json it
// imports once.
func NewFoundStore(path string) *FoundStore {
	return &FoundStore{table: state.ForFile(path, state.List, state.ParseList(foundFileKey))}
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
