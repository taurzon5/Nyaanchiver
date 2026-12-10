package daemon

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// Creditless openings and endings (decisions/211): a finished anime's NCOP/NCED videos, taken on
// their own from whatever torrent carries them, with every other file of it skipped, into the
// series' Extras folder. Kept apart from the pass's packs: a good pack rarely has them. The search
// runs as a search queue entry of its own (SearchReasonOPED) or from the anime page's button;
// the op_ed table records what was taken. The torrent follows the anime: it goes, through the torrent
// (decisions/137), when the anime's last episode record goes.

// opedStore is the op_ed table, set once at start (SetOPEDStore). Unset (tests, debug): nothing is
// recorded, queued or swept.
var opedStore atomic.Pointer[files.OPEDStore]

// SetOPEDStore is called once by the daemon's main.
func SetOPEDStore(s *files.OPEDStore) { opedStore.Store(s) }

// Swapped by the tests (decisions/001).
var (
	scrapOPED          = nyaa.ScrapNyaaForOPED
	opedCachedFileList = nyaa.CachedTorrentFileList
	opedFetchFileList  = nyaa.TorrentFileList
)

const (
	// opedRetryWait is the wait after an OP/ED search that found nothing.
	opedRetryWait = 7 * 24 * time.Hour
	// opedMaxFileListReads caps the file lists one OP/ED search reads from Nyaa (one /view request
	// each); lists already kept cost nothing and are always read.
	opedMaxFileListReads = 4
)

var (
	// ErrOPEDTaken: the anime's creditless openings and endings were taken already, and their
	// torrent is still in qBittorrent or was released into the library.
	ErrOPEDTaken = errors.New("the anime's creditless openings and endings were already taken")
	// ErrOPEDInPack: a downloaded pack of the anime already holds creditless openings or endings.
	ErrOPEDInPack = errors.New("a downloaded pack of this anime already holds its creditless openings and endings")
	// ErrOPEDUnavailable: the daemon keeps no op_ed table (tests, debug).
	ErrOPEDUnavailable = errors.New("creditless openings and endings are not available")
)

// Where the OP/ED setting an anime follows comes from.
const (
	OPEDFromAnime  = "anime"
	OPEDFromQueue  = "queue"
	OPEDFromGlobal = "global"
)

// wantsOPED is whether the anime's creditless openings and endings are taken on their own, and
// which setting said so: the anime's own, else its queue's, else download_op_ed.
func wantsOPED(configs *files.Config, queue files.DownloadQueue, settings files.AnimeSettings) (bool, string) {
	switch {
	case settings.OPED != nil:
		return *settings.OPED, OPEDFromAnime
	case queue.OPED != nil:
		return *queue.OPED, OPEDFromQueue
	}
	return configs.DownloadOPED, OPEDFromGlobal
}

// loadOPED is the op_ed table's state; empty without a store.
func loadOPED() (files.OPEDState, error) {
	s := opedStore.Load()
	if s == nil {
		return files.OPEDState{}, nil
	}
	return s.Load()
}

// opedRecordByHash is the OP/ED record of a torrent, if it is one.
func opedRecordByHash(hash string) (files.OPEDRecord, bool) {
	st, err := loadOPED()
	if err != nil {
		return files.OPEDRecord{}, false
	}
	return st.ByHash(hash)
}

// opedReferencedHashes is every OP/ED torrent, lower case, for the orphan sweep: their files have no
// episode record and are not abandoned. False when the op_ed table can't be read: sweep nothing.
func opedReferencedHashes() (map[string]bool, bool) {
	st, err := loadOPED()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the OP/ED records; the abandoned-download sweep waits for the next pass")
		return nil, false
	}
	out := make(map[string]bool, len(st.Records))
	for _, r := range st.Records {
		out[strings.ToLower(r.Hash)] = true
	}
	return out, true
}

// placedOPED reports a placed file that is a creditless opening or ending and is downloaded.
func placedOPED(f torrents.PlacedFile) bool {
	if f.Skipped {
		return false
	}
	p := strings.ReplaceAll(f.Torrent, "\\", "/")
	return nyaa.IsCreditlessOPED(path.Base(path.Dir(p)), path.Base(p))
}

// packHasOPED reports an anime whose downloaded torrents already hold a creditless opening or
// ending (a BD batch that brought its extras): nothing to take on its own.
func packHasOPED(backend torrents.TorrentBackend, saved []files.EpisodeStruct, mediaID int) bool {
	if backend == nil {
		return false
	}
	seen := map[string]bool{}
	for _, ep := range saved {
		if ep.AnimeID != mediaID || ep.EpisodeHash == "" || seen[ep.EpisodeHash] {
			continue
		}
		seen[ep.EpisodeHash] = true
		p, ok := backend.Placement(ep.EpisodeHash)
		if ok && slices.ContainsFunc(p.Files, placedOPED) {
			return true
		}
	}
	return false
}

// episodesInLibrary reports an anime with downloaded episodes, every one of them finished: in the
// library, or released into it.
func episodesInLibrary(saved []files.EpisodeStruct, mediaID int) bool {
	any := false
	for _, ep := range saved {
		if ep.AnimeID != mediaID {
			continue
		}
		if len(ep.LibraryPaths) == 0 && !ep.TorrentReleased {
			return false
		}
		any = true
	}
	return any
}

// opedObservation is what a check saw of one anime it follows, for the OP/ED entries.
type opedObservation struct {
	anime    anilist.MediaList
	missing  []int
	queue    files.DownloadQueue
	settings files.AnimeSettings
}

// opedDue reports an anime whose creditless openings and endings the search queue should look for:
// on for it, finished airing, nothing missing, every episode in the library, nothing taken yet and
// no pack of it holding some.
func opedDue(configs *files.Config, backend torrents.TorrentBackend, o opedObservation, saved []files.EpisodeStruct, st files.OPEDState) bool {
	if on, _ := wantsOPED(configs, o.queue, o.settings); !on {
		return false
	}
	id := o.anime.Media.Id
	if o.anime.Media.Status != anilist.MediaStatusFinished || len(o.missing) > 0 || o.settings.Blacklisted != nil {
		return false
	}
	if _, taken := st.ByMedia(id); taken {
		return false
	}
	return episodesInLibrary(saved, id) && !packHasOPED(backend, saved, id)
}

// observeOPED puts in the search queue the anime whose creditless openings and endings are due and
// takes out the OP/ED entries of the ones no longer due. complete is a check that saw every anime it
// follows: the OP/ED entries of the others leave too. saved is episodes.json after the pass. An
// entry already there keeps its place and its week's wait.
func observeOPED(configs *files.Config, backend torrents.TorrentBackend, observed []opedObservation, complete bool, saved []files.EpisodeStruct, now time.Time) {
	s := searchQueueStore.Load()
	if s == nil || opedStore.Load() == nil {
		return
	}
	st, err := loadOPED()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the OP/ED records; no OP/ED search joins the queue this check")
		return
	}
	due := map[int]opedObservation{}
	seen := map[int]bool{}
	for _, o := range observed {
		seen[o.anime.Media.Id] = true
		if opedDue(configs, backend, o, saved, st) {
			due[o.anime.Media.Id] = o
		}
	}
	added := false
	if _, err := s.Update(func(q *files.SearchQueueState) {
		queued := map[int]bool{}
		q.Entries = slices.DeleteFunc(q.Entries, func(e files.SearchQueueEntry) bool {
			if e.Reason != files.SearchReasonOPED {
				return false
			}
			_, ok := due[e.MediaID]
			gone := (seen[e.MediaID] && !ok) || (complete && !seen[e.MediaID])
			queued[e.MediaID] = !gone
			return gone
		})
		ids := make([]int, 0, len(due))
		for id := range due {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			if queued[id] {
				continue
			}
			q.Entries = append(q.Entries, files.SearchQueueEntry{
				MediaID: id, Name: getAnimeTitleSafe(due[id].anime), JoinedAt: now, Reason: files.SearchReasonOPED,
			})
			added = true
		}
	}); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to save the search queue's OP/ED entries")
		return
	}
	if added {
		WakeSearchQueue()
	}
}

// forgetFailedOPED is HandleTorrentFailure's part for an OP/ED torrent, which it just dropped from
// qBittorrent: the record goes, so the anime is searched again, and the anime's OP/ED entry waits a
// week, as after a search that found nothing: a dead release is not retried every pass. Partial
// data kept by the failure handler is the orphan sweep's an hour later: nothing re-adds it sooner.
func forgetFailedOPED(hash string, now time.Time) {
	store := opedStore.Load()
	if store == nil {
		return
	}
	var rec files.OPEDRecord
	found := false
	if _, err := store.Update(func(st *files.OPEDState) error {
		rec, found = st.ByHash(hash)
		if found {
			st.Records = slices.DeleteFunc(st.Records, func(r files.OPEDRecord) bool { return strings.EqualFold(r.Hash, hash) })
		}
		return nil
	}); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Failed to forget a failed OP/ED torrent")
		return
	}
	if !found {
		return
	}
	logger.Logger.Info().Str("hash", hash).Str("anime", rec.Name).Msg("OP/ED torrent failed; the anime's creditless openings and endings are searched again in a week")
	s := searchQueueStore.Load()
	if s == nil {
		return
	}
	if _, err := s.Update(func(st *files.SearchQueueState) {
		retry := now.Add(opedRetryWait)
		for i, e := range st.Entries {
			if e.MediaID == rec.MediaID && e.Reason == files.SearchReasonOPED {
				st.Entries[i].RetryAt = retry
				return
			}
		}
		st.Entries = append(st.Entries, files.SearchQueueEntry{MediaID: rec.MediaID, Name: rec.Name, JoinedAt: now, Reason: files.SearchReasonOPED, RetryAt: retry})
	}); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to save the search queue")
	}
}

// forgetReleasedOPED drops the records of the OP/ED torrents released into the library that is gone
// (a root swap, decisions/034): their files went with it, so the anime is due again instead of
// "taken" forever. Only placements in the library (no RootPath: another download root is still
// there), and each one is forgotten first, without deleting anything: a placement no record points
// at is the orphan sweep's, which would delete same-named files in the folder that took the old
// one's place.
func forgetReleasedOPED(backend torrents.TorrentBackend) {
	store := opedStore.Load()
	if store == nil || backend == nil {
		return
	}
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = slices.DeleteFunc(st.Records, func(r files.OPEDRecord) bool {
			if !r.Released {
				return false
			}
			p, ok := backend.Placement(r.Hash)
			if ok && (p.RootPath != "" || p.Kept) {
				return false
			}
			if ok {
				if err := backend.ForgetPlacement(r.Hash); err != nil {
					logger.Logger.Warn().Err(err).Str("hash", r.Hash).Msg("Root swap: failed to forget a released OP/ED placement; keeping its record")
					return false
				}
			}
			return true
		})
		return nil
	}); err != nil {
		logger.Logger.Warn().Err(err).Msg("Root swap: failed to forget the released OP/ED torrents")
	}
}

// dropOPEDEntry takes the anime's OP/ED entry out of the search queue: taken by hand.
func dropOPEDEntry(id int) {
	s := searchQueueStore.Load()
	if s == nil {
		return
	}
	if _, err := s.Update(func(st *files.SearchQueueState) {
		st.Entries = slices.DeleteFunc(st.Entries, func(e files.SearchQueueEntry) bool {
			return e.MediaID == id && e.Reason == files.SearchReasonOPED
		})
	}); err != nil {
		logger.Logger.Warn().Err(err).Int("media_id", id).Msg("Failed to take an anime's OP/ED search out of the queue")
	}
}

// runQueuedOPEDSearch is the search queue's OP/ED search for one anime. Found: the entry leaves.
// Nothing found: it waits a week. Could not run (qBittorrent or Nyaa down): it waits
// queueErrorWait and costs no budget, as a missing-episode search does.
func runQueuedOPEDSearch(p StartLoopPayload, configs *files.Config, anime anilist.MediaList, entry files.SearchQueueEntry) {
	logger.Logger.Info().Str("anime", entry.Name).Msg("Search queue: searching Nyaa for creditless openings and endings")
	result, err := searchOPED(p.FileManager, p.Backend, configs, anime, false)
	if heldForLibrary(err) {
		return
	}
	if err != nil {
		logger.Logger.Warn().Err(err).Str("anime", entry.Name).Dur("retry_in", queueErrorWait).
			Msg("Search queue: the OP/ED search could not run; it waits and the next anime goes first")
	}
	s := searchQueueStore.Load()
	if s == nil {
		return
	}
	if _, saveErr := s.Update(func(st *files.SearchQueueState) {
		applyOPEDResult(st, configs, entry.MediaID, result.Found, err, time.Now())
	}); saveErr != nil {
		logger.Logger.Warn().Err(saveErr).Msg("Failed to save the search queue")
	}
}

// applyOPEDResult writes one queued OP/ED search into the queue's state.
func applyOPEDResult(st *files.SearchQueueState, configs *files.Config, id int, found bool, err error, done time.Time) {
	i := slices.IndexFunc(st.Entries, func(e files.SearchQueueEntry) bool {
		return e.MediaID == id && e.Reason == files.SearchReasonOPED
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
	if found {
		st.Entries = slices.Delete(st.Entries, i, i+1)
		return
	}
	st.Entries[i].LastSearchAt = done
	st.Entries[i].Misses++
	st.Entries[i].RetryAt = done.Add(opedRetryWait)
}

// OPEDResult is one OP/ED search's outcome.
type OPEDResult struct {
	Found bool `json:"found"`
	// Release, Hash and Files are the torrent taken and the files of it downloaded.
	Release string   `json:"release,omitempty"`
	Hash    string   `json:"hash,omitempty"`
	Files   []string `json:"files,omitempty"`
	// Candidates is the releases the searches matched; Checked the ones whose file list was read.
	Candidates int `json:"candidates"`
	Checked    int `json:"checked"`
}

// opedCandidate is a release whose file list holds creditless openings or endings of the anime.
type opedCandidate struct {
	tr     nyaa.TorrentResult
	nyaaID int
	list   []nyaa.TorrentFile
	files  []nyaa.TorrentFile
	sides  int
}

// opedTitles are the names an OP/ED search queries: the romaji and English titles, then the
// anime's aliases, at most two (each costs two Nyaa searches).
func opedTitles(anime anilist.MediaList, aliases []string) []string {
	var out []string
	add := func(t *string) {
		if t != nil && strings.TrimSpace(*t) != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, *t) }) {
			out = append(out, strings.TrimSpace(*t))
		}
	}
	add(anime.Media.Title.Romaji)
	add(anime.Media.Title.English)
	for i := range aliases {
		add(&aliases[i])
	}
	if len(out) > 2 {
		out = out[:2]
	}
	return out
}

// sidesOf counts the kinds a set of creditless videos covers: 2 with an opening and an ending.
func sidesOf(list []nyaa.TorrentFile) int {
	op, ed := false, false
	for _, f := range list {
		switch nyaa.OPEDSide(f.Name) {
		case "op":
			op = true
		case "ed":
			ed = true
		}
	}
	n := 0
	if op {
		n++
	}
	if ed {
		n++
	}
	return n
}

// searchOPED finds the anime's creditless openings and endings and adds the torrent that carries
// them, with only those files ticked, into the series' Extras folder, and records it. The releases
// that name creditless videos are read first, then by seeders; a release with both an opening and
// an ending ends the reading. Not found is a result, not an error: an error is a search or an add
// that could not run. prioritize puts the torrent at the front of qBittorrent's queue (the button).
func searchOPED(fm FileManagerInterface, backend torrents.TorrentBackend, configs *files.Config, anime anilist.MediaList, prioritize bool) (OPEDResult, error) {
	var result OPEDResult
	if backend == nil {
		return result, fmt.Errorf("%w: not initialized", errCauseTorrent)
	}
	store := opedStore.Load()
	if store == nil {
		return result, ErrOPEDUnavailable
	}
	if err := readyToAdd(configs, backend); err != nil {
		return result, err
	}
	id := anime.Media.Id
	var settings files.AnimeSettings
	if s, err := fm.LoadAnimeSettings(id); err == nil && s != nil {
		settings = *s
	}
	_, queue := files.QueueOf(loadQueues(), id)
	trusted := searchSections(configs, queue).TrustedOnly

	var results []nyaa.TorrentResult
	var firstErr error
	answered := false
	for _, title := range opedTitles(anime, settings.MatchAliases(configs.TypedAliases)) {
		rs, err := scrapOPED(title, trusted)
		if err != nil {
			firstErr = cmp.Or(firstErr, err)
			continue
		}
		answered = true
		results = append(results, rs...)
	}
	if !answered && firstErr != nil {
		return result, firstErr
	}
	// The queue's own seeders floor (decisions/197).
	results, _ = filterBySeeders(results, animeConfig(configs, id).MinSeeders)
	// Named creditless releases first, then the most seeded; a torrent already in qBittorrent (the
	// anime's own pack) is not one to add again.
	seen := map[string]bool{}
	var candidates []nyaa.TorrentResult
	for _, tr := range results {
		hash, err := torrents.InfoHash(tr.MagnetLink)
		if err != nil || seen[hash] {
			continue
		}
		seen[hash] = true
		if _, in := backend.Get(hash); in {
			continue
		}
		candidates = append(candidates, tr)
	}
	slices.SortStableFunc(candidates, func(a, b nyaa.TorrentResult) int {
		if sa, sb := nyaa.NameSignalsOPED(a.Name), nyaa.NameSignalsOPED(b.Name); sa != sb {
			if sa {
				return -1
			}
			return 1
		}
		return nyaa.ParseSeeders(b.Seeders) - nyaa.ParseSeeders(a.Seeders)
	})
	result.Candidates = len(candidates)

	season, _ := seasonPartOf(anime.Media)
	var best *opedCandidate
	reads := 0
	for _, tr := range candidates {
		nyaaID := nyaa.ParseNyaaID(tr.DetailURL)
		if nyaaID <= 0 {
			continue
		}
		list, ok := opedCachedFileList(nyaaID)
		if !ok {
			if reads >= opedMaxFileListReads {
				continue
			}
			reads++
			var err error
			if list, err = opedFetchFileList(nyaaID); err != nil {
				logger.Logger.Debug().Err(err).Int("nyaa_id", nyaaID).Msg("OP/ED: could not read a release's file list")
				continue
			}
		}
		result.Checked++
		found := nyaa.OPEDFiles(list, season)
		if len(found) == 0 {
			continue
		}
		c := &opedCandidate{tr: tr, nyaaID: nyaaID, list: list, files: found, sides: sidesOf(found)}
		if best == nil || c.sides > best.sides {
			best = c
		}
		if best.sides == 2 {
			break
		}
	}
	if best == nil {
		logger.Logger.Info().Str("anime", getAnimeTitleSafe(anime)).Int("candidates", result.Candidates).Int("checked", result.Checked).
			Msg("OP/ED: no release with the anime's creditless openings or endings")
		return result, nil
	}
	return addOPED(fm, backend, store, configs, anime, settings, *best, prioritize, result)
}

// addOPED adds the chosen torrent with only its creditless videos ticked, into <series>/Extras, and
// records it. The record is written before the add, so no OP/ED torrent is ever in qBittorrent
// without one (the orphan sweep and the cleanup read it); a failed add takes it back out.
func addOPED(fm FileManagerInterface, backend torrents.TorrentBackend, store *files.OPEDStore, configs *files.Config, anime anilist.MediaList, settings files.AnimeSettings, c opedCandidate, prioritize bool, result OPEDResult) (OPEDResult, error) {
	keep := map[string]bool{}
	var selected int64
	for _, f := range c.files {
		keep[f.Name] = true
		selected += f.SizeBytes
	}
	var skip, taken []string
	for _, f := range c.list {
		if keep[f.Name] {
			taken = append(taken, f.Name)
		} else {
			skip = append(skip, f.Name)
		}
	}
	hash, err := torrents.InfoHash(c.tr.MagnetLink)
	if err != nil {
		return result, err
	}
	target := torrentTarget{anime: anime, series: lookupSeries(anime.Media.Id), batch: true, extras: true, skip: skip}
	if settings.Root != nil {
		target.root = *settings.Root
	}
	// Only the selected files count against the disk (decisions/165).
	root, _, err := (*diskBudget)(nil).reserve(configs, nyaa.TorrentResult{MagnetLink: c.tr.MagnetLink, Size: selected},
		placedOrder(configs, backend, c.tr.MagnetLink, rootOrder(configs, backend, target, target.root)))
	if err != nil {
		return result, err
	}
	rec := files.OPEDRecord{
		MediaID: anime.Media.Id, Name: getAnimeTitleSafe(anime), Hash: hash, Release: c.tr.Name,
		NyaaID: c.nyaaID, Files: taken, AddedAt: time.Now(),
	}
	// The button's is a hand download: never deleted on its own (decisions/121).
	if saved, err := fm.LoadSavedEpisodes(); err == nil && !prioritize {
		rec.FollowsEpisodes = slices.ContainsFunc(saved, func(ep files.EpisodeStruct) bool { return ep.AnimeID == rec.MediaID })
	}
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = slices.DeleteFunc(st.Records, func(r files.OPEDRecord) bool { return r.MediaID == rec.MediaID })
		st.Records = append(st.Records, rec)
		return nil
	}); err != nil {
		return result, err
	}
	undo := func() {
		if _, err := store.Update(func(st *files.OPEDState) error {
			st.Records = slices.DeleteFunc(st.Records, func(r files.OPEDRecord) bool { return strings.EqualFold(r.Hash, hash) })
			return nil
		}); err != nil {
			logger.Logger.Warn().Err(err).Str("hash", hash).Msg("OP/ED: failed to take back the record of a torrent that was not added")
		}
	}
	if err := registerPlacement(configs, backend, c.tr.MagnetLink, target, root); err != nil {
		undo()
		return result, err
	}
	added, err := backend.Add(c.tr.MagnetLink)
	if err != nil || added == "" {
		undo()
		if err == nil {
			err = fmt.Errorf("qBittorrent did not add %s", c.tr.Name)
		}
		return result, err
	}
	if prioritize {
		if err := backend.Prioritize(added); err != nil {
			logger.Logger.Warn().Err(err).Str("hash", added).Msg("OP/ED torrent added but could not be prioritized; it will start when the queue reaches it")
		}
	}
	logger.Logger.Info().Str("anime", rec.Name).Str("release", rec.Release).Int("files", len(taken)).
		Msg("OP/ED: added the anime's creditless openings and endings")
	result.Found, result.Release, result.Hash, result.Files = true, rec.Release, hash, taken
	return result, nil
}

// GetOPEDNow is the anime page's "Get OP/ED": the OP/ED search now, outside the queue and its
// budget, whatever the setting says. Refused when the anime's creditless videos were taken and
// their torrent is still there (in qBittorrent or released into the library), or a downloaded pack
// of it holds some. A record whose torrent is gone (the user deleted it) is searched again.
func GetOPEDNow(fm FileManagerInterface, backend torrents.TorrentBackend, configs *files.Config, animeID int) (OPEDResult, error) {
	store := opedStore.Load()
	if store == nil {
		return OPEDResult{}, ErrOPEDUnavailable
	}
	st, err := store.Load()
	if err != nil {
		return OPEDResult{}, err
	}
	if rec, ok := st.ByMedia(animeID); ok {
		if _, in := backendGet(backend, rec.Hash); in || rec.Released {
			return OPEDResult{}, fmt.Errorf("%w: %s", ErrOPEDTaken, rec.Release)
		}
	}
	saved, err := fm.LoadSavedEpisodes()
	if err != nil {
		return OPEDResult{}, err
	}
	if packHasOPED(backend, saved, animeID) {
		return OPEDResult{}, ErrOPEDInPack
	}
	details, err := resolveAnimeDetails(fm, animeID, configs)
	if err != nil {
		return OPEDResult{}, err
	}
	result, err := searchOPED(fm, backend, configs, details.mediaList, true)
	if err == nil && result.Found {
		dropOPEDEntry(animeID)
	}
	return result, err
}

func backendGet(backend torrents.TorrentBackend, hash string) (torrents.TorrentInfo, bool) {
	if backend == nil {
		return torrents.TorrentInfo{}, false
	}
	return backend.Get(hash)
}

// OPEDStatus is GET /animes/{id}/op-ed: the setting the anime follows, what was taken, and the
// search queue's OP/ED entry.
type OPEDStatus struct {
	Enabled bool `json:"enabled"`
	// Source is where Enabled comes from: OPEDFromAnime, OPEDFromQueue or OPEDFromGlobal.
	Source string `json:"source"`
	// Inherited is what the anime gets without a setting of its own: its queue's, else the global.
	Inherited bool              `json:"inherited"`
	Record    *files.OPEDRecord `json:"record"`
	// InLibrary: the record's torrent is in qBittorrent or was released into the library.
	InLibrary bool `json:"in_library"`
	// InPack: a downloaded pack of the anime already holds creditless videos.
	InPack bool `json:"in_pack"`
	// Queued is the search queue's OP/ED entry for the anime; NextSearchAt its next search (nil:
	// as soon as its turn comes) and LastSearchAt the last one that found nothing.
	Queued       bool       `json:"queued"`
	NextSearchAt *time.Time `json:"next_search_at"`
	LastSearchAt *time.Time `json:"last_search_at"`
}

// GetOPEDStatus is the anime's OP/ED status.
func GetOPEDStatus(fm FileManagerInterface, backend torrents.TorrentBackend, configs *files.Config, animeID int) (OPEDStatus, error) {
	var settings files.AnimeSettings
	s, err := fm.LoadAnimeSettings(animeID)
	if err != nil {
		return OPEDStatus{}, err
	}
	if s != nil {
		settings = *s
	}
	_, queue := files.QueueOf(loadQueues(), animeID)
	out := OPEDStatus{}
	out.Enabled, out.Source = wantsOPED(configs, queue, settings)
	out.Inherited, _ = wantsOPED(configs, queue, files.AnimeSettings{})
	st, err := loadOPED()
	if err != nil {
		return OPEDStatus{}, err
	}
	if rec, ok := st.ByMedia(animeID); ok {
		out.Record = &rec
		_, in := backendGet(backend, rec.Hash)
		out.InLibrary = in || rec.Released
	}
	if saved, err := fm.LoadSavedEpisodes(); err == nil {
		out.InPack = packHasOPED(backend, saved, animeID)
	}
	if qs := searchQueueStore.Load(); qs != nil {
		if q, err := qs.Load(); err == nil {
			for _, e := range q.Entries {
				if e.MediaID != animeID || e.Reason != files.SearchReasonOPED {
					continue
				}
				out.Queued = true
				if !e.RetryAt.IsZero() {
					t := e.RetryAt
					out.NextSearchAt = &t
				}
				if !e.LastSearchAt.IsZero() {
					t := e.LastSearchAt
					out.LastSearchAt = &t
				}
			}
		}
	}
	return out, nil
}

// organizeOPED is organize for an OP/ED torrent, which has no episode record: its files get their
// final names; in one of Shoko's import folders (toShoko) the record says it was handed to Shoko,
// which the job queue asks to import it; under disable_seeding it leaves qBittorrent with its files
// kept, marked released first (releaseTorrent's order). True when done.
func organizeOPED(hash string, backend torrents.TorrentBackend, configs *files.Config, rec files.OPEDRecord, toShoko bool) bool {
	if err := backend.FinalizePlacement(hash); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Organize: failed to give the OP/ED files their final names")
		return false
	}
	// Under disable_seeding a torrent still in qBittorrent is released even when its record already
	// says so: a crash between the flag and the removal must not leave it seeding for good
	// (decisions/119). The flags are written first, and only when one isn't set yet.
	_, inSession := backend.Get(hash)
	release := configs.DisableSeeding && inSession
	mark := release && !rec.Released
	hand := toShoko && !rec.HandedToShoko
	if mark || hand {
		store := opedStore.Load()
		if store == nil {
			return true
		}
		if _, err := store.Update(func(st *files.OPEDState) error {
			for i := range st.Records {
				if strings.EqualFold(st.Records[i].Hash, hash) {
					st.Records[i].Released = st.Records[i].Released || mark
					st.Records[i].HandedToShoko = st.Records[i].HandedToShoko || hand
				}
			}
			return nil
		}); err != nil {
			logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Organize: failed to save the OP/ED record; keeping the torrent")
			return false
		}
	}
	if !release {
		return true
	}
	if err := backend.Remove(hash, true); err != nil {
		logger.Logger.Warn().Err(err).Str("hash", hash).Msg("Release: failed to remove the OP/ED torrent")
		return false
	}
	logger.Logger.Info().Str("hash", hash).Str("anime", rec.Name).Msg("Disable seeding: removed the OP/ED torrent from qBittorrent, its files kept")
	return true
}

// reconcileOPED sends the finished OP/ED torrents to organize: the ones whose files don't have
// their final names yet, and every one under disable_seeding (to release it). reconcileLibrary
// only sees torrents with episode records.
func reconcileOPED(downloaded []torrents.TorrentInfo, backend torrents.TorrentBackend, jobQueue *JobQueue, disableSeeding bool) {
	if jobQueue == nil || backend == nil || opedStore.Load() == nil {
		return
	}
	st, err := loadOPED()
	if err != nil || len(st.Records) == 0 {
		return
	}
	for _, t := range downloaded {
		if !t.Completed {
			continue
		}
		if _, ok := st.ByHash(t.Hash); !ok {
			continue
		}
		if p, ok := backend.Placement(t.Hash); disableSeeding || (ok && !p.Completed) {
			jobQueue.EnqueueOrganize(t.Hash)
		}
	}
}

// pruneOPED removes the OP/ED torrents of the anime that left the library: no episode record of
// it is left (the status deletion, the cleanup of watched episodes, a manual delete). Only a record
// that FollowsEpisodes: one taken by hand stays (decisions/121). They go
// through the torrent, as an episode's (decisions/137): qBittorrent drops it and the app deletes
// the placed files; a released one has its files deleted and its placement forgotten; a Kept one
// (removed by hand with keep_data) keeps its files. A blacklisted anime keeps its episodes, so it
// keeps these too (decisions/155). saved must be episodes.json after the pass.
func pruneOPED(backend torrents.TorrentBackend, saved []files.EpisodeStruct) {
	store := opedStore.Load()
	if store == nil || backend == nil {
		return
	}
	st, err := store.Load()
	if err != nil || len(st.Records) == 0 {
		return
	}
	inLibrary := map[int]bool{}
	for _, ep := range saved {
		inLibrary[ep.AnimeID] = true
	}
	var gone []string
	for _, rec := range st.Records {
		if !rec.FollowsEpisodes || inLibrary[rec.MediaID] {
			continue
		}
		if err := removeOPEDTorrent(backend, rec); err != nil {
			logger.Logger.Warn().Err(err).Str("hash", rec.Hash).Str("anime", rec.Name).Msg("Failed to remove the OP/ED of an anime that left the library")
			continue
		}
		gone = append(gone, strings.ToLower(rec.Hash))
		logger.Logger.Info().Str("hash", rec.Hash).Str("anime", rec.Name).Msg("Removed the creditless openings and endings of an anime that left the library")
	}
	if len(gone) == 0 {
		return
	}
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = slices.DeleteFunc(st.Records, func(r files.OPEDRecord) bool { return slices.Contains(gone, strings.ToLower(r.Hash)) })
		return nil
	}); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to save the OP/ED records")
	}
}

// removeOPEDTorrent removes one OP/ED torrent and its files (see pruneOPED). Handed to Shoko, the
// files are Shoko's and stay, as an episode's do (decisions/152): a torrent still seeding leaves as a
// keep-data delete (Kept first), a released one has its placement forgotten.
func removeOPEDTorrent(backend torrents.TorrentBackend, rec files.OPEDRecord) error {
	_, in := backend.Get(rec.Hash)
	if rec.HandedToShoko {
		if !in {
			// Released: forget the placement, as for an episode. Removed by the user with keep_data
			// (Kept) or gone otherwise: leave it (decisions/137).
			if p, ok := backend.Placement(rec.Hash); !ok || p.Kept || !rec.Released {
				return nil
			}
			return backend.ForgetPlacement(rec.Hash)
		}
		if err := backend.SetPlacementKept(rec.Hash, true); err != nil {
			return err
		}
		return backend.Remove(rec.Hash, true)
	}
	if in {
		return backend.Remove(rec.Hash, false)
	}
	p, ok := backend.Placement(rec.Hash)
	if !ok || p.Kept {
		return nil
	}
	if err := torrents.RemovePlacedFiles(p); err != nil {
		return err
	}
	return backend.ForgetPlacement(rec.Hash)
}

// unfinishedOPEDOf is the anime's OP/ED torrent while it still downloads, for the blacklist's pause
// (decisions/155); "" when there is none.
func unfinishedOPEDOf(backend torrents.TorrentBackend, animeID int) string {
	st, err := loadOPED()
	if err != nil {
		return ""
	}
	rec, ok := st.ByMedia(animeID)
	if !ok {
		return ""
	}
	t, in := backend.Get(rec.Hash)
	if !in || t.Completed || t.Status == torrents.StatusStopped {
		return ""
	}
	return strings.ToLower(t.Hash)
}
