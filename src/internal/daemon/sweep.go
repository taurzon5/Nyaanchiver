package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// The daily sweep (decisions/190): once a day the app reads the uploads Nyaa listed since the last
// sweep, in the first category of each Nyaa categories setting, and stores them in the sweeps table. Every
// check then matches the anime against those rows without going online, through the searches' own
// scrapers (categoryFallback.offline); only the search queue (searchqueue.go) and the hand actions
// search Nyaa.

// sweepStore is the sweeps table, set once at start (SetSweepStore). Unset (tests, debug): no sweep runs and
// a check matches nothing offline.
var sweepStore atomic.Pointer[files.SweepStore]

// SetSweepStore is called once by the daemon's main.
func SetSweepStore(s *files.SweepStore) { sweepStore.Store(s) }

// ErrSweepRunning is RunSweep's answer while another sweep reads Nyaa.
var ErrSweepRunning = errors.New("a sweep is already running")

// sweepRetry is how long a sweep that couldn't read Nyaa waits before trying again.
const sweepRetry = 30 * time.Minute

// sweepMu keeps two sweeps from reading the same listings at once: the scheduler's and POST /sweep.
var sweepMu sync.Mutex

// sweepRunning, sweepNextAt and sweepLastError are what the Status page shows besides the stored
// sweeps.
var (
	sweepStatusMu  sync.Mutex
	sweepRunning   bool
	sweepNextAt    time.Time
	sweepLastError string
)

// SweepStatus is GET /sweep's answer.
type SweepStatus struct {
	Running bool `json:"running"`
	// NextAt is when the scheduler sweeps next; nil while the loop is stopped.
	NextAt *time.Time `json:"next_at"`
	// LastError is why the latest attempt read nothing, "" after a sweep that read.
	LastError string `json:"last_error,omitempty"`
	// Last is the newest stored sweep; nil before the first one.
	Last *SweepSummary `json:"last"`
	// Categories are what the next sweep reads.
	Categories []string `json:"categories"`
}

// SweepSummary is a stored sweep without its rows.
type SweepSummary struct {
	ReadAt   time.Time         `json:"read_at"`
	Rows     int               `json:"rows"`
	Requests int               `json:"requests"`
	Errors   map[string]string `json:"errors,omitempty"`
	// Oldest is the oldest upload it read: a catch-up reads back days.
	Oldest *time.Time `json:"oldest,omitempty"`
}

// GetSweepStatus is the sweep's state for the Status page and `sweep`.
func GetSweepStatus(configs *files.Config) SweepStatus {
	sweepStatusMu.Lock()
	st := SweepStatus{Running: sweepRunning, LastError: sweepLastError}
	if !sweepNextAt.IsZero() {
		next := sweepNextAt
		st.NextAt = &next
	}
	sweepStatusMu.Unlock()
	st.Categories = sweepCategories(configs, loadQueues())
	if s := sweepStore.Load(); s != nil {
		if last, err := s.Last(); err == nil && last != nil {
			st.Last = summarizeSweep(last)
		}
	}
	return st
}

func summarizeSweep(run *files.SweepRun) *SweepSummary {
	sum := &SweepSummary{ReadAt: run.ReadAt, Rows: len(run.Rows), Requests: run.Requests, Errors: run.Errors}
	for _, r := range run.Rows {
		if r.Date.IsZero() {
			continue
		}
		if sum.Oldest == nil || r.Date.Before(*sum.Oldest) {
			d := r.Date
			sum.Oldest = &d
		}
	}
	return sum
}

// sweepCategories is the categories the check's offline searches judge: the first category of the
// global nyaa_sections and of every download queue's own, in the fallback order. The later
// categories of a fallback are only walked by the search queue's online search (decisions/190), so
// reading their listings would buy nothing. The trusted-only switch doesn't matter here: the
// listing is read whole, and a trusted-only search keeps the trusted rows (nyaa.Offline).
func sweepCategories(configs *files.Config, queues []files.DownloadQueue) []string {
	var on []string
	add := func(s nyaa.Sections) {
		on = append(on, s.Normalized().Categories[0])
	}
	if configs != nil {
		add(configs.NyaaSections)
	} else {
		add(nyaa.DefaultSections())
	}
	for _, q := range queues {
		if q.NyaaSections != nil {
			add(*q.NyaaSections)
		}
	}
	var out []string
	for _, c := range nyaa.CategoryNames() {
		if slices.Contains(on, c) {
			out = append(out, c)
		}
	}
	// English Literature for the books, matched offline by the book check (decisions/232) and judged
	// by the daily scan (decisions/291).
	if configs != nil && configs.BooksEnabled && (configs.BookSweepLiterature || configs.BookDailyScan) {
		out = append(out, nyaa.LiteratureEnglish)
	}
	return out
}

// lastScheduledSweep is the latest sweep time at or before now: today's sweep hour, or yesterday's
// when now is before it.
func lastScheduledSweep(hour int, now time.Time) time.Time {
	y, m, d := now.Date()
	at := time.Date(y, m, d, hour, 0, 0, 0, now.Location())
	if at.After(now) {
		at = at.AddDate(0, 0, -1)
	}
	return at
}

// nextScheduledSweep is the first sweep time after now.
func nextScheduledSweep(hour int, now time.Time) time.Time {
	return lastScheduledSweep(hour, now).AddDate(0, 0, 1)
}

// sweepDue reports whether a sweep should run now: none was read since the latest sweep time (the
// app was off at the sweep hour, or this is its first start).
func sweepDue(hour int, last *files.SweepRun, now time.Time) bool {
	return last == nil || last.ReadAt.Before(lastScheduledSweep(hour, now))
}

// RunSweep reads every category's listing back to the newest upload the last sweep read, at most
// sweep_catch_up_days back, and stores what it read (decisions/190). A category whose read fails is
// read again by the next sweep from the same point; when every category fails nothing is stored, so
// the rows the checks rematch stay those of the last sweep that read.
func RunSweep(configs *files.Config, now time.Time) (*files.SweepRun, error) {
	store := sweepStore.Load()
	if store == nil {
		return nil, errors.New("no sweep store")
	}
	if !sweepMu.TryLock() {
		return nil, ErrSweepRunning
	}
	defer sweepMu.Unlock()
	setSweepRunning(true)
	defer setSweepRunning(false)

	last, err := store.Last()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the last sweep; reading back the whole catch-up window")
	}
	notBefore := now.Add(-time.Duration(configs.SweepCatchUpDays) * 24 * time.Hour)
	run := files.SweepRun{ReadAt: now, Newest: map[string]int64{}, Errors: map[string]string{}}
	if last != nil {
		for c, id := range last.Newest {
			run.Newest[c] = id
		}
	}
	categories := sweepCategories(configs, loadQueues())
	for _, c := range categories {
		after := run.Newest[c]
		rows, pages, err := nyaa.ReadListing(c, after, notBefore)
		run.Requests += pages
		if err != nil {
			logger.Logger.Warn().Err(err).Str("category", c).Msg("Sweep could not read a Nyaa listing; the next sweep reads it from the same point")
			run.Errors[c] = err.Error()
			continue
		}
		if len(rows) > 0 {
			run.Newest[c] = rows[0].ID
		}
		run.Rows = append(run.Rows, rows...)
	}
	if len(run.Errors) == len(categories) {
		err := fmt.Errorf("could not read any Nyaa listing: %s", run.Errors[categories[0]])
		setSweepError(err.Error())
		return nil, err
	}
	if len(run.Errors) == 0 {
		run.Errors = nil
	}
	if err := store.Save(run, configs.SweepKeepDays); err != nil {
		setSweepError(err.Error())
		return nil, err
	}
	setSweepError("")
	logger.Logger.Info().
		Int("uploads", len(run.Rows)).
		Int("requests", run.Requests).
		Strs("categories", categories).
		Msg("Sweep read the Nyaa uploads since the last one")
	return &run, nil
}

func setSweepRunning(v bool) {
	sweepStatusMu.Lock()
	sweepRunning = v
	sweepStatusMu.Unlock()
}

func setSweepError(msg string) {
	sweepStatusMu.Lock()
	sweepLastError = msg
	sweepStatusMu.Unlock()
}

func setSweepNextAt(t time.Time) {
	sweepStatusMu.Lock()
	sweepNextAt = t
	sweepStatusMu.Unlock()
}

// RequestSweep runs a sweep now, in the background, and a check after it: POST /sweep. It returns
// ErrSweepRunning when one already is.
func RequestSweep(fm FileManagerInterface) error {
	configs, err := fm.LoadConfigs()
	if err != nil {
		return err
	}
	if sweepStore.Load() == nil {
		return errors.New("no sweep store")
	}
	sweepStatusMu.Lock()
	busy := sweepRunning
	sweepStatusMu.Unlock()
	if busy {
		return ErrSweepRunning
	}
	go func() {
		if _, err := RunSweep(configs, time.Now()); err == nil {
			KickCheck()
		}
	}()
	return nil
}

// runSweepScheduler sweeps at the sweep hour, and at start when the app missed one (the catch-up),
// then asks the loop for a check so the new uploads are matched at once. It ends with ctx.
func runSweepScheduler(ctx context.Context, fm FileManagerInterface) {
	defer setSweepNextAt(time.Time{})
	for {
		configs, err := fm.LoadConfigs()
		if err != nil {
			logger.Logger.Warn().Err(err).Msg("Sweep scheduler could not read the config")
			if !sleepCtx(ctx, sweepRetry) {
				return
			}
			continue
		}
		now := time.Now()
		var last *files.SweepRun
		if s := sweepStore.Load(); s != nil {
			last, _ = s.Last()
		} else {
			return
		}
		wait := time.Until(nextScheduledSweep(configs.SweepHour, now))
		if sweepDue(configs.SweepHour, last, now) {
			if _, err := RunSweep(configs, now); err == nil {
				KickCheck()
			} else if !errors.Is(err, ErrSweepRunning) {
				wait = min(wait, sweepRetry)
			}
		}
		setSweepNextAt(time.Now().Add(wait))
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-sweepWake:
		}
	}
}

// sweepWake makes the scheduler read the config again (the sweep hour changed).
var sweepWake = make(chan struct{}, 1)

// WakeSweepScheduler is called after a config save.
func WakeSweepScheduler() {
	select {
	case sweepWake <- struct{}{}:
	default:
	}
}

// checkKick asks the loop for a check now instead of at the end of its wait (KickCheck).
var checkKick = make(chan struct{}, 1)

// KickCheck asks the running loop for a check now; with no loop running it does nothing.
func KickCheck() {
	select {
	case checkKick <- struct{}{}:
	default:
	}
}

// sweepRematchWindow is how far back the stored sweeps go that every check matches again: the
// last day's, so a sweep run by hand on top of the scheduled one doesn't hide the day's uploads.
const sweepRematchWindow = 24 * time.Hour

// sweepRows is the rows every check matches again, read at the check's start, as a pool.
func sweepRows(now time.Time) pool {
	s := sweepStore.Load()
	if s == nil {
		return pool{offline: nyaa.NewOffline(nil)}
	}
	rows, readAt, err := s.Recent(now.Add(-sweepRematchWindow))
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the stored sweeps; this check matches nothing offline")
		return pool{offline: nyaa.NewOffline(nil)}
	}
	return newPool(animeRows(rows), readAt)
}

// allSweepRows is every stored sweep's rows, for the local look of an anime just added
// (decisions/194).
func allSweepRows() pool {
	s := sweepStore.Load()
	if s == nil {
		return pool{offline: nyaa.NewOffline(nil)}
	}
	rows, readAt, err := s.All()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the stored sweeps for a new anime's local look")
		return pool{offline: nyaa.NewOffline(nil)}
	}
	return newPool(animeRows(rows), readAt)
}

// animeRows are the stored sweeps' rows of the anime categories: the Literature ones are the book
// check's (decisions/232). Left in, their older first read would move a pool's from (the window an
// anime's local look trusts, decisions/194) before the anime rows reach.
func animeRows(rows []nyaa.Row) []nyaa.Row {
	out := make([]nyaa.Row, 0, len(rows))
	for _, r := range rows {
		if !nyaa.IsLiteratureCategory(r.Category) {
			out = append(out, r)
		}
	}
	return out
}
