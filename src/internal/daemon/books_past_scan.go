package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// The past scan (decisions/292): started by hand, it reads Nyaa's English Literature sorted by
// seeders, most first, page by page, and judges each page as the daily scan does (its filters, the
// AniList match, the fixed rule; decisions/291), so the older uploads still seeded fill the books
// folders. It stops at a release with fewer seeders than asked, at the pages asked (Nyaa lists at
// most nyaa.LiteratureMaxPages), once its size budget is spent, or when stopped. Each page's Nyaa
// and AniList reads run without the check lock; its adds take it (holdCheckLock), reading the
// followed titles, the owned volumes and the records again under it, so checks go on. What it
// judged lives in memory; what it writes is its downloads and the file lists it reads,
// which Nyaa's cache keeps (decisions/163, decisions/225, decisions/292).

// Past scan defaults.
const (
	pastScanDefaultPages = 10
	pastScanDefaultGB    = 50
	// pastScanKeepSkipped is how many skipped releases the status lists, the latest; the rest are
	// counted by reason.
	pastScanKeepSkipped = 200
)

// ErrPastScanRunning is StartPastScan's answer while one runs.
var ErrPastScanRunning = errors.New("a past scan is already running")

// ErrPastScanRequest is a past scan asked with a value out of range.
var ErrPastScanRequest = errors.New("invalid past scan")

// bookLiteraturePage reads one page of English Literature by seeders; the tests swap it.
var bookLiteraturePage = nyaa.LiteratureBySeeders

// pastScanBudgetWait is how long the past scan waits when AniList refuses a search to keep its
// budget, before asking again (pastScanBudgetTries times at most).
var pastScanBudgetWait = 30 * time.Second

const pastScanBudgetTries = 10

// PastScanRequest is POST /books/past-scan's body: all optional.
type PastScanRequest struct {
	// Query narrows the listing to Nyaa's search for these words; empty reads the whole category.
	Query string `json:"query,omitempty"`
	// Pages is how many listing pages to read, 75 releases each: default 10, at most 100.
	Pages int `json:"pages,omitempty"`
	// MinSeeders stops at the first release with fewer: default min_seeders, at least 1.
	MinSeeders int `json:"min_seeders,omitempty"`
	// MaxGB is what the scan may take in all, in GiB: default 50.
	MaxGB float64 `json:"max_gb,omitempty"`
}

// The ways a past scan ends.
const (
	PastScanEndFinished = "finished" // a release with too few seeders, or the listing's end
	PastScanEndPages    = "pages"    // read the pages asked
	PastScanEndBudget   = "budget"   // the size budget is spent
	PastScanEndStopped  = "stopped"  // stopped by hand
	PastScanEndError    = "error"    // Nyaa couldn't be read, or the disk or the books folder refused
)

// PastScanStatus is GET /books/past-scan's answer: the running or the last past scan since start.
type PastScanStatus struct {
	Running    bool             `json:"running"`
	Request    *PastScanRequest `json:"request,omitempty"`
	StartedAt  *time.Time       `json:"started_at,omitempty"`
	FinishedAt *time.Time       `json:"finished_at,omitempty"`
	// End is how it ended (PastScanEnd*), "" while it runs; Error says what failed.
	End   string `json:"end,omitempty"`
	Error string `json:"error,omitempty"`
	// PagesRead, Judged, Taken and TakenBytes count what it did so far.
	PagesRead  int   `json:"pages_read"`
	Judged     int   `json:"judged"`
	Taken      int   `json:"taken"`
	TakenBytes int64 `json:"taken_bytes"`
	// Releases are the releases taken and those that failed, in order, then the latest skipped
	// ones (pastScanKeepSkipped); Skipped counts every skip by its reason.
	Releases []files.BookScanRelease `json:"releases"`
	Skipped  map[string]int          `json:"skipped"`
}

var (
	pastScanMu     sync.Mutex
	pastScanState  PastScanStatus
	pastScanCancel context.CancelFunc
)

// GetPastScan is the running or last past scan, for GET /books/past-scan and `books past-scan`.
func GetPastScan() PastScanStatus {
	pastScanMu.Lock()
	defer pastScanMu.Unlock()
	st := pastScanState
	st.Releases = slices.Clone(st.Releases)
	if st.Releases == nil {
		st.Releases = []files.BookScanRelease{}
	}
	followedReleases(st.Releases)
	st.Skipped = make(map[string]int, len(pastScanState.Skipped))
	for k, v := range pastScanState.Skipped {
		st.Skipped[k] = v
	}
	if st.Request != nil {
		req := *st.Request
		st.Request = &req
	}
	return st
}

// StartPastScan starts a past scan in the background with the request's defaults filled in.
// Refused with ErrBooksOff (books and hand downloads both off), ErrNoBooksFolder, ErrPastScanRunning
// or ErrPastScanRequest.
func StartPastScan(configs *files.Config, backend torrents.TorrentBackend, req PastScanRequest) (PastScanRequest, error) {
	if !handDownloadsAllowed(configs) {
		return req, ErrBooksOff
	}
	if bookDownloadStore.Load() == nil || backend == nil {
		return req, ErrNoBookDownloads
	}
	if err := scanFoldersAway(configs); err != nil {
		return req, err
	}
	req.Query = strings.TrimSpace(req.Query)
	switch {
	case req.Pages < 0 || req.Pages > nyaa.LiteratureMaxPages:
		return req, fmt.Errorf("%w: pages must be 1 to %d", ErrPastScanRequest, nyaa.LiteratureMaxPages)
	case req.MinSeeders < 0:
		return req, fmt.Errorf("%w: min_seeders must be 0 or more", ErrPastScanRequest)
	case req.MaxGB < 0:
		return req, fmt.Errorf("%w: max_gb must be 0 or more", ErrPastScanRequest)
	}
	if req.Pages == 0 {
		req.Pages = pastScanDefaultPages
	}
	if req.MinSeeders == 0 {
		req.MinSeeders = max(configs.MinSeeders, 1)
	}
	if req.MaxGB == 0 {
		req.MaxGB = pastScanDefaultGB
	}
	pastScanMu.Lock()
	if pastScanState.Running {
		pastScanMu.Unlock()
		return req, ErrPastScanRunning
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	asked := req
	pastScanState = PastScanStatus{Running: true, Request: &asked, StartedAt: &now, Skipped: map[string]int{}}
	pastScanCancel = cancel
	pastScanMu.Unlock()
	go func() {
		defer cancel()
		end, err := runPastScan(ctx, configs, backend, req)
		finishPastScan(end, err)
	}()
	logger.Logger.Info().Str("query", req.Query).Int("pages", req.Pages).Int("min_seeders", req.MinSeeders).
		Float64("max_gb", req.MaxGB).Msg("Past book scan started")
	return req, nil
}

// StopPastScan stops a running past scan after the release it is on; false when none runs.
func StopPastScan() bool {
	pastScanMu.Lock()
	defer pastScanMu.Unlock()
	if !pastScanState.Running || pastScanCancel == nil {
		return false
	}
	pastScanCancel()
	return true
}

// scanFoldersAway is nil when the scans can add what they take: a books folder is there (its drive
// mounted), and so is one for each kind the scans take that has folders set. With one kind's
// folders away its releases would fail while the other kind's went on, and the daily scan's mark
// would move past them: so nothing is judged until they are back (decisions/291, decisions/295). A
// kind with no folder set is no wait: its releases are skipped, saying so.
func scanFoldersAway(configs *files.Config) error {
	there := func(r files.DownloadRoot) bool { return dirExists(r.Path) }
	if !slices.ContainsFunc(configs.BookRoots(), there) {
		return noBooksFolder(configs)
	}
	for _, kind := range configs.BookScanKinds {
		if roots := configs.BookRootsFor(kind); len(roots) > 0 && !slices.ContainsFunc(roots, there) {
			return noBooksFolderFor(configs, kind)
		}
	}
	return nil
}

// runPastScan reads and judges the pages, and says how it ended.
func runPastScan(ctx context.Context, configs *files.Config, backend torrents.TorrentBackend, req PastScanRequest) (string, error) {
	j := newBookJudge(ctx, configs, followedBookStates(), pastScanSearch(ctx), files.BookOriginPastScan)
	j.files = pastScanFiles(ctx)
	budget := int64(req.MaxGB * (1 << 30))
	for page := 1; page <= req.Pages; page++ {
		if ctx.Err() != nil {
			return PastScanEndStopped, nil
		}
		if err := scanFoldersAway(configs); err != nil {
			return PastScanEndError, err
		}
		rows, err := bookLiteraturePage(req.Query, page)
		if err != nil {
			return PastScanEndError, err
		}
		keep := rows
		lastPage := len(rows) == 0
		for i, r := range rows {
			if seeders, _ := strconv.Atoi(r.Seeders); seeders < req.MinSeeders {
				keep, lastPage = rows[:i], true
				break
			}
		}
		items, groups := j.judge(keep)
		if ctx.Err() == nil {
			unlock, ok := holdCheckLock(ctx)
			if ok {
				j.refresh(groups)
				j.take(backend, groups, &budget)
				unlock()
			}
		}
		notePastScanPage(items, int64(req.MaxGB*(1<<30))-budget)
		switch {
		case j.stop != nil:
			return PastScanEndError, j.stop
		case ctx.Err() != nil:
			return PastScanEndStopped, nil
		case budget <= 0:
			return PastScanEndBudget, nil
		case lastPage:
			return PastScanEndFinished, nil
		}
	}
	return PastScanEndPages, nil
}

// pastScanSearch is the AniList search for a long scan: when AniList refuses a search to keep its
// budget, it waits and asks again rather than leaving the release unjudged.
func pastScanSearch(ctx context.Context) func(string) ([]anilist.BookMedia, error) {
	return func(term string) ([]anilist.BookMedia, error) {
		for try := 1; ; try++ {
			found, err := bookScanSearch(term)
			if !errors.Is(err, anilist.ErrBudgetLow) || try >= pastScanBudgetTries {
				return found, err
			}
			if !sleepCtx(ctx, pastScanBudgetWait) {
				return nil, ctx.Err()
			}
		}
	}
}

// pastScanNyaaWait is how long the past scan waits when Nyaa doesn't answer a release's page,
// before asking again (pastScanNyaaTries times at most): a long run meets Nyaa's hiccups, and a
// release shouldn't fail for one (measured 2026-12-19: 7 of 150 pages failed in a row once).
var pastScanNyaaWait = 20 * time.Second

const pastScanNyaaTries = 3

// pastScanFiles reads a release's file list, waiting out Nyaa when it doesn't answer.
func pastScanFiles(ctx context.Context) func(int) ([]nyaa.TorrentFile, error) {
	return func(id int) ([]nyaa.TorrentFile, error) {
		for try := 1; ; try++ {
			list, err := bookFileList(id)
			if !errors.Is(err, nyaa.ErrNyaaUnavailable) || try >= pastScanNyaaTries {
				return list, err
			}
			if !sleepCtx(ctx, pastScanNyaaWait) {
				return nil, ctx.Err()
			}
		}
	}
}

// notePastScanPage adds a page's verdicts to the status, and the bytes spent so far (the taken
// files' size, as the budget counts them). A release left without one (the scan was stopped before
// its title's adds) isn't counted.
func notePastScanPage(items []*scanItem, spent int64) {
	pastScanMu.Lock()
	defer pastScanMu.Unlock()
	st := &pastScanState
	st.PagesRead++
	st.TakenBytes = spent
	var skipped []files.BookScanRelease
	for _, r := range st.Releases {
		if r.Verdict == files.BookScanSkipped {
			skipped = append(skipped, r)
		}
	}
	kept := slices.DeleteFunc(st.Releases, func(r files.BookScanRelease) bool { return r.Verdict == files.BookScanSkipped })
	for _, it := range items {
		switch it.out.Verdict {
		case files.BookScanTaken:
			st.Taken++
			kept = append(kept, it.out)
		case files.BookScanFailed:
			kept = append(kept, it.out)
		case files.BookScanSkipped:
			st.Skipped[it.out.Reason]++
			skipped = append(skipped, it.out)
		default:
			continue
		}
		st.Judged++
	}
	if len(skipped) > pastScanKeepSkipped {
		skipped = skipped[len(skipped)-pastScanKeepSkipped:]
	}
	st.Releases = append(kept, skipped...)
}

func finishPastScan(end string, err error) {
	pastScanMu.Lock()
	defer pastScanMu.Unlock()
	now := time.Now()
	st := &pastScanState
	st.Running, st.FinishedAt, st.End = false, &now, end
	if err != nil {
		st.Error = err.Error()
	}
	pastScanCancel = nil
	logger.Logger.Info().Str("end", end).Int("pages", st.PagesRead).Int("judged", st.Judged).Int("taken", st.Taken).
		Int64("bytes", st.TakenBytes).Err(err).Msg("Past book scan ended")
}
