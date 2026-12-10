package daemon

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// The search queue (decisions/191): the online per-anime search, held back to a budget per period
// and run by its own worker, one anime every period/budget, never inside a check. A check matches
// the stored sweeps offline (sweep.go) and puts in the queue the anime they left an episode missing
// for, search_queue_after_hours after it aired, and the anime it hadn't seen. A found release
// downloads at once: the queue holds back searches, never downloads. Not the download queues
// (queues.go), which the user makes and which order and rank the searches.

// searchQueueStore is the search_queue table, set once at start (SetSearchQueueStore). Unset (tests,
// debug): a check queues nothing and no worker searches.
var searchQueueStore atomic.Pointer[files.SearchQueueStore]

// SetSearchQueueStore is called once by the daemon's main.
func SetSearchQueueStore(s *files.SearchQueueStore) { searchQueueStore.Store(s) }

// SearchQueueAvailable reports a daemon with the sweep and the search queue: an anime added in
// the app then follows the queue unless the user asks for "Download now".
func SearchQueueAvailable() bool { return searchQueueStore.Load() != nil && sweepStore.Load() != nil }

// What an aired episode the app hasn't downloaded is waiting for, on the anime page next to Get now
// (decisions/209).
const (
	// WaitingSweep: the next sweep, which the check after it matches.
	WaitingSweep = "sweep"
	// WaitingQueue: the search queue's online search for the anime.
	WaitingQueue = "queue"
)

// QueuedEpisodes is the episodes the search queue holds for the anime, as the last check saw them;
// nil when it isn't queued or there is no queue.
func QueuedEpisodes(mediaID int) []int {
	s := searchQueueStore.Load()
	if s == nil {
		return nil
	}
	st, err := s.Load()
	if err != nil {
		return nil
	}
	for _, e := range st.Entries {
		if e.MediaID == mediaID && e.Reason != files.SearchReasonOPED {
			return e.Episodes
		}
	}
	return nil
}

// FollowedByCheck reports an anime the last check followed: on a list status the app downloads,
// not blacklisted. Only its episodes wait for the sweep (decisions/209); before the first check
// since the start, none does.
func FollowedByCheck(mediaID int) bool {
	_, ok := snapshotOf(mediaID)
	return ok
}

// queueSnapshots is the last check's list entry of each anime, by media id: the worker searches
// with it (title, episodes, progress) and runs only for anime a check has seen since the start.
var queueSnapshots struct {
	sync.Mutex
	byID map[int]anilist.MediaList
}

// RememberCheckedAnimes keeps the check's list entries (the anime it follows). The check calls it;
// it is exported for the API tests of what waits for the sweep (decisions/209).
func RememberCheckedAnimes(animes []anilist.MediaList) {
	queueSnapshots.Lock()
	defer queueSnapshots.Unlock()
	queueSnapshots.byID = make(map[int]anilist.MediaList, len(animes))
	for _, a := range animes {
		queueSnapshots.byID[a.Media.Id] = a
	}
}

func snapshotOf(id int) (anilist.MediaList, bool) {
	queueSnapshots.Lock()
	defer queueSnapshots.Unlock()
	a, ok := queueSnapshots.byID[id]
	return a, ok
}

// knownAnimes is the media ids a check has seen, read at the check's start: one that isn't gets its
// local look in every stored sweep (decisions/194). nil when there's no store: nothing is new. The
// second map is the anime still waiting for their first online search: until it runs, their old
// episodes stay out of the checks' offline matches too (decisions/194).
func knownAnimes() (known, awaitingFirst map[int]bool) {
	s := searchQueueStore.Load()
	if s == nil {
		return nil, nil
	}
	st, err := s.Load()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the search queue; no anime gets a new anime's local look this check")
		return nil, nil
	}
	known = make(map[int]bool, len(st.Known))
	for _, id := range st.Known {
		known[id] = true
	}
	awaitingFirst = map[int]bool{}
	for _, e := range st.Entries {
		if e.Reason == files.SearchReasonNew && e.LastSearchAt.IsZero() {
			awaitingFirst[e.MediaID] = true
		}
	}
	return known, awaitingFirst
}

// queueObservation is what a check saw of one anime: the episodes still missing after matching
// the sweeps.
type queueObservation struct {
	anime   anilist.MediaList
	missing []int
	isNew   bool
}

// eligibleEpisodes is the missing episodes that may join the queue at now: aired at least after
// ago, or with no airing date (AniList keeps none for old episodes).
func eligibleEpisodes(anime anilist.MediaList, missing []int, after time.Duration, now time.Time) []int {
	airedAt := map[int]int64{}
	for _, n := range anilist.EpisodeList(anime, 1) {
		airedAt[n.Episode] = n.AiringAt
	}
	var out []int
	for _, ep := range missing {
		at := airedAt[ep]
		if at == 0 || now.Sub(time.Unix(at, 0)) >= after {
			out = append(out, ep)
		}
	}
	return out
}

// observeQueue applies a check's observations to the queue. complete is a check that saw every
// anime it tracks: the entries of anime it no longer tracks leave. An anime the check saw nothing
// missing for leaves too; one with an eligible missing episode joins, or keeps its place, its wait
// and its misses.
func observeQueue(configs *files.Config, observed []queueObservation, complete bool, now time.Time) {
	s := searchQueueStore.Load()
	if s == nil {
		return
	}
	after := time.Duration(configs.SearchQueueAfterHours) * time.Hour
	_, err := s.Update(func(st *files.SearchQueueState) {
		// The OP/ED entries are observeOPED's (decisions/211), the book entries observeBooks'
		// (decisions/232).
		byID := map[int]int{}
		for i, e := range st.Entries {
			if e.Reason != files.SearchReasonOPED && e.Reason != files.SearchReasonBook {
				byID[e.MediaID] = i
			}
		}
		known := map[int]bool{}
		for _, id := range st.Known {
			known[id] = true
		}
		seen := map[int]bool{}
		drop := map[int]bool{}
		for _, o := range observed {
			id := o.anime.Media.Id
			seen[id] = true
			known[id] = true
			i, queued := byID[id]
			// A new anime waits for its first search with every missing episode, the ones that aired
			// less than a day ago included: the local look was all it had.
			eps := o.missing
			reason := files.SearchReasonNew
			waitingFirst := queued && st.Entries[i].Reason == files.SearchReasonNew && st.Entries[i].LastSearchAt.IsZero()
			if !o.isNew && !waitingFirst {
				eps = eligibleEpisodes(o.anime, o.missing, after, now)
				reason = files.SearchReasonMissing
			}
			switch {
			case len(eps) == 0 && queued:
				drop[id] = true
			case len(eps) == 0:
			case queued:
				st.Entries[i].Episodes = eps
				st.Entries[i].Name = getAnimeTitleSafe(o.anime)
			default:
				st.Entries = append(st.Entries, files.SearchQueueEntry{
					MediaID: id, Name: getAnimeTitleSafe(o.anime), JoinedAt: now, Reason: reason, Episodes: eps,
				})
			}
		}
		st.Entries = slices.DeleteFunc(st.Entries, func(e files.SearchQueueEntry) bool {
			if e.Reason == files.SearchReasonBook {
				return false
			}
			return (drop[e.MediaID] && e.Reason != files.SearchReasonOPED) || (complete && !seen[e.MediaID])
		})
		st.Known = st.Known[:0]
		for id := range known {
			st.Known = append(st.Known, id)
		}
		slices.Sort(st.Known)
	})
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to save the search queue")
		return
	}
	WakeSearchQueue()
}

// DropFromSearchQueue takes an anime out of the search queue: it was blacklisted or removed, and
// the worker searches from the last check's snapshot, which still has it until the next check
// (decisions/155: a blacklisted anime is never searched).
func DropFromSearchQueue(id int) {
	s := searchQueueStore.Load()
	if s == nil {
		return
	}
	if _, err := s.Update(func(st *files.SearchQueueState) {
		st.Entries = slices.DeleteFunc(st.Entries, func(e files.SearchQueueEntry) bool { return e.MediaID == id })
	}); err != nil {
		logger.Logger.Warn().Err(err).Int("media_id", id).Msg("Failed to take an anime out of the search queue")
	}
	queueSnapshots.Lock()
	delete(queueSnapshots.byID, id)
	queueSnapshots.Unlock()
}

// queueMissWait is the wait after the n-th search in a row that left an episode missing: 1 h,
// doubling to 24 h, decisions/100's numbers.
func queueMissWait(n int) time.Duration {
	if n <= 0 {
		return 0
	}
	if n > 5 {
		return missMaxWait
	}
	return min(missFirstWait<<(n-1), missMaxWait)
}

// openShare is the share of a week's minutes the windows leave open, 1 with no window.
func openShare(configs *files.Config, ref time.Time) float64 {
	if len(configs.SearchQueueWindows) == 0 {
		return 1
	}
	y, m, d := ref.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, ref.Location())
	open := 0
	const week = 7 * 24 * 60
	for i := range week {
		if configs.SearchOpen(start.Add(time.Duration(i) * time.Minute)) {
			open++
		}
	}
	return float64(open) / week
}

// searchSpacing is the gap between two searches: the period's open time over the budget, so the
// budget spreads evenly over the hours the windows leave open (about 7 minutes for 200 a day).
func searchSpacing(configs *files.Config, now time.Time) time.Duration {
	budget := max(configs.SearchQueueBudget, 1)
	open := time.Duration(float64(files.PeriodLength(configs.SearchQueuePeriod)) * openShare(configs, now))
	return max(open/time.Duration(budget), time.Second)
}

// usedInPeriod is the searches run in now's period.
func usedInPeriod(configs *files.Config, st files.SearchQueueState, now time.Time) int {
	if !st.PeriodStart.Equal(files.PeriodStart(configs.SearchQueuePeriod, now)) {
		return 0
	}
	return st.Used
}

// nextSearchSlot is the earliest time the next search may run: the spacing after the last search,
// the next period once the budget is spent, and inside a window.
func nextSearchSlot(configs *files.Config, st files.SearchQueueState, now time.Time) time.Time {
	slot := now
	if !st.LastSearchAt.IsZero() {
		slot = later(slot, st.LastSearchAt.Add(searchSpacing(configs, now)))
	}
	if usedInPeriod(configs, st, slot) >= configs.SearchQueueBudget {
		slot = later(slot, files.NextPeriodStart(configs.SearchQueuePeriod, slot))
	}
	return nextOpen(configs, slot)
}

// nextOpen is the first minute at or after t a window holds; t when none is set. Bounded to a
// week and a day: past that no window ever opens.
func nextOpen(configs *files.Config, t time.Time) time.Time {
	if configs.SearchOpen(t) {
		return t
	}
	start := t.Truncate(time.Minute)
	for i := 1; i <= 8*24*60; i++ {
		c := start.Add(time.Duration(i) * time.Minute)
		if configs.SearchOpen(c) {
			return c
		}
	}
	return t
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// dueEntry is the entry to search next among those whose wait is over and that a check has seen
// since the start: the first download queue's first (the download queues search in their order,
// decisions/164), oldest first within one, every OP/ED entry after every episode search
// (decisions/211); and the earliest wait among the others (zero when none waits).
func dueEntry(st files.SearchQueueState, queues []files.DownloadQueue, now time.Time) (*files.SearchQueueEntry, time.Time) {
	entries := slices.Clone(st.Entries)
	pos := func(id int) int { p, _ := files.QueueOf(queues, id); return p }
	// The anime entries first, then the book titles' (decisions/232), then the OP/ED ones.
	rank := func(e files.SearchQueueEntry) int {
		switch e.Reason {
		case files.SearchReasonBook:
			return 1
		case files.SearchReasonOPED:
			return 2
		}
		return 0
	}
	followedBooks, _ := FollowedBookIDs()
	slices.SortStableFunc(entries, func(a, b files.SearchQueueEntry) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		if pa, pb := pos(a.MediaID), pos(b.MediaID); pa != pb {
			return pa - pb
		}
		return a.JoinedAt.Compare(b.JoinedAt)
	})
	var soonest time.Time
	for i := range entries {
		e := entries[i]
		if e.Reason == files.SearchReasonBook {
			if !followedBooks[e.MediaID] {
				continue
			}
		} else if _, ok := snapshotOf(e.MediaID); !ok {
			continue
		}
		if e.RetryAt.After(now) {
			if soonest.IsZero() || e.RetryAt.Before(soonest) {
				soonest = e.RetryAt
			}
			continue
		}
		return &e, time.Time{}
	}
	return nil, soonest
}

// SearchQueueStatus is GET /search-queue's answer.
type SearchQueueStatus struct {
	Budget     int    `json:"budget"`
	Period     string `json:"period"`
	Used       int    `json:"used"`
	BudgetLeft int    `json:"budget_left"`
	// Spacing is the gap between two searches, in seconds.
	Spacing int `json:"spacing_seconds"`
	// NextSearchAt is when the worker may search next; nil with the queue empty or the loop stopped.
	NextSearchAt *time.Time `json:"next_search_at"`
	// Open is whether a window holds now.
	Open         bool                     `json:"open"`
	Running      bool                     `json:"running"`
	LastSearchAt *time.Time               `json:"last_search_at"`
	Entries      []files.SearchQueueEntry `json:"entries"`
}

// checkRefusedDuringSearch is set by a check that found verificationMu held by a queued search.
var checkRefusedDuringSearch atomic.Bool

// queueSearchHolding is set while a queued search (or a user's download action, decisions/243)
// holds verificationMu: a check refused then is kicked again when the search lets go. Not while the
// search only waits behind a running check: a
// check refused because of that check is the running check's to kick (checkRefusedDuringCheck,
// releaseVerification, decisions/067).
var queueSearchHolding atomic.Bool

// queueSearchHoldsLock reports a queued search holding verificationMu.
func queueSearchHoldsLock() bool { return queueSearchHolding.Load() }

var (
	queueStatusMu  sync.Mutex
	queueRunning   bool
	queueNextAt    time.Time
	queueSearching bool
)

// GetSearchQueueStatus is the queue's state for the Status page and `search-queue`.
func GetSearchQueueStatus(configs *files.Config, now time.Time) SearchQueueStatus {
	st := files.SearchQueueState{}
	if s := searchQueueStore.Load(); s != nil {
		st, _ = s.Load()
	}
	used := usedInPeriod(configs, st, now)
	out := SearchQueueStatus{
		Budget: configs.SearchQueueBudget, Period: configs.SearchQueuePeriod, Used: used,
		BudgetLeft: max(configs.SearchQueueBudget-used, 0),
		Spacing:    int(searchSpacing(configs, now).Seconds()),
		Open:       configs.SearchOpen(now),
		Entries:    st.Entries,
	}
	if out.Entries == nil {
		out.Entries = []files.SearchQueueEntry{}
	}
	slices.SortStableFunc(out.Entries, func(a, b files.SearchQueueEntry) int { return a.JoinedAt.Compare(b.JoinedAt) })
	if !st.LastSearchAt.IsZero() {
		t := st.LastSearchAt
		out.LastSearchAt = &t
	}
	queueStatusMu.Lock()
	out.Running = queueSearching
	if queueRunning && !queueNextAt.IsZero() && len(st.Entries) > 0 {
		t := queueNextAt
		out.NextSearchAt = &t
	}
	queueStatusMu.Unlock()
	return out
}

// queueWake makes the worker look again: the queue or the config changed.
var queueWake = make(chan struct{}, 1)

// WakeSearchQueue is called after the queue or the config changed.
func WakeSearchQueue() {
	select {
	case queueWake <- struct{}{}:
	default:
	}
}

// runSearchQueueWorker searches the queue's anime one at a time, on the budget's spacing and inside
// the windows. It ends with ctx.
func runSearchQueueWorker(ctx context.Context, p StartLoopPayload) {
	queueStatusMu.Lock()
	queueRunning = true
	queueStatusMu.Unlock()
	defer func() {
		queueStatusMu.Lock()
		queueRunning, queueNextAt = false, time.Time{}
		queueStatusMu.Unlock()
	}()
	for {
		wait := searchQueueStep(ctx, p, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-queueWake:
		}
	}
}

// searchQueueStep runs the next search when one is due and returns how long to wait before the
// next look.
func searchQueueStep(ctx context.Context, p StartLoopPayload, now time.Time) time.Duration {
	const idle = time.Minute
	s := searchQueueStore.Load()
	if s == nil {
		return time.Hour
	}
	configs, err := p.FileManager.LoadConfigs()
	if err != nil {
		return idle
	}
	st, err := s.Load()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the search queue")
		return idle
	}
	// A library the check stops on holds back what would add into it: the found files' adoptions and
	// the anime and OP/ED searches. They wait where they are, charged nothing, and run once it is
	// back; the book entries go to the books folders and still run (decisions/284).
	libraryErr := LibraryReady(configs, p.Backend)
	noteQueueLibrary(libraryErr)
	// The found files' work that costs no search: a torrent the user named, the stored sweeps, the
	// candidates of a search already made (decisions/215).
	if libraryErr == nil && foundStep(ctx, p, configs, false) {
		return time.Second
	}
	slot := nextSearchSlot(configs, st, now)
	queueStatusMu.Lock()
	queueNextAt = slot
	queueStatusMu.Unlock()
	if slot.After(now) {
		return min(slot.Sub(now), time.Hour)
	}
	// The book entries are the shared queue's with books on and book_search_queue (decisions/232).
	if !configs.BooksEnabled || !configs.BookSearchQueue {
		st.Entries = slices.DeleteFunc(slices.Clone(st.Entries), func(e files.SearchQueueEntry) bool { return e.Reason == files.SearchReasonBook })
	}
	if libraryErr != nil {
		st.Entries = slices.DeleteFunc(slices.Clone(st.Entries), func(e files.SearchQueueEntry) bool { return e.Reason != files.SearchReasonBook })
	}
	entry, soonest := dueEntry(st, loadQueues(), now)
	if entry == nil {
		// No episode's search is due: the slot is the found files' (decisions/215).
		if libraryErr == nil && foundStep(ctx, p, configs, true) {
			return time.Second
		}
		if !soonest.IsZero() {
			queueStatusMu.Lock()
			queueNextAt = later(slot, soonest)
			queueStatusMu.Unlock()
			wait := min(max(soonest.Sub(now), time.Second), time.Hour)
			if libraryErr != nil {
				// The entries held back run once a look finds the library again.
				wait = min(wait, idle)
			}
			return wait
		}
		return idle
	}
	runQueuedSearch(ctx, p, configs, *entry)
	// The library went between the look above and the search (it may have waited for a check): the
	// entry was left due on purpose, and the worker looks again soon (decisions/284).
	if entry.Reason != files.SearchReasonBook && queueHeldForLibrary.Load() {
		return idle
	}
	// An entry still due right after its search was never rescheduled: the queue's save failed (a
	// full disk). Looking again a second later would run the same whole search back to back.
	if stillDue(s, *entry, time.Now()) {
		logger.Logger.Warn().Str("anime", entry.Name).Dur("retry_in", queueErrorWait).
			Msg("Search queue: the search's result couldn't be saved; the queue waits before the next search")
		return queueErrorWait
	}
	return time.Second
}

// stillDue reports whether the queue still holds entry due at now, or can't be read.
func stillDue(s *files.SearchQueueStore, entry files.SearchQueueEntry, now time.Time) bool {
	st, err := s.Load()
	if err != nil {
		return true
	}
	return slices.ContainsFunc(st.Entries, func(e files.SearchQueueEntry) bool {
		return e.MediaID == entry.MediaID && e.Reason == entry.Reason && !e.RetryAt.After(now)
	})
}

// runQueuedSearch is one search of the queue: the anime's whole online search and download, as a
// check did before the sweep, under verificationMu so it never overlaps a check. It counts against
// the budget whatever it finds.
func runQueuedSearch(ctx context.Context, p StartLoopPayload, configs *files.Config, entry files.SearchQueueEntry) {
	if entry.Reason == files.SearchReasonBook {
		runQueuedBookSearch(ctx, p, configs, entry, true)
		return
	}
	anime, ok := snapshotOf(entry.MediaID)
	if !ok {
		return
	}
	// Blacklisted since the check that queued it: never searched (decisions/155).
	if blacklistedAnimes(p.FileManager)[entry.MediaID] {
		DropFromSearchQueue(entry.MediaID)
		return
	}
	unlock, ok := holdCheckLock(ctx)
	if !ok {
		return
	}
	defer unlock()
	queueStatusMu.Lock()
	queueSearching = true
	queueStatusMu.Unlock()
	defer func() {
		queueStatusMu.Lock()
		queueSearching = false
		queueStatusMu.Unlock()
	}()

	if entry.Reason == files.SearchReasonOPED {
		runQueuedOPEDSearch(p, configs, anime, entry)
		return
	}
	logger.Logger.Info().Str("anime", entry.Name).Ints("episodes", entry.Episodes).Msg("Search queue: searching Nyaa")
	missing, err := searchOneAnime(p.FileManager, p.Backend, p.State, configs, anime)
	if heldForLibrary(err) {
		return
	}
	if err != nil {
		logger.Logger.Warn().Err(err).Str("anime", entry.Name).Dur("retry_in", queueErrorWait).
			Msg("Search queue: the search could not run; it waits and the next anime goes first")
	}
	s := searchQueueStore.Load()
	if s == nil {
		return
	}
	if _, saveErr := s.Update(func(st *files.SearchQueueState) {
		applySearchResult(st, configs, entry.MediaID, anime, missing, err, time.Now())
	}); saveErr != nil {
		logger.Logger.Warn().Err(saveErr).Msg("Failed to save the search queue")
	}
}

// HoldCheckLock is holdCheckLock for the API's own download actions (Download, Redownload, Replace,
// the batch redownload): they wait for a running check, whose final save would otherwise point the
// episode at the check's own torrent and orphan theirs (decisions/243).
func HoldCheckLock(ctx context.Context) (unlock func(), ok bool) { return holdCheckLock(ctx) }

// holdCheckLock takes verificationMu for the search queue's worker and the user's download actions
// (decisions/243), waiting for a running check; false when ctx ended first. unlock runs a check
// refused meanwhile.
func holdCheckLock(ctx context.Context) (unlock func(), ok bool) {
	for !verificationMu.TryLock() {
		// A second: a user's click waits little past the check's end.
		if !sleepCtx(ctx, time.Second) {
			return nil, false
		}
	}
	// Only the refusals from here on are this holder's to answer for.
	checkRefusedDuringSearch.Store(false)
	queueSearchHolding.Store(true)
	return func() {
		verificationMu.Unlock()
		// A check refused while the worker held the lock (a sweep's kick, an add's local look)
		// runs now instead of a whole check_interval later (decisions/067). The flag goes off after
		// the swap, so a check refused right before the unlock still sees it on.
		if checkRefusedDuringSearch.Swap(false) {
			KickCheck()
		}
		queueSearchHolding.Store(false)
	}, true
}

// queueErrorWait is how long an entry whose search could not run (qBittorrent down, episodes.json
// unreadable) waits before its next try. Nothing reached Nyaa, so it costs no budget, and the wait
// keeps it from taking every slot while the others wait behind it (decisions/191).
const queueErrorWait = 30 * time.Minute

// applySearchResult writes one queued search into the queue's state. A search that ran counts
// against the budget and sets the spacing; the episodes it was for that are still missing keep the
// entry, with the next wait, and finding any of them resets the backoff. One that couldn't run
// (err) counts nothing and waits queueErrorWait.
//
// missing is every episode still missing after the search, those that aired too recently to be
// queued included: only the eligible ones (search_queue_after_hours) are the queue's, the others
// the next sweep's.
func applySearchResult(st *files.SearchQueueState, configs *files.Config, id int, anime anilist.MediaList, missing []int, err error, done time.Time) {
	i := slices.IndexFunc(st.Entries, func(e files.SearchQueueEntry) bool {
		return e.MediaID == id && e.Reason != files.SearchReasonOPED
	})
	if err != nil {
		if i >= 0 {
			st.Entries[i].RetryAt = done.Add(queueErrorWait)
		}
		return
	}
	spendSearchSlot(st, configs, done)
	if i < 0 {
		return
	}
	e := &st.Entries[i]
	still := eligibleEpisodes(anime, missing, time.Duration(configs.SearchQueueAfterHours)*time.Hour, done)
	if len(still) == 0 {
		st.Entries = slices.Delete(st.Entries, i, i+1)
		return
	}
	// Something found resets the backoff: the next search waits the first wait again.
	if slices.ContainsFunc(e.Episodes, func(ep int) bool { return !slices.Contains(missing, ep) }) {
		e.Misses = 0
	}
	e.LastSearchAt = done
	e.Episodes = still
	e.Misses++
	e.RetryAt = done.Add(queueMissWait(e.Misses))
}

// spendSearchSlot counts one search that ran at done against the budget and the spacing: the
// queue's own, or the found files' (decisions/215).
func spendSearchSlot(st *files.SearchQueueState, configs *files.Config, done time.Time) {
	period := files.PeriodStart(configs.SearchQueuePeriod, done)
	if !st.PeriodStart.Equal(period) {
		st.PeriodStart, st.Used = period, 0
	}
	st.Used++
	st.LastSearchAt = done
}

// searchOneAnime searches one anime online and downloads what it finds, the way a check did before
// the sweep, and returns the episodes still missing. Like DownloadStandaloneAnime it writes only
// the new records and the held releases: deleting anything is the check's (handleSavedEpisodes
// compares every saved episode against the episodes it checked).
func searchOneAnime(fm FileManagerInterface, backend torrents.TorrentBackend, state *State, configs *files.Config, anime anilist.MediaList) ([]int, error) {
	if backend == nil {
		return nil, fmt.Errorf("%w: not initialized", errCauseTorrent)
	}
	if err := readyToAdd(configs, backend); err != nil {
		return nil, err
	}
	// Listed BEFORE the saved episodes are read, as the check does (AnimeVerification): a torrent
	// released in between (disable_seeding) is in this list or flagged in the records read after.
	torrentsNow := backend.List()
	saved, err := fm.LoadSavedEpisodes()
	if err != nil {
		return nil, err
	}
	blocked, err := fm.LoadBlockedEpisodes()
	if err != nil {
		blocked = nil
	}
	blockedMap := make(map[files.EpisodeKey]bool, len(blocked))
	for _, k := range blocked {
		blockedMap[k] = true
	}
	id := anime.Media.Id
	seriesIndex := resolveSeriesIndex([]int{id}, saved)
	all, _ := fm.LoadAllAnimeSettings()
	settings := all[id]
	searcher := animeSearcher(configs, anime, settings.MatchAliases(configs.TypedAliases)...)
	var owned shokoOwned
	if state != nil {
		owned = shokoOwned{episodes: state.Shoko().OwnedFor(configs, anime, settings), trackInPacks: configs.KeepsShokoPackEpisodes(settings)}
	}
	disk := newDiskBudget(torrentsNow, saved).withRoots(configs, backend, all)
	result := processAnimeEpisodes(animeConfig(configs, id), backend, anime, torrentsNow, saved, seriesIndex, blockedMap, searcher, disk, owned)
	saveEpisodesToFile(fm, result.newEpisodes)
	syncHeld(configs, result)
	return result.missing, nil
}
