package files

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"AutoAnimeDownloader/src/internal/nyaa"
)

// SweepsDirName is the folder of the daily sweeps in the data folder: one <unix seconds>.json per
// sweep, kept sweep_keep_days (decisions/190).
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

// SweepStore is the sweeps folder. The newest run is kept in memory: every check rematches it.
type SweepStore struct {
	dir string
	mu  sync.Mutex
	// last is the newest run, read from disk once.
	last       *SweepRun
	lastLoaded bool
	// cache holds the runs Recent read, by file name: every check asks for them.
	cache map[string]*SweepRun
}

// NewSweepStore opens the store at dir (created on the first save).
func NewSweepStore(dir string) *SweepStore { return &SweepStore{dir: dir} }

func (s *SweepStore) files() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if _, err := strconv.ParseInt(strings.TrimSuffix(e.Name(), ".json"), 10, 64); err != nil {
			continue
		}
		out = append(out, e.Name())
	}
	// Same-length decimal names sort as numbers; a shorter one is older.
	slices.SortFunc(out, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	return out, nil
}

func (s *SweepStore) read(name string) (*SweepRun, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		return nil, err
	}
	var run SweepRun
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, fmt.Errorf("parse sweep %s: %w", name, err)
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
	names, err := s.files()
	if err != nil {
		return nil, err
	}
	s.lastLoaded = true
	for i := len(names) - 1; i >= 0; i-- {
		run, err := s.read(names[i])
		if err != nil {
			continue // a damaged file: the one before it is the newest readable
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
	names, err := s.files()
	if err != nil {
		return nil, time.Time{}, err
	}
	if s.cache == nil {
		s.cache = map[string]*SweepRun{}
	}
	keep := map[string]bool{}
	for i, name := range names {
		secs, _ := strconv.ParseInt(strings.TrimSuffix(name, ".json"), 10, 64)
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
	names, err := s.files()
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
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create sweeps folder: %w", err)
	}
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	name := strconv.FormatInt(run.ReadAt.Unix(), 10) + ".json"
	tmp := filepath.Join(s.dir, name+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write sweep: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(s.dir, name)); err != nil {
		return fmt.Errorf("write sweep: %w", err)
	}
	s.last, s.lastLoaded = &run, true

	names, err := s.files()
	if err != nil {
		return nil
	}
	cutoff := run.ReadAt.Add(-time.Duration(keepDays) * 24 * time.Hour)
	for _, n := range names {
		if n == name {
			continue
		}
		secs, _ := strconv.ParseInt(strings.TrimSuffix(n, ".json"), 10, 64)
		if keepDays <= 0 || time.Unix(secs, 0).Before(cutoff) {
			_ = os.Remove(filepath.Join(s.dir, n))
		}
	}
	return nil
}
