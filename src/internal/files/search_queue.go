package files

import (
	"fmt"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// SearchQueueFileName is the file the search_queue table imports once (decisions/218): the search
// queue's state (decisions/191). Not to be
// confused with the queues table, the download queues the user makes, which order and rank the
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
	// SearchReasonBook: a book title's search (the books spec, section 11): the shared worker runs it
	// after the anime entries with book_search_queue, and the books worker from book_search_budget.
	// Episodes is empty. MediaID is the title's AniList MANGA id (decisions/232).
	SearchReasonBook = "book"
)

// SearchQueueState is the search_queue table's one row.
type SearchQueueState struct {
	Entries []SearchQueueEntry `json:"entries"`
	// Known are the anime a check has seen, so an anime appearing in a list later gets its local
	// look in the stored sweeps once (decisions/194).
	Known []int `json:"known"`
	// PeriodStart and Used are the budget's period and the searches run in it.
	PeriodStart  time.Time `json:"period_start,omitzero"`
	Used         int       `json:"used"`
	LastSearchAt time.Time `json:"last_search_at,omitzero"`
	// BookDay, BookUsed and BookLastSearchAt are the books worker's own budget (book_search_budget a
	// day), apart from the shared one (decisions/232).
	BookDay          time.Time `json:"book_day,omitzero"`
	BookUsed         int       `json:"book_used,omitempty"`
	BookLastSearchAt time.Time `json:"book_last_search_at,omitzero"`
}

// SearchQueueStore is the search_queue table: the whole SearchQueueState in one row
// (search_queue.json until decisions/218). Every change goes through it under one lock.
type SearchQueueStore struct {
	table *state.Table
	mu    sync.Mutex
}

// NewSearchQueueStore opens the store in the database of path's folder; path is the
// search_queue.json it imports once.
func NewSearchQueueStore(path string) *SearchQueueStore {
	return &SearchQueueStore{table: state.ForFile(path, state.Doc, state.ParseDoc[SearchQueueState]())}
}

func (s *SearchQueueStore) loadLocked() (SearchQueueState, error) {
	st, err := state.LoadDoc[SearchQueueState](s.table)
	if err != nil {
		return SearchQueueState{}, fmt.Errorf("read search queue: %w", err)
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
	if err := state.SaveDocValue(s.table, st); err != nil {
		return st, fmt.Errorf("write search queue: %w", err)
	}
	return st, nil
}
