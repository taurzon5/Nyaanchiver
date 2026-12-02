package files

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"time"
)

// SearchQueueFileName is the search queue's state in the data folder (decisions/191). Not to be
// confused with queues.json, the download queues the user makes, which order and rank the
// searches: the search queue holds back the searches themselves.
const SearchQueueFileName = "search_queue.json"

// SearchQueueEntry is one anime waiting for an online search.
type SearchQueueEntry struct {
	MediaID int    `json:"media_id"`
	Name    string `json:"name"`
	// JoinedAt orders the queue, oldest first. A search the anime waits for again keeps it.
	JoinedAt time.Time `json:"joined_at"`
	// Reason is why it joined: SearchReasonNew, SearchReasonMissing or SearchReasonOPED. An anime
	// can have a SearchReasonOPED entry beside one of the others: the OP/ED entries are their own.
	Reason string `json:"reason"`
	// Episodes are the missing episodes the search is for, as the last check saw them.
	Episodes []int `json:"episodes"`
	// Misses counts the searches in a row that left an episode missing; RetryAt is when the next
	// one may run (1 h, doubling to 24 h, decisions/100's backoff per anime).
	Misses       int       `json:"misses,omitempty"`
	RetryAt      time.Time `json:"retry_at,omitzero"`
	LastSearchAt time.Time `json:"last_search_at,omitzero"`
}

// Why an anime joined the search queue.
const (
	// SearchReasonNew: an anime the app hadn't seen, after its local look in the stored sweeps.
	SearchReasonNew = "new"
	// SearchReasonMissing: an episode the sweeps didn't bring, search_queue_after_hours after it
	// aired (or one with no airing date: an old one).
	SearchReasonMissing = "missing"
	// SearchReasonOPED: the anime's creditless openings and endings, once it finished and its
	// episodes are downloaded (decisions/211). Episodes is empty; a search that finds none waits a
	// week.
	SearchReasonOPED = "op_ed"
)

// SearchQueueState is search_queue.json.
type SearchQueueState struct {
	Entries []SearchQueueEntry `json:"entries"`
	// Known are the anime a check has seen, so an anime appearing in a list later gets its local
	// look in the stored sweeps once (decisions/194).
	Known []int `json:"known"`
	// PeriodStart and Used are the budget's period and the searches run in it.
	PeriodStart  time.Time `json:"period_start,omitzero"`
	Used         int       `json:"used"`
	LastSearchAt time.Time `json:"last_search_at,omitzero"`
}

// SearchQueueStore is search_queue.json. Every change goes through it under one lock.
type SearchQueueStore struct {
	path string
	mu   sync.Mutex
}

// NewSearchQueueStore opens the store at path (created on the first save).
func NewSearchQueueStore(path string) *SearchQueueStore { return &SearchQueueStore{path: path} }

func (s *SearchQueueStore) loadLocked() (SearchQueueState, error) {
	var st SearchQueueState
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return st, fmt.Errorf("read search queue: %w", err)
	case len(data) > 0:
		if err := json.Unmarshal(data, &st); err != nil {
			return st, fmt.Errorf("parse search queue: %w", err)
		}
	}
	return st, nil
}

// Load is the saved state.
func (s *SearchQueueStore) Load() (SearchQueueState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

// Update runs change over the saved state and saves it.
func (s *SearchQueueStore) Update(change func(*SearchQueueState)) (SearchQueueState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.loadLocked()
	if err != nil {
		return st, err
	}
	change(&st)
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return st, err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return st, fmt.Errorf("write search queue: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return st, fmt.Errorf("write search queue: %w", err)
	}
	return st, nil
}
