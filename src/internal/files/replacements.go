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
	"time"
)

// ReplacementsFileName is the pending "find again" replacements in the data folder
// (decisions/208): a better release found for episodes already downloaded, whose old release stays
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
}

// ReplacementStore is replacements.json. Every change goes through it under one lock.
type ReplacementStore struct {
	path string
	mu   sync.Mutex
}

// NewReplacementStore opens the store at path (created on the first save).
func NewReplacementStore(path string) *ReplacementStore { return &ReplacementStore{path: path} }

func (s *ReplacementStore) loadLocked() ([]PendingReplacement, error) {
	var list []PendingReplacement
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("read replacements: %w", err)
	case len(data) > 0:
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, fmt.Errorf("parse replacements: %w", err)
		}
	}
	return list, nil
}

func (s *ReplacementStore) saveLocked(list []PendingReplacement) error {
	if list == nil {
		list = []PendingReplacement{}
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write replacements: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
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
	for _, old := range r.Old {
		for j := range list {
			if !strings.EqualFold(list[j].NewHash, old.EpisodeHash) || strings.EqualFold(list[j].NewHash, r.NewHash) {
				continue
			}
			list[j].Old = slices.DeleteFunc(list[j].Old, func(o EpisodeStruct) bool {
				if o.Key() == old.Key() {
					carried = append(carried, o)
					return true
				}
				return false
			})
		}
	}
	list = slices.DeleteFunc(list, func(p PendingReplacement) bool { return len(p.Old) == 0 })
	// The carried records come first: they are what the episodes had before any find again.
	r.Old = append(carried, r.Old...)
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
