package daemon

import (
	"context"
	"errors"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/notifications"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
)

// animeProcessResult holds the per-anime outputs from processAnimeEpisodes.
type animeProcessResult struct {
	newEpisodes     []files.EpisodeStruct
	checkedEpisodes []files.EpisodeKey
	keysToDelete    []files.EpisodeKey
	// issues are the reasons this anime stopped downloading something. It comes through the channel
	// that already exists on purpose: a *passReport shared between the maxConcurrentAnimes goroutines
	// would need a mutex, and the fan-in already solves that for free.
	issues []Issue
	// animeID, held and missing are this anime's releases held for review and the episodes still
	// missing after the pass: syncHeld writes them, and drops the held releases whose episodes came
	// from elsewhere (decisions/172).
	animeID int
	held    []files.HeldRelease
	missing []int
}

// maxConcurrentAnimes limits simultaneous Nyaa HTTP searches to avoid rate limiting.
const maxConcurrentAnimes = 5

// verificationMu serializes the passes. A pass reads episodes.json ONCE at the start and only
// writes at the end (Phase 3), so two simultaneous passes — the loop's and POST /check's, or two
// /check — see the same stale list and download everything again: that's how an anime already
// covered by a pack got standalone torrents of the same episodes, and the second pass's write
// overwrote the pack's records. A concurrent pass never runs beside it: it is refused, and the
// running pass kicks ONE more check when it lets go (releaseVerification), however many were
// refused. Dropped outright, a trigger that came with new state (an anime just added, decisions/194)
// waited a whole check_interval: the running pass had read the list before the anime existed.
var verificationMu sync.Mutex

// checkRefusedDuringCheck is set by a check refused while another check held verificationMu.
var checkRefusedDuringCheck atomic.Bool

// releaseVerification lets go of verificationMu after a check, and kicks one more check when one
// was refused meanwhile (decisions/067). The kick reaches the loop; with the loop stopped there is
// nothing to kick, as for every KickCheck.
func releaseVerification() {
	verificationMu.Unlock()
	if checkRefusedDuringCheck.Swap(false) {
		KickCheck()
	}
}

// CheckLockBusy reports whether something that writes the records holds verificationMu right now:
// a check, a queued search (the found files' too), a book search or a download action
// (decisions/243). Auto-update waits for all of them, not only for the "checking" status, or its
// restart would cut one short (decisions/282). The probe lets go as a check does, so a check refused
// during it runs anyway (decisions/067).
func CheckLockBusy() bool {
	if !verificationMu.TryLock() {
		return true
	}
	releaseVerification()
	return false
}

func AnimeVerification(ctx context.Context, fileManager FileManagerInterface, state *State, jobQueue *JobQueue, backend torrents.TorrentBackend, librarian files.Librarian) {
	if !verificationMu.TryLock() {
		// Held by a queued search or by another check: whoever holds it kicks one more check when it
		// lets go, so this trigger isn't lost (decisions/067).
		if queueSearchHoldsLock() {
			checkRefusedDuringSearch.Store(true)
		} else {
			checkRefusedDuringCheck.Store(true)
		}
		logger.Logger.Info().Msg("Verification already running; one more check runs when it ends")
		return
	}
	// The refusals before this check are covered by it: it reads the state they came with.
	checkRefusedDuringCheck.Store(false)
	defer releaseVerification()
	passStarted := time.Now()
	// Every line logged until the check ends carries its check_id (decisions/222).
	_, endCheck := logger.BeginCheck()
	defer endCheck()
	logger.Logger.Info().Msg("Verification started")

	// Every pass that ran feeds check_failing — registered before the first abort so all of them
	// count. Not a cancelled one: it clears the error and would read as a recovery.
	var configs *files.Config
	defer func() {
		if ctx.Err() == nil {
			trackCheckFailing(configs, state.GetLastCheckErrorCode(), time.Now())
		}
	}()

	configs, err := fileManager.LoadConfigs()
	if err != nil {
		logger.Logger.Error().Err(err).Stack().Msg("Failed to load configs")
		state.SetLastCheckError(fmt.Errorf("%w: %w", errCauseConfig, err))
		return
	}

	if !isConfigComplete(configs) {
		if !HasDisplay() {
			// Headless (install-system): no browser here, the Config page is opened from another machine.
			logger.Logger.Warn().Str("url", getWebUiURL()).Msg("Missing required configuration: set the library folder on the web UI's Config page")
			state.SetLastCheckError(fmt.Errorf("%w: library folder is missing", errCauseSetup))
			return
		}
		logger.Logger.Warn().Msg("Missing required configuration, opening browser to config page")
		go func() {
			time.Sleep(500 * time.Millisecond)
			webUIURL := getWebUiURL()
			if err := OpenBrowser(webUIURL); err != nil {
				logger.Logger.Warn().Err(err).Msg("Failed to open browser to configuration page")
			}
		}()

		state.SetLastCheckError(fmt.Errorf("%w: library folder is missing", errCauseSetup))
		return
	}

	// qBittorrent writes into the library, so it must be writable. The config save endpoint probes
	// this, but configs written straight into config.json (docker/entrypoint.sh) never went through
	// it; checking here aborts the pass with the same message instead of downloading what can't land.
	// The probe file is written only now and then; in between the system is asked (decisions/225).
	// Only a first run creates a missing library: one on record that is missing is a drive that isn't
	// mounted, and creating it would fill the system disk under the mount point. The check stops
	// before anything connects, clears or downloads, and the user is told once (decisions/276). The
	// same gate stands in front of every other path that adds a torrent (decisions/284).
	// A folder there that isn't the library on record is held the same way, until the user adopts
	// it (decisions/290).
	err = LibraryReady(configs, backend)
	libraryGone := errors.Is(err, files.ErrLibraryMissing)
	notOnRecord := errors.Is(err, torrents.ErrLibraryNotOnRecord)
	trackLibraryGone(configs, libraryGone || notOnRecord, notOnRecord)
	if err != nil {
		msg, cause := "Completed anime path is not writable; skipping verification", errCauseLibraryUnwritable
		switch {
		case libraryGone:
			msg = "Library folder is missing (is its drive mounted?); skipping verification until it is back"
		case notOnRecord:
			msg, cause = "Library folder is not the library on record (its marker is gone); skipping verification until the library is back or adopted", errCauseLibraryNotOnRecord
		}
		logger.Logger.Error().Err(err).
			Str("completed_anime_path", configs.CompletedAnimePath).
			Msg(msg)
		state.SetLastCheckError(fmt.Errorf("%w: %w", cause, err))
		return
	}
	// The incomplete folder's drive unmounted: every new download would stop at its first file, and
	// creating the folder would fill the system disk under the mount point. The pass stops here, and
	// once the folder is back the torrents waiting for it start again (decisions/141).
	if staging := configs.StagingPath(); staging != "" {
		if err := files.CheckIncompleteFolder(staging, configs.CompletedAnimePath); err != nil {
			logger.Logger.Error().Err(err).
				Str("incomplete_path", staging).
				Msg("Incomplete downloads folder is unavailable; skipping verification")
			state.SetLastCheckError(fmt.Errorf("%w: %w", errCauseIncomplete, err))
			return
		}
	}

	// The built-in client's records not retired yet (RetireRain failed at boot): a pass now would read
	// every one of them as a lost download and fetch the whole library again. Before Ensure, whose
	// folder-swap handling would clear their library paths and make the retry drop them instead of
	// releasing them.
	if err := retryRainRetirement(backend); err != nil {
		logger.Logger.Error().Err(err).Msg("Failed to retire the built-in torrent client's records; skipping verification")
		state.SetLastCheckError(fmt.Errorf("%w: %w", errCauseStorage, err))
		return
	}

	if backend == nil {
		logger.Logger.Error().Msg("Torrent backend not initialized; skipping verification")
		state.SetLastCheckError(fmt.Errorf("%w: not initialized", errCauseTorrent))
		return
	}

	// Safety net: main.go and PUT /config already apply these, but a hand-edited config.json never
	// goes through either. Before Ensure, which applies them to qBittorrent.
	backend.SetMaxActiveDownloads(configs.MaxConcurrentDownloads)
	backend.SetUploadDisabled(configs.DisableSeeding)

	// Connect to qBittorrent (again, when the settings or the library changed; a ping otherwise, so
	// a qBittorrent that went away fails the pass instead of the pass reading a stale snapshot).
	if _, err := backend.Ensure(configs.CompletedAnimePath); err != nil {
		logger.Logger.Error().Err(err).Msg("Failed to connect to qBittorrent")
		state.SetLastCheckError(fmt.Errorf("%w: %w", errCauseTorrent, err))
		return
	}
	// Latched only by the user's word (AdoptLibrary: Use as new library, or a settings save with a
	// new library path): the library on record was replaced, so the records pointing into it must
	// go too. A folder that lost its marker never gets here on its own: the gate above holds it, as
	// it holds a missing one (decisions/276, decisions/290).
	if backend.ConsumeRootSwap() {
		refetched := clearLibraryPathsAfterRootSwap(fileManager, configs.CompletedAnimePath, untouchedRoots(configs))
		// A released OP/ED torrent's files were in that library too (decisions/211).
		forgetReleasedOPED(backend)
		// Even with nothing cleared: an empty library that was replaced is still a folder that went,
		// worth knowing about before the redownloads fill it.
		notifications.Notify(configs, notifications.LibraryMissing, libraryMissingItem(configs.CompletedAnimePath, refetched))
	}
	// After Ensure: following a moved folder re-points the torrent in qBittorrent.
	adoptMovedStaging(backend, configs.StagingPath())
	followMovedRoots(configs, backend)
	resumeTorrentsWaitingForStaging(backend)

	// downloadedTorrents is the backend's in-memory snapshot of qBittorrent (cheap, no I/O).
	//
	// Taken BEFORE episodes.json is loaded, and that order matters: releaseTorrent (disable_seeding)
	// flags the record and then removes the torrent. A torrent already gone from this snapshot has
	// its flag on disk, so the later load sees it; the reverse order could read an unflagged record
	// next to a client without its torrent, and the pass would download the episode again.
	downloadedTorrents := backend.List()

	// A torrent at zero peers for hours doesn't come back on its own and holds a
	// max_concurrent_downloads slot indefinitely. Runs before the rest of the pass, but the snapshot
	// above is NOT retaken: whatever was dropped now is searched again on the next pass.
	dropStalledTorrents(downloadedTorrents, backend, fileManager, time.Now())

	// Same abort logic: with the AnimeIDs still in the old format (entry id) nothing on disk matches
	// AniList, and a pass in that state would re-download the whole library.
	if err := MigrateAnimeIDsToMedia(fileManager); err != nil {
		logger.Logger.Error().Err(err).Msg("Failed to migrate anime IDs to AniList media IDs; skipping verification")
		state.SetLastCheckError(fmt.Errorf("%w: %w", errCauseStorage, err))
		return
	}

	// Phase 1: fetch all independent data sources in parallel.
	var (
		anilistResponse *anilist.AniListResponse
		savedEpisodes   []files.EpisodeStruct
		blockedEpisodes []files.EpisodeKey
		// listStatuses[account][mediaId] — each account's list status of the animes on disk; see
		// fetchListStatuses.
		listStatuses map[string]map[int]anilist.MediaListStatus
		// onDisk is onDiskMediaIDs(savedEpisodes) without the blacklisted, computed once for the fetch
		// and the vote.
		onDisk []int

		errAnilist  error
		errEpisodes error
	)

	// Local, cheap read, done before the fan-out because searchAnilist depends on it. A failure here
	// doesn't abort the pass: without the file the daemon just stops covering the standalone animes.
	standaloneIDs, err := fileManager.LoadStandaloneAnimes()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to load standalone animes, continuing with the AniList lists only")
		standaloneIDs = nil
	}

	// The app's blacklist: this pass doesn't look those anime up, search, download or delete them
	// (decisions/155).
	blacklisted := blacklistedAnimes(fileManager)
	standaloneIDs = withoutBlacklistedIDs(standaloneIDs, blacklisted)

	var fetchWg sync.WaitGroup

	fetchWg.Add(1)
	go func() {
		defer fetchWg.Done()
		anilistResponse, errAnilist = searchAnilist(fileManager, configs, standaloneIDs)
	}()

	fetchWg.Add(1)
	go func() {
		defer fetchWg.Done()
		var e error
		savedEpisodes, e = fileManager.LoadSavedEpisodes()
		if e != nil {
			logger.Logger.Error().Err(e).Stack().Msg("Failed to load saved episodes")
			errEpisodes = e
			return
		}
		// Chained here, not in its own goroutine: the question is asked only about the animes on disk,
		// so it needs the file first. Still runs alongside searchAnilist.
		// Without the blacklisted: their list status is never asked, so no status rule deletes them.
		onDisk = withoutBlacklistedIDs(onDiskMediaIDs(savedEpisodes), blacklisted)
		listStatuses = fetchListStatuses(configs, onDisk)
	}()

	fetchWg.Add(1)
	go func() {
		defer fetchWg.Done()
		var e error
		blockedEpisodes, e = fileManager.LoadBlockedEpisodes()
		if e != nil {
			logger.Logger.Warn().Err(e).Msg("Failed to load blocked episodes, continuing without block list")
			blockedEpisodes = []files.EpisodeKey{}
		}
	}()

	fetchWg.Wait()

	if errAnilist != nil {
		state.SetLastCheckError(fmt.Errorf("%w: %w", errCauseAnilist, errAnilist))
		return
	}
	if errEpisodes != nil {
		state.SetLastCheckError(fmt.Errorf("%w: %w", errCauseStorage, errEpisodes))
		return
	}

	// A blacklisted anime's torrent that runs again (one the app had stopped, or one a pass added
	// right after the click) is paused here (decisions/155).
	keepBlacklistedPaused(fileManager, backend, savedEpisodes, blacklisted)

	// Reconciliation (durable safety net): enqueue JobOrganize for any completed torrent
	// whose episodes are not yet in the library. Covers completions missed while the daemon
	// was down and a save-path change. JobOrganize is idempotent, so re-runs are no-ops.
	reconcileLibrary(downloadedTorrents, savedEpisodes, jobQueue, configs.DisableSeeding)
	// The OP/ED torrents have no episode record (decisions/211).
	reconcileOPED(downloadedTorrents, backend, jobQueue, configs.DisableSeeding)
	reconcileBooks(downloadedTorrents, backend, jobQueue, configs.DisableSeeding)
	// A placed torrent with no record at all still gets its final file names.
	reconcileUnfinalized(downloadedTorrents, savedEpisodes, backend, jobQueue)

	blockedMap := make(map[files.EpisodeKey]bool, len(blockedEpisodes))
	for _, k := range blockedEpisodes {
		blockedMap[k] = true
	}

	animes := withoutBlacklistedAnimes(anilistResponse.Data.Page.MediaList, blacklisted)

	// What the user already has in Shoko, by anime: never searched nor downloaded (the Shoko spec).
	animeSettings, _ := fileManager.LoadAllAnimeSettings()
	inShoko := state.Shoko().ForPass(ctx, configs, animes, animeSettings, time.Now())
	// A torrent handed to Shoko whose files Shoko moved can't seed them: it leaves the client, and
	// its records stay (decisions/152).
	releaseMovedByShoko(backend, fileManager, savedEpisodes, inShoko, LibraryAway(configs, backend))
	// The anime set to remove the episodes in Shoko a pack brings: their files are skipped, or
	// deleted once downloaded (decisions/153).
	dropShokoPackFiles(configs, backend, fileManager, state.Shoko(), savedEpisodes, inShoko, animeSettings)

	// Absolute series axis of every anime in the pass AND of every anime_id with an episode on disk:
	// it's what lets the pass recognize that a pack downloaded under another cour already covers the
	// pending episode (coverage.go). A partial failure doesn't abort the pass — without the offset the
	// anime just doesn't adopt anything.
	animeIDs := make([]int, 0, len(animes))
	for _, a := range animes {
		animeIDs = append(animeIDs, a.Media.Id)
	}
	seriesIndex := resolveSeriesIndex(animeIDs, savedEpisodes)

	// Status deletion rule: EVERY account that has the anime must have it in some delete status (not
	// necessarily the same one). The download rule is the opposite — ONE account is enough —, and it's
	// already applied in searchAnilist through the union of the lists.
	customListed, customListsKnown := customListedMedia(configs)
	deletableMedia := withoutCustomListed(deletableMediaIDs(configs, listStatuses, onDisk), customListed, customListsKnown)

	var keysToDelete []files.EpisodeKey

	// One disk budget for the whole pass, shared by the parallel animes: what the queue still has to
	// write counts against the free space, and so does every torrent this pass adds
	// (decisions/101). From the same snapshot, so a torrent dropStalledTorrents just removed
	// still reserves its bytes until the next pass — the safe side.
	// Per download root, with each anime's root override (decisions/154).
	rootSettings, _ := fileManager.LoadAllAnimeSettings()
	disk := newDiskBudget(downloadedTorrents, savedEpisodes).withRoots(configs, backend, rootSettings)

	// Phase 2: process each anime concurrently, bounded by maxConcurrentAnimes, one download queue
	// after the other: a later queue's searches wait for the earlier queues' (decisions/164). Each
	// anime ranks with its queue's own priorities.
	sem := make(chan struct{}, maxConcurrentAnimes)
	resultCh := make(chan animeProcessResult, len(animes))

	var animeWg sync.WaitGroup
	start := time.Now()
	queues := loadQueues()
	// The check matches the stored sweeps, not Nyaa: the online search is the search queue's
	// (decisions/190, decisions/191). Without a sweep store (the tests) it searches online as before.
	offline := sweepStore.Load() != nil
	var rows *checkRows
	if offline {
		rows = newCheckRows(configs, animes, queues, start)
		RememberCheckedAnimes(animes)
	}

outer:
	for _, group := range queueGroups(animes, queues) {
		for _, anime := range group {
			select {
			case <-ctx.Done():
				break outer
			default:
			}

			// anime.Status belongs to ONE arbitrary account (the one that won the dedupe), so it can't
			// decide anything — the AND rule above is what answers.
			if deletableMedia[anime.Media.Id] {
				continue
			}

			_, queue := files.QueueOf(queues, anime.Media.Id)
			animeWg.Add(1)
			go func(a anilist.MediaList, queue files.DownloadQueue) {
				defer animeWg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				select {
				case <-ctx.Done():
					return
				default:
				}

				aliases := animeSettings[a.Media.Id].MatchAliases(configs.TypedAliases)
				searcher := queueSearcherFor(configs, queue, a, aliases...)
				if offline {
					searcher = rows.offlineSearcher(configs, a, queue, aliases)
				}
				// The queue's own size ceilings and seeders floor, when it has some (decisions/197).
				resultCh <- processAnimeEpisodes(queue.Limited(configs), backend, a, downloadedTorrents, savedEpisodes, seriesIndex, blockedMap, searcher, disk, shokoOwned{episodes: inShoko[a.Media.Id], trackInPacks: configs.KeepsShokoPackEpisodes(animeSettings[a.Media.Id])})
			}(anime, queue)
		}
		// The next queue starts searching once this one is done.
		animeWg.Wait()
	}

	animeWg.Wait()
	close(resultCh)
	elapsed := time.Since(start)

	var newEpisodes []files.EpisodeStruct
	var checkedEpisodes []files.EpisodeKey
	var issues []Issue
	byID := make(map[int]anilist.MediaList, len(animes))
	for _, a := range animes {
		byID[a.Media.Id] = a
	}
	var observed []queueObservation
	var opedObserved []opedObservation
	for r := range resultCh {
		newEpisodes = append(newEpisodes, r.newEpisodes...)
		checkedEpisodes = append(checkedEpisodes, r.checkedEpisodes...)
		keysToDelete = append(keysToDelete, r.keysToDelete...)
		issues = append(issues, r.issues...)
		syncHeld(configs, r)
		if a, ok := byID[r.animeID]; ok && offline {
			observed = append(observed, queueObservation{anime: a, missing: r.missing, isNew: rows.isNew(r.animeID)})
			_, queue := files.QueueOf(queues, r.animeID)
			opedObserved = append(opedObserved, opedObservation{anime: a, missing: r.missing, queue: queue, settings: animeSettings[r.animeID]})
		}
	}

	select {
	case <-ctx.Done():
		logger.Logger.Info().Msg("Verification cancelled")
		state.SetLastCheckError(nil)
		return
	default:
	}

	// false when some account's list failed this pass (nothing fresh, nothing cached): its anime
	// are missing from watching, not off the lists (decisions/043).
	listsComplete := passLists.allRecordedSince(listDownload, configuredAccounts(configs), passStarted)

	// What the sweeps left missing joins the search queue; the anime the check no longer tracks
	// leave it, only when it read every list: a failed account's anime are missing from this
	// check, not gone (decisions/043).
	if offline {
		observeQueue(configs, observed, listsComplete && customListsKnown, time.Now())
	}

	// Phase 3: sequential cleanup (file writes must not overlap).
	watching := make(map[int]bool, len(animes))
	for _, a := range animes {
		watching[a.Media.Id] = true
	}

	deleteEpisodesByStatus(configs, deletableMedia, fileManager, backend, librarian, savedEpisodes, newEpisodes, watching)

	handleSavedEpisodes(fileManager, configs, backend, librarian, handleEpisodesData{
		savedEpisodes:   savedEpisodes,
		keysToDelete:    keysToDelete,
		checkedEpisodes: checkedEpisodes,
		newEpisodes:     newEpisodes,
		watching:        watching,
		blacklisted:     blacklisted,
		customListed:    customListed,
		customListsGone: !customListsKnown,
		listsIncomplete: !listsComplete,
	})

	state.SetLastCheck(time.Now())
	state.SetLastCheckError(nil)

	// AFTER SetLastCheckError, never before: it clears the report (see state.go). The cancellation
	// above also calls SetLastCheckError(nil) and returns, so an interrupted pass leaves no report —
	// which is right, it was incomplete.
	// What the stored sweeps didn't have and nothing searched Nyaa for yet is waiting, not "not
	// found" (decisions/210): read against the queue as this check left it.
	var waitingIssues []Issue
	if s := searchQueueStore.Load(); offline && s != nil {
		if st, err := s.Load(); err == nil {
			issues, waitingIssues = splitWaiting(issues, st, byID)
		}
	}
	problems, limits := aggregateIssues(issues)
	waiting, _ := aggregateIssues(waitingIssues)
	state.SetLastCheckReport(CheckReport{
		FinishedAt: time.Now(),
		Problems:   problems,
		Limits:     limits,
		Waiting:    waiting,
	})

	// The alerts about the pass as a whole, from what it just found (daemon/health.go).
	// episodes.json again, not the snapshot from the start of the pass: the library alerts must not
	// report what the pass's own cleanup just deleted.
	afterPass, err := fileManager.LoadSavedEpisodes()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to reload saved episodes; the library alerts use the start-of-pass snapshot")
		afterPass = savedEpisodes
	} else {
		// Only with the reloaded list: the snapshot misses the records this pass just wrote.
		pruneOrphanPlacements(backend, afterPass, time.Now())
		pruneStagingLeftovers(backend, configs.StagingPath(), time.Now())
		// The creditless openings and endings follow their anime: they go when its last episode
		// goes, and a finished anime in the library gets an OP/ED search (decisions/211).
		pruneOPED(backend, afterPass)
		// Only a check that read every list drops an anime it no longer saw: a failed account's
		// anime are missing from this check, not gone (decisions/043), as for observeQueue.
		if offline {
			observeOPED(configs, backend, opedObserved, listsComplete && customListsKnown, afterPass, time.Now())
		}
	}
	alertsAfterPass(configs, passAlerts{problems: problems, waiting: waiting, limits: limits, watching: watching, animes: animes, saved: afterPass,
		listsComplete: listsComplete,
		now:           time.Now(),
	})

	if err := fileManager.DeleteEmptyFolders(configs.CompletedAnimePath); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to delete empty folders")
	}

	avgTime := time.Duration(0)
	if len(checkedEpisodes) > 0 {
		avgTime = elapsed / time.Duration(len(checkedEpisodes))
	}

	logger.Logger.Info().
		Int("animes_checked", len(animes)).
		Int("episodes_checked", len(checkedEpisodes)).
		Int("episodes_downloaded", len(newEpisodes)).
		Dur("total_time", elapsed).
		Dur("avg_time_per_episode", avgTime).
		Msg("Verification completed")
}

// clearLibraryPathsAfterRootSwap wipes the LibraryPaths of every episode after the library was
// swapped. A placed torrent then stops with its files missing until the user picks "Redownload
// missing files" (decisions/139); a record from hardlink mode, before it was removed, has no
// placement and no torrent left, so the pass downloads it again on its own.
//
// This is the documented exception to decisions/029 (never clear LibraryPaths because a file
// is missing from disk). The rule exists so a per-file deletion by the user is not undone on
// the next pass, forever. A root swap is a different event: the whole folder the records
// point into is gone, the daemon is already redownloading its contents, and the detection is
// edge-triggered — Ensure reports the swap once, then rewrites the marker, so this runs a
// single time per swap and can never become the resurrection loop #29 guards against.
//
// The swap is the library's alone: a record whose files all lie in one of the untouched download
// roots (untouchedRoots) keeps its paths and flags, or the pass would search it again while its
// files sit where they were (decisions/154).
//
// Returns how many of the cleared records are from hardlink mode: the episodes that will be
// downloaded again.
func clearLibraryPathsAfterRootSwap(fileManager FileManagerInterface, completedPath string, untouched []string) int {
	saved, err := fileManager.LoadSavedEpisodes()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Root swap: failed to load saved episodes; library records left untouched")
		return 0
	}
	refetched := 0

	var stale []files.EpisodeStruct
	for _, ep := range saved {
		if len(ep.LibraryPaths) == 0 && !ep.TorrentReleased {
			continue
		}
		if inUntouchedRoot(ep.LibraryPaths, untouched, completedPath) {
			continue
		}
		ep.LibraryPaths = nil
		// A released episode lived only in the library that is gone; without clearing the flag the
		// pass would keep treating it as present and never fetch it again.
		ep.TorrentReleased = false
		ep.HandedToShoko = false
		if !ep.DirectLibrary {
			refetched++
		}
		stale = append(stale, ep)
	}
	if len(stale) == 0 {
		return 0
	}

	if err := fileManager.UpsertEpisodes(stale); err != nil {
		logger.Logger.Warn().Err(err).Msg("Root swap: failed to clear the stale library paths")
		return 0
	}
	logger.Logger.Warn().
		Int("episodes", len(stale)).
		Int("count", refetched).
		Str("completed_anime_path", completedPath).
		Msg("Root swap: the library folder is gone, cleared the stale library paths; its torrents stop with their files missing, and the episodes from hardlink mode (count) will be downloaded again")
	return refetched
}

// untouchedRoots are the download roots of both kinds a library swap leaves alone: every one but
// the library and the folders inside it, which moved with it (decisions/154).
func untouchedRoots(configs *files.Config) []string {
	var out []string
	for _, r := range configs.AllRoots() {
		if r.Path == "" || files.UnderFolder(r.Path, configs.CompletedAnimePath) {
			continue
		}
		out = append(out, r.Path)
	}
	return out
}

// inUntouchedRoot reports whether every one of paths lies in one of roots and outside library. No
// paths: no. A root may hold the library (an anime root /data, the library /data/anime): a path in
// the library is the swap's whatever root holds it.
func inUntouchedRoot(paths, roots []string, library string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, p := range paths {
		if files.UnderFolder(p, library) || !slices.ContainsFunc(roots, func(r string) bool { return files.UnderFolder(p, r) }) {
			return false
		}
	}
	return true
}

// libraryMissingItem words the library_missing alert. The files lived in the library itself, and
// their torrents stop instead of downloading again on their own (decisions/139) until the user
// picks "Redownload missing files" (decisions/140). Episodes from hardlink mode, before it was
// removed, have no torrent left and are downloaded again: refetched says how many.
func libraryMissingItem(completedPath string, refetched int) notifications.Episode {
	text := fmt.Sprintf("%s is gone or was replaced. Torrents written straight to it stop and show their files missing; use \"Redownload missing files\" in Downloads to get them back.", completedPath)
	if refetched > 0 {
		text += fmt.Sprintf(" %s from before the app wrote straight to the library will be downloaded again.", plural(refetched, "episode"))
	}
	return notifications.Episode{Text: text}
}

// reconcileLibrary enqueues JobOrganize for completed torrents whose saved episodes have
// not yet been organized into the library (empty LibraryPaths). Enqueue is deduped, so
// repeated passes are cheap.
//
// With disableSeeding, EVERY completed torrent with records goes back: organize releases the
// already-organized ones (releaseTorrent). That is how turning the setting on stops the torrents
// that were seeding before it, and how a release interrupted by a crash finishes.
func reconcileLibrary(downloaded []torrents.TorrentInfo, savedEpisodes []files.EpisodeStruct, jobQueue *JobQueue, disableSeeding bool) {
	if jobQueue == nil {
		return
	}
	byHash := make(map[string][]files.EpisodeStruct)
	for _, ep := range savedEpisodes {
		if ep.EpisodeHash != "" {
			byHash[ep.EpisodeHash] = append(byHash[ep.EpisodeHash], ep)
		}
	}
	for _, t := range downloaded {
		if !t.Completed {
			continue
		}
		eps := byHash[t.Hash]
		if len(eps) == 0 {
			continue // orphan torrent with no episode record; nothing to organize
		}
		needs := disableSeeding
		for _, ep := range eps {
			if len(ep.LibraryPaths) == 0 {
				needs = true
				break
			}
		}
		if needs {
			jobQueue.EnqueueOrganize(t.Hash)
		}
	}
}

// reconcileUnfinalized enqueues JobOrganize for completed placed torrents with no record of any
// kind whose placement is not finalized yet: a standalone pack whose range stayed unknown writes no
// episode record (decisions/084), and reconcileLibrary skips a torrent without one. Organize gives
// its files their final names even so; without this a pack whose organize job ran out of retries
// (or was lost) stayed ".part" forever. OP/ED and book torrents have their own reconcile, and
// nothing is sent while their tables can't be read (finalizableWithoutRecord).
func reconcileUnfinalized(downloaded []torrents.TorrentInfo, savedEpisodes []files.EpisodeStruct, backend torrents.TorrentBackend, jobQueue *JobQueue) {
	if jobQueue == nil || backend == nil {
		return
	}
	recorded := make(map[string]bool, len(savedEpisodes))
	for _, ep := range savedEpisodes {
		if ep.EpisodeHash != "" {
			recorded[ep.EpisodeHash] = true
		}
	}
	for _, t := range downloaded {
		if !t.Completed || recorded[t.Hash] {
			continue
		}
		if p, ok := backend.Placement(t.Hash); ok && !p.Completed && finalizableWithoutRecord(t.Hash) {
			jobQueue.EnqueueOrganize(t.Hash)
		}
	}
}

// finalizableWithoutRecord reports whether a torrent with no episode record is no OP/ED and no book
// torrent either, as far as both tables tell: false while one can't be read. An OP/ED or book
// torrent is organized through its own record, which also marks what it hands to Shoko; finalized
// without it, an unreadable table would leave Shoko's files unmarked for a later removal to delete
// (decisions/211, decisions/231).
func finalizableWithoutRecord(hash string) bool {
	h := strings.ToLower(hash)
	oped, ok := opedReferencedHashes()
	if !ok || oped[h] {
		return false
	}
	books, ok := bookReferencedHashes()
	return ok && !books[h]
}

// onDiskMediaIDs is every anime with an episode on disk that status deletion may touch — the
// manually managed ones never are. Sorted, so the requests built from it are stable.
func onDiskMediaIDs(savedEpisodes []files.EpisodeStruct) []int {
	seen := make(map[int]bool)
	var ids []int
	for _, ep := range savedEpisodes {
		if ep.AnimeID != 0 && !ep.ManuallyManaged && !seen[ep.AnimeID] {
			seen[ep.AnimeID] = true
			ids = append(ids, ep.AnimeID)
		}
	}
	slices.Sort(ids)
	return ids
}

// fetchListStatuses asks every account for its list status of the animes ON DISK, and of nothing
// else: those are the only ones status deletion can act on. Result: account -> media id -> status.
// An id the account doesn't track is absent from its map; an account whose fetch failed is absent
// from the result, and absent never agrees (deletableMediaIDs). MAL accounts are keyed by
// malAccountKey.
//
// It replaced downloading every account's delete-status lists whole — 23 pages per pass for an
// account with 1124 COMPLETED/DROPPED/PLANNING entries, plus one tie-break query per account that
// didn't list a candidate — which alone went past AniList's 30 req/min on every pass. One
// `mediaId_in` request per account per 50 animes on disk answers both questions at once
// (decisions/130).
//
// Each account's ids in a delete status also go into passLists as its listDelete half: the
// webhook source filter only asks about animes with files, which is this set — plus the ones this
// pass is about to delete, which recordCarrying keeps for one more pass.
func fetchListStatuses(configs *files.Config, onDisk []int) map[string]map[int]anilist.MediaListStatus {
	if len(configs.DeleteStatuses) == 0 {
		return nil
	}
	onDiskSet := make(map[int]bool, len(onDisk))
	for _, id := range onDisk {
		onDiskSet[id] = true
	}
	result := make(map[string]map[int]anilist.MediaListStatus, len(configs.AnilistUsernames)+len(configs.MALUsernames))

	// key is the account's key in the result (malAccountKey for MAL); passLists takes source + user.
	record := func(key, source, user string, statuses map[int]anilist.MediaListStatus) {
		result[key] = statuses
		inDelete := make(map[int]bool)
		for id, status := range statuses {
			if isInDeleteStatuses(configs.DeleteStatuses, status) {
				inDelete[id] = true
			}
		}
		passLists.recordCarrying(listDelete, notifications.AccountSource(source, user), inDelete)
	}

	for _, username := range configs.AnilistUsernames {
		statuses, err := anilist.GetListStatusesByMediaIDs(username, onDisk, anilist.PriorityCritical)
		// ponytail: the local cache's answer votes on deletion as if it were fresh, by explicit decision
		// of the project owner. The risk has a name: an anime that left a delete status AFTER the
		// snapshot (COMPLETED that became REPEATING, and the pass downloaded the season) shows up as
		// deletable again, and the pass deletes what it just downloaded. If this ever bites, the fix is
		// one line: treat ErrFromCache as an account with no answer here, and deletableMediaIDs'
		// unanimity refuses on its own.
		if err != nil && !errors.Is(err, anilist.ErrFromCache) {
			logger.Logger.Warn().Err(err).Str("username", username).Int("media_ids", len(onDisk)).
				Msg("Failed to fetch the AniList list statuses of the animes on disk")
			continue
		}
		record(username, anilist.AccountSourceAniList, username, statuses)
	}

	for _, user := range configs.MALUsernames {
		entries, err := anilist.GetMALEntries(user, anilist.PriorityCritical)
		// ErrFromCache votes as if fresh, the same explicit choice as the AniList loop above.
		// ErrMALEmpty is a failure, not an empty answer: an account that "tracks nothing" would lose
		// its veto — see anilist.ErrMALEmpty.
		if err != nil && !errors.Is(err, anilist.ErrFromCache) {
			logger.Logger.Warn().Err(err).Str("mal_user", user).Msg("Failed to fetch MAL list for delete statuses")
			continue
		}
		statuses := make(map[int]anilist.MediaListStatus)
		for _, entry := range entries {
			if onDiskSet[entry.MediaID] {
				statuses[entry.MediaID] = entry.Status
			}
		}
		record(malAccountKey(user), anilist.AccountSourceMAL, user, statuses)
	}
	return result
}

// deletableMediaIDs decides which animes may have their episodes deleted by status.
//
// Rule: EVERY account (AniList or MyAnimeList) that has the anime in its list must have it in some
// delete status — the statuses don't have to be the same (DROPPED in one and COMPLETED in another
// deletes). An account that doesn't track the anime doesn't vote; one that has it in a neutral
// status (PLANNING, for example) vetoes, otherwise we'd delete episodes another account still means
// to watch. An account whose fetch failed (absent from listStatuses) vetoes too. And an anime no
// account holds in a delete status isn't a candidate at all.
//
// No network: fetchListStatuses already brought every account's status of every anime on disk.
//
// onDisk is onDiskMediaIDs of the pass's saved episodes, the same set fetchListStatuses asked about.
func deletableMediaIDs(configs *files.Config, listStatuses map[string]map[int]anilist.MediaListStatus, onDisk []int) map[int]bool {
	if len(configs.DeleteStatuses) == 0 || len(listStatuses) == 0 {
		return nil
	}

	accounts := make([]string, 0, len(configs.AnilistUsernames)+len(configs.MALUsernames))
	accounts = append(accounts, configs.AnilistUsernames...)
	for _, user := range configs.MALUsernames {
		accounts = append(accounts, malAccountKey(user))
	}

	deletable := make(map[int]bool)
	for _, mediaID := range onDisk {
		if allAccountsAgreeOnDelete(configs.DeleteStatuses, accounts, listStatuses, mediaID) {
			deletable[mediaID] = true
		}
	}
	return deletable
}

func allAccountsAgreeOnDelete(deleteStatuses, accounts []string, listStatuses map[string]map[int]anilist.MediaListStatus, mediaID int) bool {
	wanted := false
	for _, account := range accounts {
		statuses, fetched := listStatuses[account]
		if !fetched {
			// This account's fetch failed: without its opinion there's no unanimity.
			logAccount(logger.Logger.Debug(), account).Int("media_id", mediaID).
				Msg("Skipping status deletion: account list unavailable")
			return false
		}
		status, tracked := statuses[mediaID]
		switch {
		case !tracked:
			continue // the account doesn't track this anime, no vote
		case isInDeleteStatuses(deleteStatuses, status):
			wanted = true
		default:
			logAccount(logger.Logger.Debug(), account).Int("media_id", mediaID).
				Str("status", string(status)).Msg("Status deletion vetoed by account")
			return false
		}
	}
	return wanted
}

// malAccountKey keys a MAL account in listStatuses. The prefix keeps an AniList and a MAL
// account with the same name from overwriting each other.
func malAccountKey(user string) string { return "mal:" + user }

// logAccount names a listStatuses account in a log line the way the rest of the daemon does: an
// AniList account under "username", a MAL one under "mal_user" without the key's prefix.
func logAccount(e *zerolog.Event, account string) *zerolog.Event {
	if user, ok := strings.CutPrefix(account, "mal:"); ok {
		return e.Str("mal_user", user)
	}
	return e.Str("username", account)
}

// customListExtras returns an AniList account's entries that are in one of its download custom
// lists and in a list status the download statuses leave out (decisions/162): membership from
// GetCustomListMembers, the media from GetMediaByIDs (batched, cached per id), the media-status
// filter applied. members is every entry of those lists, before the media-status cut, for the
// webhook source filter. An excluded list still wins, per episode (animeIsInExcludedList).
//
// read is false when the members couldn't be read: "no members" then means "unknown", and the lists
// made in the app keep the account's previous custom-list membership (decisions/199).
func customListExtras(username string, configs *files.Config) (extras []anilist.MediaList, members []anilist.CustomListMember, read bool) {
	lists := configs.CustomListsOf(username)
	if len(lists) == 0 {
		return nil, nil, true
	}
	got, err := anilist.GetCustomListMembers(username, lists, anilist.PriorityCritical)
	if err != nil && !errors.Is(err, anilist.ErrFromCache) {
		logger.Logger.Warn().Err(err).Str("username", username).Msg("Failed to read the download custom lists; the rest of the pass goes on")
		return nil, nil, false
	}
	byMedia := map[int]anilist.CustomListMember{}
	var ids []int
	members = got
	for _, m := range got {
		// In a download status, the main fetch has it already.
		if _, dup := byMedia[m.MediaID]; dup || slices.Contains(configs.DownloadStatuses, string(m.Status)) {
			continue
		}
		byMedia[m.MediaID] = m
		ids = append(ids, m.MediaID)
	}
	if len(ids) == 0 {
		return nil, members, true
	}
	media, err := anilist.GetMediaByIDs(ids, anilist.PriorityCritical)
	if err != nil {
		logger.Logger.Warn().Err(err).Str("username", username).Msg("Failed to fetch some anime of the download custom lists")
	}
	for _, id := range ids {
		found := media[id]
		if found == nil {
			continue // unknown to AniList, or not fetched this time
		}
		ml := *found
		m := byMedia[id]
		ml.Id, ml.Status, ml.Progress, ml.CustomLists = m.EntryID, m.Status, m.Progress, m.AsCustomLists()
		// A Completed entry is in the list to be downloaded whole: its progress (the total) would read
		// every episode as watched. Its 0 wins the dedupe on purpose (decisions/162).
		if m.Status == anilist.MediaListStatusCompleted {
			ml.Progress = 0
		}
		if anilist.MediaStatusAllowed(configs.DownloadMediaStatuses, ml.Media.Status) {
			extras = append(extras, ml)
		}
	}
	return extras, members, true
}

// customListedMedia is every media id in a download custom list of any account, and whether every
// such account's lists could be read (decisions/162). It reads what searchAnilist read: the cached
// membership, or the failure GetCustomListMembers remembers for a minute.
func customListedMedia(configs *files.Config) (listed map[int]bool, known bool) {
	listed = map[int]bool{}
	for _, user := range configs.AnilistUsernames {
		lists := configs.CustomListsOf(user)
		if len(lists) == 0 {
			continue
		}
		got, err := anilist.GetCustomListMembers(user, lists, anilist.PriorityCritical)
		if err != nil && !errors.Is(err, anilist.ErrFromCache) {
			logger.Logger.Debug().Str("username", user).Msg("Download custom lists unavailable: automatic deletion waits for the next pass")
			return nil, false
		}
		for _, m := range got {
			listed[m.MediaID] = true
		}
	}
	return listed, true
}

// completedCustomListMember reports whether the pass counts an anime's progress as 0: a Completed
// entry of a download custom list, outside the download statuses (decisions/162). resolveAnimeDetails
// asks, so the debug run selects what the pass downloads (decisions/058).
func completedCustomListMember(configs *files.Config, mediaID int) bool {
	if slices.Contains(configs.DownloadStatuses, string(anilist.MediaListStatusCompleted)) {
		return false
	}
	for _, user := range configs.AnilistUsernames {
		lists := configs.CustomListsOf(user)
		if len(lists) == 0 {
			continue
		}
		got, err := anilist.GetCustomListMembers(user, lists, anilist.PriorityCritical)
		if err != nil && !errors.Is(err, anilist.ErrFromCache) {
			continue
		}
		for _, m := range got {
			if m.MediaID == mediaID && m.Status == anilist.MediaListStatusCompleted {
				return true
			}
		}
	}
	return false
}

// withoutCustomListed takes the anime in a download custom list out of status deletion: being in
// the list is the user's choice to have it, so it vetoes like an account holding it in a neutral
// status (decisions/043, decisions/162). With an account's lists unreadable, status deletion
// waits for the next pass, as with an account whose list failed.
func withoutCustomListed(deletable map[int]bool, listed map[int]bool, known bool) map[int]bool {
	if !known {
		return nil
	}
	for id := range listed {
		delete(deletable, id)
	}
	return deletable
}

// searchAnilist builds the pass's anime universe: the union of the configured accounts' lists
// (AniList and MyAnimeList) plus the standalone animes (§ standalone).
//
// fileManager comes in here, not just the config, because of the automatic removal: a standalone
// anime that later showed up in a list leaves the file, and the only moment that's known is exactly
// here, with the merged list in hand.
func searchAnilist(fileManager FileManagerInterface, configs *files.Config, standaloneIDs []int) (*anilist.AniListResponse, error) {
	// No list account is NOT an error: the pass still has work to do (the standalone animes), and
	// aborting here would make the feature never run on an install without a list. No library is:
	// there's nowhere to download to.
	if configs.CompletedAnimePath == "" {
		err := fmt.Errorf("missing required configuration: completed anime path")
		logger.Logger.Error().
			Err(err).
			Msg("Missing required configuration: completed anime path")
		return nil, err
	}

	merged := &anilist.AniListResponse{}
	var lastErr error
	for _, username := range configs.AnilistUsernames {
		// Fetch customLists first via a minimal query (before the complex query that may null it out).
		clMap := anilist.GetCustomListsMap(username, configs.DownloadStatuses, anilist.PriorityCritical)

		resp, err := anilist.GetAllCurrentAnime(username, configs.DownloadStatuses)
		// The local cache serves the pass: episodes already aired stay downloadable and Nyaa didn't go
		// down with it. TimeUntilAiring comes rebased (see anilist/persist.go), so the episode that was
		// ten minutes away when AniList went down enters the search on its own.
		if err != nil && !errors.Is(err, anilist.ErrFromCache) {
			logger.Logger.Error().Err(err).Stack().
				Str("username", username).
				Msg("Failed to search animes on Anilist")
			lastErr = err
			continue
		}

		// The account's download custom lists, whatever the entries' list status (decisions/162).
		extras, members, membersRead := customListExtras(username, configs)

		// Before the media-status cut: the account still has the anime in a download status or a
		// download custom list, and that is what the webhook source filter asks (decisions/126).
		owned := make(map[int]bool, len(resp.Data.Page.MediaList)+len(members))
		for _, ml := range resp.Data.Page.MediaList {
			owned[ml.Media.Id] = true
		}
		for _, m := range members {
			owned[m.MediaID] = true
		}
		account := notifications.AccountSource(anilist.AccountSourceAniList, username)
		passLists.record(listDownload, account, owned)
		// Which status list and which custom list each anime is in, for the lists made in the app
		// (decisions/199). Before the media-status cut, like owned: a list holds what the account
		// holds. A custom-list read that failed (clMap nil, or the members unread) keeps the
		// account's previous custom-list membership: an emptied list would let its anime go
		// unfiltered for a check.
		statuses, custom := map[string]map[int]bool{}, map[string]map[int]bool{}
		for _, ml := range resp.Data.Page.MediaList {
			addMember(statuses, string(ml.Status), ml.Media.Id)
			for name, in := range clMap[ml.Id] {
				if in {
					addMember(custom, name, ml.Media.Id)
				}
			}
		}
		for _, m := range members {
			for _, name := range m.Lists {
				addMember(custom, name, m.MediaID)
			}
		}
		if clMap == nil || !membersRead {
			custom = nil
		}
		passMembership.record(account, statuses, custom)

		var filtered []anilist.MediaList
		for i := range resp.Data.Page.MediaList {
			ml := &resp.Data.Page.MediaList[i]
			if !anilist.MediaStatusAllowed(configs.DownloadMediaStatuses, ml.Media.Status) {
				logger.Logger.Debug().
					Int("anime_id", ml.Id).
					Str("media_status", string(ml.Media.Status)).
					Msg("Skipping anime: media status not in DownloadMediaStatuses")
				continue
			}
			if cl, ok := clMap[ml.Id]; ok && len(cl) > 0 {
				ml.CustomLists = cl
			}
			filtered = append(filtered, *ml)
		}
		resp.Data.Page.MediaList = append(filtered, extras...)

		count := len(resp.Data.Page.MediaList)
		logger.Logger.Debug().
			Str("username", username).
			Int("animes_found", count).
			Msg("Fetched animes from Anilist for username")
		merged.Data.Page.MediaList = append(merged.Data.Page.MediaList, resp.Data.Page.MediaList...)
	}

	var lastMALErr error
	for _, user := range configs.MALUsernames {
		list, err := anilist.GetMALList(user, configs.DownloadStatuses, anilist.PriorityCritical)
		if err != nil && !errors.Is(err, anilist.ErrFromCache) {
			logger.Logger.Error().Err(err).Str("mal_user", user).Msg("Failed to search animes on MyAnimeList")
			lastMALErr = err
			continue
		}
		owned := make(map[int]bool, len(list))
		statuses := map[string]map[int]bool{}
		for _, ml := range list {
			owned[ml.Media.Id] = true
			addMember(statuses, string(ml.Status), ml.Media.Id)
		}
		account := notifications.AccountSource(anilist.AccountSourceMAL, user)
		passLists.record(listDownload, account, owned)
		passMembership.record(account, statuses, nil)
		count := 0
		for _, ml := range list {
			if anilist.MediaStatusAllowed(configs.DownloadMediaStatuses, ml.Media.Status) {
				merged.Data.Page.MediaList = append(merged.Data.Page.MediaList, ml)
				count++
			}
		}
		logger.Logger.Debug().Str("mal_user", user).Int("animes_found", count).Msg("Fetched animes from MyAnimeList for username")
	}

	if len(merged.Data.Page.MediaList) == 0 {
		// The banner names the source that failed. With both failing it stays AniList.
		if lastErr != nil {
			return nil, fmt.Errorf("failed to search animes on Anilist: %w", lastErr)
		}
		if lastMALErr != nil {
			return nil, fmt.Errorf("%w: failed to search animes on MyAnimeList: %w", errCauseMAL, lastMALErr)
		}
	}

	merged.Data.Page.MediaList = anilist.DedupeByMedia(merged.Data.Page.MediaList)

	// AFTER the dedupe, never before: the real entry has to win. DedupeByMedia keeps the LOWEST
	// progress, so the Progress 0 of GetMediaByID's synthetic MediaList would win and the daemon would
	// go back to downloading already-watched episodes.
	merged.Data.Page.MediaList = appendStandaloneAnimes(fileManager, merged.Data.Page.MediaList, standaloneIDs)

	logger.Logger.Info().
		Strs("usernames", configs.AnilistUsernames).
		Strs("mal_usernames", configs.MALUsernames).
		Int("animes_found", len(merged.Data.Page.MediaList)).
		Msg("Successfully fetched animes from Anilist")

	return merged, nil
}
