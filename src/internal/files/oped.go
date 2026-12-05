package files

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// OPEDFileName is the file the op_ed table imports once (decisions/218): the record of the creditless openings and endings the app took, one torrent per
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

// OPEDState is the op_ed table's one row.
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

// OPEDStore is the op_ed table: the whole OPEDState in one row (op_ed.json until decisions/218).
// Every change goes through it under one lock.
type OPEDStore struct {
	table *state.Table
	mu    sync.Mutex
}

// NewOPEDStore opens the store in the database of path's folder; path is the op_ed.json it imports
// once.
func NewOPEDStore(path string) *OPEDStore {
	return &OPEDStore{table: state.ForFile(path, state.Doc, state.ParseDoc[OPEDState]())}
}

func (s *OPEDStore) loadLocked() (OPEDState, error) {
	st, err := state.LoadDoc[OPEDState](s.table)
	if err != nil {
		return OPEDState{}, fmt.Errorf("read op_ed records: %w", err)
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
	if err := state.SaveDocValue(s.table, st); err != nil {
		return st, fmt.Errorf("write op_ed records: %w", err)
	}
	return st, nil
}
