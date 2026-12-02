package files

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"
)

// OPEDFileName is the record of the creditless openings and endings the app took, one torrent per
// anime (decisions/211). It keeps them from being fetched twice, makes their torrent a referenced
// one for the orphan sweep, and says which torrent goes when the anime leaves the library.
const OPEDFileName = "op_ed.json"

// OPEDRecord is one anime's creditless openings and endings: the torrent they came from and the
// files of it the app downloads (every other file of the torrent is skipped).
type OPEDRecord struct {
	MediaID int    `json:"media_id"`
	Name    string `json:"name"`
	// Hash is the torrent's info hash, lower case.
	Hash string `json:"hash"`
	// Release is the torrent's name on Nyaa, and NyaaID its /view id.
	Release string `json:"release"`
	NyaaID  int    `json:"nyaa_id,omitempty"`
	// Files are the torrent paths taken, as Nyaa's file list gives them.
	Files   []string  `json:"files"`
	AddedAt time.Time `json:"added_at"`
	// FollowsEpisodes is set on a torrent the search queue added for an anime with episode records:
	// it goes when the last of them goes. One taken by hand (the button) is the user's, like any
	// hand download (decisions/121), and stays until the user deletes it.
	FollowsEpisodes bool `json:"follows_episodes,omitempty"`
	// HandedToShoko is set when the torrent finished in one of Shoko's import folders: Shoko was
	// asked to import it, and its files are Shoko's (decisions/152): a removal never deletes them.
	HandedToShoko bool `json:"handed_to_shoko,omitempty"`
	// Released is set when disable_seeding took the finished torrent out of qBittorrent: its files
	// stay in the library, its placement with them.
	Released bool `json:"released,omitempty"`
}

// OPEDState is op_ed.json.
type OPEDState struct {
	Records []OPEDRecord `json:"records"`
}

// ByMedia is the anime's record.
func (st OPEDState) ByMedia(mediaID int) (OPEDRecord, bool) {
	for _, r := range st.Records {
		if r.MediaID == mediaID {
			return r, true
		}
	}
	return OPEDRecord{}, false
}

// ByHash is the record of a torrent (any case).
func (st OPEDState) ByHash(hash string) (OPEDRecord, bool) {
	for _, r := range st.Records {
		if strings.EqualFold(r.Hash, hash) {
			return r, true
		}
	}
	return OPEDRecord{}, false
}

// OPEDStore is op_ed.json. Every change goes through it under one lock.
type OPEDStore struct {
	path string
	mu   sync.Mutex
}

// NewOPEDStore opens the store at path (created on the first save).
func NewOPEDStore(path string) *OPEDStore { return &OPEDStore{path: path} }

func (s *OPEDStore) loadLocked() (OPEDState, error) {
	var st OPEDState
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return st, fmt.Errorf("read op_ed records: %w", err)
	case len(data) > 0:
		if err := json.Unmarshal(data, &st); err != nil {
			return st, fmt.Errorf("parse op_ed records: %w", err)
		}
	}
	return st, nil
}

// Load is the saved state.
func (s *OPEDStore) Load() (OPEDState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

// Update runs change over the saved state and saves it. change returning an error saves nothing.
func (s *OPEDStore) Update(change func(*OPEDState) error) (OPEDState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.loadLocked()
	if err != nil {
		return st, err
	}
	if err := change(&st); err != nil {
		return st, err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return st, err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return st, fmt.Errorf("write op_ed records: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return st, fmt.Errorf("write op_ed records: %w", err)
	}
	return st, nil
}
