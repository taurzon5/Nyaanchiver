package daemon

import (
	"encoding/json"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/notifications"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"sync"
	"sync/atomic"
	"time"
)

// JobType identifies the kind of deferred work to be done.
type JobType string

const (
	// JobOrganize gives a completed torrent's files their final names in the library, records them
	// and fires the completion webhook. It is idempotent and replaces the former poll-based
	// rename/move/notify jobs.
	JobOrganize JobType = "organize"
)

const (
	jobTickInterval    = 5 * time.Second
	maxRetriesOrganize = 20
)

// OrganizePayload carries the torrent hash to organize into the library.
type OrganizePayload struct {
	Hash string `json:"hash"`
}

// Job is a single unit of deferred work.
type Job struct {
	ID         string          `json:"id"`
	Type       JobType         `json:"type"`
	Payload    json.RawMessage `json:"payload"`
	Attempts   int             `json:"attempts"`
	MaxRetries int             `json:"max_retries"`
	NextRun    time.Time       `json:"next_run"`
	CreatedAt  time.Time       `json:"created_at"`
}

// JobQueue runs a background goroutine that processes deferred library-organization work
// every few seconds with exponential backoff on failure. State is persisted to disk so
// jobs survive daemon restarts (the durable work-list; torrent completion events only
// trigger enqueueing, they are not the source of truth).
type JobQueue struct {
	mu   sync.Mutex
	jobs []*Job
	// table is the pending_jobs table, one row per job in queue order (pending_jobs.json until
	// decisions/218).
	table       *state.Table
	fileManager FileManagerInterface
	backend     torrents.TorrentBackend
	librarian   files.Librarian
	shoko       ShokoImporter
	stopCh      chan struct{}
	done        chan struct{}
}

// ShokoImporter says whether a download root is one of Shoko's import folders and asks Shoko to
// import new files; *ShokoService is the one the daemon wires in (SetShoko). An interface so the
// job queue's tests count the requests.
type ShokoImporter interface {
	InShoko(cfg *files.Config, root string) bool
	RequestImport(cfg *files.Config)
}

func jobKey(_ int, j *Job) string { return j.ID }

// jobSeq numbers the jobs of this process: with the clock alone, a burst enqueued within one tick
// of a coarse clock (Windows) shared an id, and finishing one job removed its siblings
// (removeJobLocked) until the next pass enqueued them again.
var jobSeq atomic.Uint64

// jobIDClock is the clock in a job's id; the tests make it coarse.
var jobIDClock = time.Now

// newJobID is unique across restarts by the clock and within the process by jobSeq.
func newJobID() string {
	return fmt.Sprintf("%d-%d", jobIDClock().UnixNano(), jobSeq.Add(1))
}

// NewJobQueue creates a JobQueue, persisted in the database of jobsPath's folder; jobsPath is the
// pending_jobs.json it imports once. Call SetOrchestration to inject the torrent backend and
// librarian, then Start() to begin processing.
func NewJobQueue(fileManager FileManagerInterface, jobsPath string) *JobQueue {
	return &JobQueue{
		fileManager: fileManager,
		table:       state.ForFile(jobsPath, state.List, state.ParseList(jobKey)),
		stopCh:      make(chan struct{}),
		done:        make(chan struct{}),
	}
}

// SetOrchestration injects the torrent backend and librarian used by JobOrganize.
func (q *JobQueue) SetOrchestration(backend torrents.TorrentBackend, librarian files.Librarian) {
	q.mu.Lock()
	q.backend = backend
	q.librarian = librarian
	q.mu.Unlock()
}

// SetShoko wires the Shoko service in: an organize that hands a torrent to Shoko asks it to import
// new files (decisions/152). Unset, nothing is asked.
func (q *JobQueue) SetShoko(s ShokoImporter) {
	q.mu.Lock()
	q.shoko = s
	q.mu.Unlock()
}

// Start loads persisted jobs and begins the background processing ticker.
func (q *JobQueue) Start() {
	q.loadFromDisk()
	go q.run()
}

// Stop signals the background goroutine to exit and waits for it to finish.
func (q *JobQueue) Stop() {
	close(q.stopCh)
	<-q.done
}

// EnqueueOrganize schedules organizing a completed torrent into the library. It is a no-op
// if a JobOrganize for the same hash is already pending (avoids pile-up when both the
// completion event and the reconciliation pass enqueue).
func (q *JobQueue) EnqueueOrganize(hash string) {
	q.mu.Lock()
	for _, j := range q.jobs {
		if j.Type == JobOrganize {
			var p OrganizePayload
			if json.Unmarshal(j.Payload, &p) == nil && p.Hash == hash {
				q.mu.Unlock()
				return
			}
		}
	}
	q.mu.Unlock()
	q.enqueue(JobOrganize, OrganizePayload{Hash: hash}, maxRetriesOrganize)
}

func (q *JobQueue) enqueue(jobType JobType, payload any, maxRetries int) {
	raw, err := json.Marshal(payload)
	if err != nil {
		logger.Logger.Error().Err(err).Str("type", string(jobType)).Msg("Job queue: failed to marshal payload")
		return
	}

	job := &Job{
		ID:         newJobID(),
		Type:       jobType,
		Payload:    raw,
		MaxRetries: maxRetries,
		NextRun:    time.Now(),
		CreatedAt:  time.Now(),
	}

	q.mu.Lock()
	q.jobs = append(q.jobs, job)
	q.mu.Unlock()

	q.saveToDisk()

	logger.Logger.Debug().
		Str("type", string(jobType)).
		Str("id", job.ID).
		Msg("Job queue: enqueued")
}

func (q *JobQueue) run() {
	defer close(q.done)
	ticker := time.NewTicker(jobTickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-q.stopCh:
			return
		case <-ticker.C:
			q.processDueJobs()
		}
	}
}

func (q *JobQueue) processDueJobs() {
	q.mu.Lock()
	if len(q.jobs) == 0 {
		q.mu.Unlock()
		return
	}
	backend := q.backend
	librarian := q.librarian
	importer := q.shoko
	q.mu.Unlock()

	if backend == nil || librarian == nil {
		return // orchestration not wired yet
	}

	configs, err := q.fileManager.LoadConfigs()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Job queue: failed to load configs, skipping tick")
		return
	}

	now := time.Now()

	q.mu.Lock()
	due := make([]*Job, 0, len(q.jobs))
	for _, j := range q.jobs {
		if !j.NextRun.After(now) {
			due = append(due, j)
		}
	}
	q.mu.Unlock()

	if len(due) == 0 {
		return
	}

	logger.Logger.Debug().Int("count", len(due)).Msg("Job queue: processing due jobs")

	changed := false
	handedOff := false
	for _, job := range due {
		success, toShoko := q.executeJob(job, backend, librarian, configs)
		// An organize in one of Shoko's import folders: one import request for the whole tick,
		// however many finished there. Any other download folder asks nothing of Shoko
		// (decisions/152).
		handedOff = handedOff || toShoko

		q.mu.Lock()
		if success {
			q.removeJobLocked(job.ID)
			changed = true
			logger.Logger.Info().
				Str("id", job.ID).
				Str("type", string(job.Type)).
				Msg("Job queue: job completed")
		} else {
			job.Attempts++
			// The torrent the job is about: a drop that names only the job's id can't be traced to
			// anything in Downloads (a stray SubsPlease episode, 2026-12-09).
			hash, name := jobTorrent(job, backend)
			if job.Attempts >= job.MaxRetries {
				logger.Logger.Warn().
					Str("id", job.ID).
					Str("type", string(job.Type)).
					Str("hash", hash).
					Str("torrent", name).
					Int("attempts", job.Attempts).
					Msg("Job queue: job exceeded max retries, dropping; the torrent stays in qBittorrent, see why in the warnings above")
				q.removeJobLocked(job.ID)
			} else {
				backoff := retryBackoff(job.Attempts)
				job.NextRun = time.Now().Add(backoff)
				// The first failure at Warn, the retries at Debug: one line says which torrent is
				// stuck without filling the log every few minutes.
				ev := logger.Logger.Debug()
				if job.Attempts == 1 {
					ev = logger.Logger.Warn()
				}
				ev.Str("id", job.ID).
					Str("type", string(job.Type)).
					Str("hash", hash).
					Str("torrent", name).
					Int("attempts", job.Attempts).
					Dur("retry_in", backoff).
					Msg("Job queue: job failed, scheduled retry")
			}
			changed = true
		}
		q.mu.Unlock()
	}

	if changed {
		q.saveToDisk()
	}
	if handedOff && importer != nil {
		importer.RequestImport(configs)
	}
}

// retryBackoff returns 30s * 2^(attempts-1), capped at 10 minutes.
func retryBackoff(attempts int) time.Duration {
	backoff := 30 * time.Second
	for i := 1; i < attempts; i++ {
		backoff *= 2
		if backoff > 10*time.Minute {
			return 10 * time.Minute
		}
	}
	return backoff
}

// executeJob runs one job. Returns true when the job is done (remove it) or should be
// dropped; false to retry with backoff.
func (q *JobQueue) executeJob(job *Job, backend torrents.TorrentBackend, librarian files.Librarian, configs *files.Config) (success, toShoko bool) {
	switch job.Type {
	case JobOrganize:
		var p OrganizePayload
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			logger.Logger.Error().Err(err).Str("id", job.ID).Msg("Job queue: failed to unmarshal organize payload")
			return true, false // drop malformed job
		}
		// Read before the organize: with disable_seeding on, organize releases the torrent, and Shoko
		// must still be asked to import what it left (decisions/152).
		_, inClient := backend.Get(p.Hash)
		toShoko := inClient && shokoTakesTorrent(configs, backend, q.shoko, p.Hash)
		// A book is never Shoko's, whatever folder it is in (decisions/231).
		if _, book := bookDownloadByHash(p.Hash); book {
			toShoko = false
		}
		if !organizeTorrent(p.Hash, backend, librarian, q.fileManager, configs, toShoko) {
			return false, false
		}
		return true, toShoko

	default:
		logger.Logger.Warn().Str("type", string(job.Type)).Msg("Job queue: unknown job type, dropping")
		return true, false
	}
}

// jobTorrent is the hash an organize job is about and the torrent's name in qBittorrent, for the
// log; "" for what it can't tell.
func jobTorrent(job *Job, backend torrents.TorrentBackend) (hash, name string) {
	if job.Type != JobOrganize {
		return "", ""
	}
	var p OrganizePayload
	if json.Unmarshal(job.Payload, &p) != nil {
		return "", ""
	}
	if backend != nil {
		if t, ok := backend.Get(p.Hash); ok {
			name = t.Name
		}
	}
	return p.Hash, name
}

func (q *JobQueue) removeJobLocked(id string) {
	out := q.jobs[:0]
	for _, j := range q.jobs {
		if j.ID != id {
			out = append(out, j)
		}
	}
	q.jobs = out
}

func (q *JobQueue) saveToDisk() {
	q.mu.Lock()
	rows, err := state.Encode(q.jobs, jobKey)
	q.mu.Unlock()

	if err != nil {
		logger.Logger.Error().Err(err).Msg("Job queue: failed to marshal jobs for persistence")
		return
	}
	if err := q.table.Save(rows); err != nil {
		logger.Logger.Error().Err(err).Msg("Job queue: failed to save the jobs")
	}
}

func (q *JobQueue) loadFromDisk() {
	rows, err := q.table.Rows()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Job queue: failed to read the saved jobs, starting fresh")
		return
	}
	if len(rows) == 0 {
		return
	}
	jobs, err := state.Decode[*Job](rows)
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Job queue: failed to parse the saved jobs, starting fresh")
		return
	}

	q.mu.Lock()
	q.jobs = jobs
	q.mu.Unlock()

	logger.Logger.Info().Int("count", len(jobs)).Msg("Job queue: loaded pending jobs from disk")
}

// shokoTakesTorrent reports whether a torrent's files are in one of Shoko's import folders: its
// placement's root, else the library. Organize then marks its records handed to Shoko, and the job
// queue asks Shoko to import (decisions/152). No Shoko service (tests, the debug run): never.
func shokoTakesTorrent(configs *files.Config, backend torrents.TorrentBackend, shoko ShokoImporter, hash string) bool {
	if shoko == nil {
		return false
	}
	root := configs.CompletedAnimePath
	if p, ok := backend.Placement(hash); ok {
		root = p.RootOr(configs.CompletedAnimePath)
	}
	return shoko.InShoko(configs, root)
}

// unplacedWarned holds the hashes organizeTorrent already said have no placement.
var unplacedWarned sync.Map

// organizeTorrent gives a completed placed torrent's files their final names and, exactly once,
// writes back the created LibraryPaths and fires the completion webhook. Idempotent across
// restarts: episodes whose LibraryPaths are already set are treated as done (no webhook,
// no re-link). Shared by JobOrganize and directly testable. toShoko: the torrent is in one of
// Shoko's import folders (shokoTakesTorrent), so its records are marked handed to Shoko.
//
// Returns true when done/dropped; false to retry with backoff.
func organizeTorrent(hash string, backend torrents.TorrentBackend, librarian files.Librarian, fm FileManagerInterface, configs *files.Config, toShoko bool) bool {
	info, ok := backend.Get(hash)
	if !ok {
		logger.Logger.Debug().Str("hash", hash).Msg("Organize: torrent no longer present, dropping")
		return true
	}
	if !info.Completed {
		return false // not seeding yet, retry
	}
	// A book torrent has no episode record either, and is never Shoko's (decisions/231).
	if rec, ok := bookDownloadByHash(hash); ok {
		return organizeBook(hash, backend, configs, rec)
	}
	// An OP/ED torrent has no episode record to write paths into (decisions/211).
	if rec, ok := opedRecordByHash(hash); ok {
		return organizeOPED(hash, backend, configs, rec, toShoko)
	}

	saved, err := fm.LoadSavedEpisodes()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Organize: failed to load saved episodes")
		return false
	}

	var matched []files.EpisodeStruct
	for _, ep := range saved {
		if ep.EpisodeHash == hash {
			matched = append(matched, ep)
		}
	}
	if len(matched) == 0 {
		// The episode record may not be persisted yet (fast-completing torrent), or there is none
		// to come: a standalone pack whose range stayed unknown writes none (decisions/084). Its
		// files get their final names either way, or they stay ".part" forever; the records' paths
		// are written once they exist. Retry; bounded by MaxRetries (reconcileUnfinalized sends it
		// back while the placement isn't finalized).
		if _, placed := backend.Placement(hash); placed && finalizableWithoutRecord(hash) {
			if err := backend.FinalizePlacement(hash); err != nil {
				logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Organize: failed to give the downloaded files their final names")
			}
		}
		logger.Logger.Debug().Str("hash", hash).Msg("Organize: no saved episode matches hash yet, retrying")
		return false
	}

	// The files were written in place, so "organize" is giving them their final names (the .part
	// rename), recording those paths and writing the series nfo. Every torrent the app adds is
	// placed; one with no placement (added by hand in qBittorrent, in the app's category) has nothing
	// the app could organize: there is no hardlink any more (decisions/021). Its records keep empty
	// LibraryPaths, so reconcileLibrary sends it here again every pass (and disable_seeding never
	// releases it): the warning is said once per torrent and run. Rare: it needs the placements
	// lost, or a hand-added torrent in the app's category that a record points at.
	placement, placed := backend.Placement(hash)
	if !placed {
		if _, said := unplacedWarned.LoadOrStore(hash, true); !said {
			logger.Logger.Warn().Str("hash", hash).Msg("Organize: the torrent has no placement in the library; nothing to organize")
		}
		return true
	}
	if err := backend.FinalizePlacement(hash); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Organize: failed to give the downloaded files their final names")
		return false
	}
	placement, _ = backend.Placement(hash)
	// Finished and its files are gone (deleted outside the app, or the library folder was
	// replaced): nothing to organize and nothing to announce — no LibraryPaths, no webhook
	// (decisions/139).
	if PlacedFilesMissing(placement) {
		logger.Logger.Warn().Str("hash", hash).Msg("Organize: the torrent's library files are missing; leaving it as is")
		return true
	}
	placedPaths := placement.VideoPaths()
	if len(placedPaths) == 0 {
		logger.Logger.Warn().Str("hash", hash).Msg("Organize: the placed torrent has no video files")
		return false
	}

	// The webhook + write-back run only when at least one matched episode is not yet
	// organized (empty LibraryPaths). This makes reconciliation re-runs no-ops.
	needsOrganize := false
	partiallyOrganized := false
	for _, ep := range matched {
		if len(ep.LibraryPaths) == 0 {
			needsOrganize = true
		} else {
			partiallyOrganized = true
		}
	}
	if !needsOrganize {
		// Already organized on a previous run. Under disable_seeding that is exactly the torrent
		// reconcileLibrary sends back here: a release that didn't finish, or one organized before
		// the setting was turned on.
		if configs.DisableSeeding {
			return releaseTorrent(hash, backend, fm, matched, placed, false)
		}
		return true
	}

	// One placement, one set of files: every record of the hash (several entries of a shared pack
	// included) points at them. They all live in the one series folder.
	librarian.WriteShowNFO(placement.SeriesDir, placement.SeriesName, placement.SeriesID)

	byID := map[int][]int{}
	var ids []int
	for i, ep := range matched {
		if _, seen := byID[ep.AnimeID]; !seen {
			ids = append(ids, ep.AnimeID)
		}
		byID[ep.AnimeID] = append(byID[ep.AnimeID], i)
	}

	createdCount := 0
	for _, id := range ids {
		idxs := byID[id]
		groupNeeds := false
		for _, i := range idxs {
			if len(matched[i].LibraryPaths) == 0 {
				groupNeeds = true
				break
			}
		}
		if !groupNeeds {
			continue
		}
		createdCount += len(placedPaths)
		for _, i := range idxs {
			matched[i].LibraryPaths = placedPaths
			matched[i].DirectLibrary = true
			// Its download root is one of Shoko's import folders: Shoko imports these files, and
			// the torrent keeps seeding them (decisions/152).
			matched[i].HandedToShoko = matched[i].HandedToShoko || toShoko
		}
	}

	// Write back LibraryPaths (the "organized" marker) before firing the webhook, so a
	// crash after the webhook can't re-fire it, and a crash before write-back re-runs once.
	if err := fm.UpsertEpisodes(matched); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Organize: failed to persist library paths")
		return false // retry; the files already have their names, so Organize only records them next time
	}

	// If PART of the group already had LibraryPaths, the torrent already landed and the webhook
	// already fired: organize (it is idempotent), write the marker on the new records, but do
	// not notify again. Without this, records created later for an already-organized torrent —
	// like the ones the batch rule creates on the first post-upgrade pass of an existing
	// library — would duplicate the notification.
	// In the library: whatever kept these episodes from downloading is over.
	clearStuck(matched)
	// A release "Find again" took in place of another: the old torrent goes now (decisions/208).
	completeReplacement(fm, backend, librarian, hash)

	if partiallyOrganized {
		logger.Logger.Debug().Str("hash", hash).Msg("Organize: group was already partially organized, skipping the completion webhook")
	} else {
		notifications.NotifyAll(configs, notifications.DownloadCompleted, episodeItems(matched))
	}
	logger.Logger.Info().Str("hash", hash).Str("anime", matched[0].AnimeName).Int("files", createdCount).Msg("Organized torrent into library")
	if configs.DisableSeeding {
		return releaseTorrent(hash, backend, fm, matched, placed, false)
	}
	return true
}

// releaseTorrent is disable_seeding's library half: once every record of the hash is organized,
// the torrent leaves qBittorrent and its files stay where they are: they are the library
// (decisions/119).
//
// The marker is written BEFORE the removal. A crash in between leaves a released record whose
// torrent is still in the session, and the next reconcileLibrary sends it back here. The other
// order leaves a record with no torrent and no marker, which the pass reads as a lost download and
// fetches again.
//
// A placed torrent is removed with keepData: its files ARE the library. The placement stays with
// them, so planning never claims those paths for another torrent (decisions/137).
//
// movedByShoko is the same release for a torrent handed to Shoko whose files Shoko moved away, so
// it can't seed them any more: the records stay marked handed to Shoko (releaseMovedByShoko,
// decisions/152). Not organize's toShoko: a disable_seeding release of a torrent in Shoko's folder
// was marked by organize already.
func releaseTorrent(hash string, backend torrents.TorrentBackend, fm FileManagerInterface, matched []files.EpisodeStruct, placed, movedByShoko bool) bool {
	for i := range matched {
		matched[i].TorrentReleased = true
		matched[i].HandedToShoko = matched[i].HandedToShoko || movedByShoko
	}
	if err := fm.UpsertEpisodes(matched); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Release: failed to mark the episodes released; keeping the torrent")
		return false
	}
	if err := backend.Remove(hash, placed); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Release: failed to remove the organized torrent")
		return false
	}
	if movedByShoko {
		logger.Logger.Info().Str("hash", hash).Str("anime", matched[0].AnimeName).Msg("Shoko moved this torrent's files: removed it from the client, as it can't seed them")
	} else {
		logger.Logger.Info().Str("hash", hash).Str("anime", matched[0].AnimeName).Msg("Disable seeding: removed the organized torrent from qBittorrent, its files kept")
	}
	return true
}
