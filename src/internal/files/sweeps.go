package files

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// SweepsDirName is the folder the daily sweeps were kept in, one <unix seconds>.json per sweep,
// until decisions/218: now the sweeps table, one row per sweep keyed by its unix seconds, kept
// sweep_keep_days (decisions/190). The folder is what the table imports once.
const SweepsDirName = "sweeps"

// SweepRun is one sweep of Nyaa's listings: the uploads it read, by category, newest first.
type SweepRun struct {
	// ReadAt is when the sweep read the listings. An airing episode's "wait N hours" rule measures
	// against it (decisions/192).
	ReadAt time.Time `json:"read_at"`
	// Newest is, per category, the newest upload id read so far: the next sweep stops there. A
	// category this run could not read keeps the previous run's value.
	Newest map[string]int64 `json:"newest"`
	// Errors are the categories this run could not read, with why. Their uploads are read by the
	// next sweep, from Newest.
	Errors map[string]string `json:"errors,omitempty"`
	// Requests is how many listing pages the run fetched.
	Requests int        `json:"requests"`
	Rows     []nyaa.Row `json:"rows"`
}

// SweepStore is the sweeps table. The newest run is kept in memory: every check rematches it.
type SweepStore struct {
	table *state.Table
	mu    sync.Mutex
	// last is the newest run, read from disk once.
	last       *SweepRun
	lastLoaded bool
	// cache holds the runs Recent read, by key: every check asks for them.
	cache map[string]*SweepRun
}

// sweepFileKey is the key of an old sweep file: its unix seconds.
func sweepFileKey(name string) (string, bool) {
	key, ok := strings.CutSuffix(name, ".json")
	if !ok {
		return "", false
	}
	if _, err := strconv.ParseInt(key, 10, 64); err != nil {
		return "", false
	}
	return key, true
}

func sweepFileBody(data []byte) ([]byte, error) {
	var run SweepRun
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, err
	}
	return json.Marshal(run)
}

// NewSweepStore opens the store in the database of dir's parent; dir is the sweeps folder it
// imports once.
func NewSweepStore(dir string) *SweepStore {
	return &SweepStore{table: state.ForFolder(dir, sweepFileKey, sweepFileBody)}
}

// keys are the stored sweeps' keys, oldest first.
func (s *SweepStore) keys() ([]string, error) {
	all, err := s.table.Keys()
	if err != nil {
		return nil, err
	}
	out := slices.DeleteFunc(all, func(k string) bool {
		_, err := strconv.ParseInt(k, 10, 64)
		return err != nil
	})
	// Same-length decimal keys sort as numbers; a shorter one is older.
	slices.SortFunc(out, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	return out, nil
}

func (s *SweepStore) read(key string) (*SweepRun, error) {
	data, ok, err := s.table.Get(key)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("sweep %s is gone", key)
	}
	var run SweepRun
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, fmt.Errorf("parse sweep %s: %w", key, err)
	}
	return &run, nil
}

// Last is the newest sweep, nil when there is none.
func (s *SweepStore) Last() (*SweepRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastLocked()
}

func (s *SweepStore) lastLocked() (*SweepRun, error) {
	if s.lastLoaded {
		return s.last, nil
	}
	names, err := s.keys()
	if err != nil {
		return nil, err
	}
	s.lastLoaded = true
	for i := len(names) - 1; i >= 0; i-- {
		run, err := s.read(names[i])
		if err != nil {
			continue // a damaged row: the one before it is the newest readable
		}
		s.last = run
		return run, nil
	}
	return nil, nil
}

// Recent is the rows of the sweeps read at since or later, oldest first, and always the newest
// sweep's: what every check matches again without going online (decisions/190). readAt is the
// newest of those sweeps' read times, also when it read no new upload (decisions/192).
func (s *SweepStore) Recent(since time.Time) (rows []nyaa.Row, readAt time.Time, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := s.keys()
	if err != nil {
		return nil, time.Time{}, err
	}
	if s.cache == nil {
		s.cache = map[string]*SweepRun{}
	}
	keep := map[string]bool{}
	for i, name := range names {
		secs, _ := strconv.ParseInt(name, 10, 64)
		if time.Unix(secs, 0).Before(since) && i != len(names)-1 {
			continue
		}
		run := s.cache[name]
		if run == nil {
			if run, err = s.read(name); err != nil {
				continue
			}
			s.cache[name] = run
		}
		keep[name] = true
		rows = append(rows, run.Rows...)
		if run.ReadAt.After(readAt) {
			readAt = run.ReadAt
		}
	}
	for name := range s.cache {
		if !keep[name] {
			delete(s.cache, name)
		}
	}
	return rows, readAt, nil
}

// All is every stored sweep's rows, oldest sweep first, and the newest read time: the local look
// of an anime just added (decisions/194).
func (s *SweepStore) All() (rows []nyaa.Row, readAt time.Time, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := s.keys()
	if err != nil {
		return nil, time.Time{}, err
	}
	for _, name := range names {
		run, err := s.read(name)
		if err != nil {
			continue
		}
		rows = append(rows, run.Rows...)
		if run.ReadAt.After(readAt) {
			readAt = run.ReadAt
		}
	}
	return rows, readAt, nil
}

// Save writes run as the newest sweep and removes the sweeps older than keepDays (0 keeps one
// day's worth: the newest).
func (s *SweepStore) Save(run SweepRun, keepDays int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	name := strconv.FormatInt(run.ReadAt.Unix(), 10)
	if err := s.table.Put(name, data); err != nil {
		return fmt.Errorf("write sweep: %w", err)
	}
	s.last, s.lastLoaded = &run, true

	names, err := s.keys()
	if err != nil {
		return nil
	}
	cutoff := run.ReadAt.Add(-time.Duration(keepDays) * 24 * time.Hour)
	var old []string
	for _, n := range names {
		if n == name {
			continue
		}
		secs, _ := strconv.ParseInt(n, 10, 64)
		if keepDays <= 0 || time.Unix(secs, 0).Before(cutoff) {
			old = append(old, n)
		}
	}
	_ = s.table.Delete(old...)
	return nil
}
