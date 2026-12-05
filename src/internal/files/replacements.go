package files

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// ReplacementsFileName is the file the replacements table imports once (decisions/218): the
// pending "find again" replacements (decisions/208): a better release found for episodes already downloaded, whose old release stays
// until the new one is in the library.
const ReplacementsFileName = "replacements.json"

// PendingReplacement is one new torrent that replaces older downloads once it is organized.
type PendingReplacement struct {
	// NewHash is the torrent the records now point at.
	NewHash string `json:"new_hash"`
	AnimeID int    `json:"anime_id"`
	// Old are the records it replaced, as they were: their torrents (and files) go once NewHash is
	// in the library, and they are written back if NewHash fails.
	Old       []EpisodeStruct `json:"old"`
	CreatedAt time.Time       `json:"created_at"`
	// OldFiles are the old torrents' files as they were on disk when the replacement began: a
	// release handed to Shoko is looked up in Shoko by them once its files are deleted, also
	// where Shoko moved them (decisions/208).
	OldFiles []ReplacedFile `json:"old_files,omitempty"`
}

// ReplacedFile is one file of a replaced torrent: its path as the app placed it and its size.
type ReplacedFile struct {
	Hash string `json:"hash"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// FilesOf is the recorded files of the old torrent hash.
func (r PendingReplacement) FilesOf(hash string) []ReplacedFile {
	var out []ReplacedFile
	for _, f := range r.OldFiles {
		if strings.EqualFold(f.Hash, hash) {
			out = append(out, f)
		}
	}
	return out
}

// ReplacementStore is the replacements table, one row per new torrent by its hash
// (replacements.json until decisions/218). Every change goes through it under one lock.
type ReplacementStore struct {
	table *state.Table
	mu    sync.Mutex
}

func replacementKey(_ int, r PendingReplacement) string { return r.NewHash }

// NewReplacementStore opens the store in the database of path's folder; path is the
// replacements.json it imports once.
func NewReplacementStore(path string) *ReplacementStore {
	return &ReplacementStore{table: state.ForFile(path, state.List, state.ParseList(replacementKey))}
}

func (s *ReplacementStore) loadLocked() ([]PendingReplacement, error) {
	rows, err := s.table.Rows()
	if err != nil {
		return nil, fmt.Errorf("read replacements: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	list, err := state.Decode[PendingReplacement](rows)
	if err != nil {
		return nil, fmt.Errorf("parse replacements: %w", err)
	}
	return list, nil
}

func (s *ReplacementStore) saveLocked(list []PendingReplacement) error {
	rows, err := state.Encode(list, replacementKey)
	if err != nil {
		return err
	}
	if err := s.table.Save(rows); err != nil {
		return fmt.Errorf("write replacements: %w", err)
	}
	return nil
}

// All is every pending replacement.
func (s *ReplacementStore) All() ([]PendingReplacement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

// Add records r. A replacement already pending for the same new torrent gets r's old records
// added (one pack replacing several episodes found one by one); an old record is kept once per
// episode, the first one: it is what was there before any of them.
//
// An old record whose torrent is itself a pending replacement's new torrent (find again run twice
// before the first new release finished) carries that replacement's old records for the same
// episodes along: the first release goes when r's torrent is in the library, with the dropped one in
// between. Left behind, it waited on a torrent that would never finish (207329, 2026-12-01).
func (s *ReplacementStore) Add(r PendingReplacement) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		return err
	}
	var carried []EpisodeStruct
	var carriedFiles []ReplacedFile
	for _, old := range r.Old {
		for j := range list {
			if !strings.EqualFold(list[j].NewHash, old.EpisodeHash) || strings.EqualFold(list[j].NewHash, r.NewHash) {
				continue
			}
			list[j].Old = slices.DeleteFunc(list[j].Old, func(o EpisodeStruct) bool {
				if o.Key() == old.Key() {
					carried = append(carried, o)
					for _, f := range list[j].FilesOf(o.EpisodeHash) {
						if !slices.Contains(carriedFiles, f) {
							carriedFiles = append(carriedFiles, f)
						}
					}
					return true
				}
				return false
			})
		}
	}
	list = slices.DeleteFunc(list, func(p PendingReplacement) bool { return len(p.Old) == 0 })
	// The carried records come first: they are what the episodes had before any find again.
	r.Old = append(carried, r.Old...)
	r.OldFiles = append(carriedFiles, r.OldFiles...)
	i := slices.IndexFunc(list, func(p PendingReplacement) bool { return p.NewHash == r.NewHash })
	if i < 0 {
		list = append(list, r)
		return s.saveLocked(list)
	}
	for _, old := range r.Old {
		if !slices.ContainsFunc(list[i].Old, func(o EpisodeStruct) bool { return o.Key() == old.Key() }) {
			list[i].Old = append(list[i].Old, old)
		}
	}
	for _, f := range r.OldFiles {
		if !slices.Contains(list[i].OldFiles, f) {
			list[i].OldFiles = append(list[i].OldFiles, f)
		}
	}
	return s.saveLocked(list)
}

// Take removes and returns the replacement pending for newHash; nil when there is none.
func (s *ReplacementStore) Take(newHash string) (*PendingReplacement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(p PendingReplacement) bool { return p.NewHash == newHash })
	if i < 0 {
		return nil, nil
	}
	r := list[i]
	if err := s.saveLocked(slices.Delete(list, i, i+1)); err != nil {
		return nil, err
	}
	return &r, nil
}
