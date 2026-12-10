package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// FOUND FILES (decisions/215)
//
// The user points the app at a folder of video files downloaded elsewhere, maybe renamed, in
// renamed folders. Names are only a hint: each file's anime is guessed from its name and its
// folders' names, the anime's torrents are found on Nyaa (the stored sweeps first, then one search
// of the search queue's budget), and a torrent ties to a file only when one of its files has
// exactly the file's length and the sampled pieces of the file hash to the torrent's own piece
// hashes (the .torrent file, torrents.Metainfo). A matched torrent is adopted where the files are:
// a placement whose files are the ones on disk, added from its .torrent file, which qBittorrent
// rechecks and seeds, and records written up front so organize neither renames nor notifies.
//
// The work runs on the search queue's worker, after the episodes' searches: a torrent the user
// named and the stored sweeps cost no search; an anime's online search takes one slot of the
// budget per Nyaa category it searches (decisions/279), and its candidates are kept for the next
// steps and scans, every one read against every file that joins later (decisions/287).

var foundStore atomic.Pointer[files.FoundStore]

// SetFoundStore sets the found_files table's store, once at start. Unset (tests, debug): nothing is scanned.
func SetFoundStore(s *files.FoundStore) { foundStore.Store(s) }

// FoundFiles is the found files' store, nil when unset.
func FoundFiles() *files.FoundStore { return foundStore.Load() }

// Errors of the found files' actions.
var (
	ErrFoundUnavailable = errors.New("found files are not set up")
	ErrFoundScanRunning = errors.New("a scan is already running")
)

const (
	// foundSamplePieces is how many pieces of a file are hashed against the torrent: the first, the
	// last and one between. qBittorrent's recheck verifies all of them once the torrent is added.
	foundSamplePieces = 3
	// foundFetchesPerStep bounds the .torrent files read in one step of the worker.
	foundFetchesPerStep = 10
	// foundSearchFresh is how long an anime's online search answers the next steps and scans.
	foundSearchFresh = 12 * time.Hour
)

// foundNyaaDownUntil is when the found files' work may ask Nyaa again, in Unix nanoseconds, after
// Nyaa failed one of its requests: the work waits queueErrorWait, as a queued search that could not
// run, and the worker's next steps go to the queue's searches. Asked again a second later it would
// take every step and starve them, and an outage is no answer about the files (decisions/215). In
// memory: a restart costs one more try.
var foundNyaaDownUntil atomic.Int64

// foundNyaaDown reports whether the found files' work is waiting out a Nyaa outage.
func foundNyaaDown(now time.Time) bool { return now.UnixNano() < foundNyaaDownUntil.Load() }

// waitOutNyaaOutage holds the found files' work back for queueErrorWait.
func waitOutNyaaOutage(now time.Time) {
	foundNyaaDownUntil.Store(now.Add(queueErrorWait).UnixNano())
	logger.Logger.Warn().Dur("retry_in", queueErrorWait).Msg("Found files: Nyaa didn't answer; the found files wait and the search queue goes first")
}

// FoundScanStatus is the running or last scan.
type FoundScanStatus struct {
	Running    bool      `json:"running"`
	Folder     string    `json:"folder,omitempty"`
	StartedAt  time.Time `json:"started_at,omitzero"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	// Added is how many video files the last scan listed (new or queued again).
	Added int    `json:"added"`
	Error string `json:"error,omitempty"`
}

var foundScan struct {
	sync.Mutex
	status FoundScanStatus
}

// FoundScanState is the running or last scan.
func FoundScanState() FoundScanStatus {
	foundScan.Lock()
	defer foundScan.Unlock()
	return foundScan.status
}

// StartFoundScan lists the video files under folder in the background: any folder, not only a
// download root, and nothing is moved. A file the app already owns is left out. shokoSvc, when
// Shoko is on, names the anime of the files it recognized (decisions/270); nil without it.
func StartFoundScan(fm FileManagerInterface, backend torrents.TorrentBackend, shokoSvc *ShokoService, folder string) error {
	store := foundStore.Load()
	if store == nil {
		return ErrFoundUnavailable
	}
	folder = filepath.Clean(folder)
	if !filepath.IsAbs(folder) {
		return fmt.Errorf("the folder must be an absolute path: %s", folder)
	}
	if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s is not a folder the app can read", folder)
	}
	foundScan.Lock()
	if foundScan.status.Running {
		foundScan.Unlock()
		return ErrFoundScanRunning
	}
	foundScan.status = FoundScanStatus{Running: true, Folder: folder, StartedAt: time.Now()}
	foundScan.Unlock()
	byShoko := func(found []files.FoundFile) map[string]foundGuess {
		cfg, err := fm.LoadConfigs()
		if err != nil {
			return nil
		}
		settings, _ := fm.LoadAllAnimeSettings()
		return shokoFoundAnime(cfg, settings, shokoSvc, found)
	}
	go func() {
		added, err := scanFoundFolder(store, fm, backend, folder, checkedAnimes(), anilistLookup, byShoko)
		foundScan.Lock()
		foundScan.status.Running = false
		foundScan.status.FinishedAt = time.Now()
		foundScan.status.Added = added
		if err != nil {
			foundScan.status.Error = err.Error()
			logger.Logger.Warn().Err(err).Str("folder", folder).Msg("Found files: the scan failed")
		} else {
			logger.Logger.Info().Str("folder", folder).Int("files", added).Msg("Found files: scan done")
		}
		foundScan.Unlock()
		WakeSearchQueue()
	}()
	return nil
}

// checkedAnimes is the last check's anime, the first names a found file is matched against.
func checkedAnimes() []anilist.MediaList {
	queueSnapshots.Lock()
	defer queueSnapshots.Unlock()
	out := make([]anilist.MediaList, 0, len(queueSnapshots.byID))
	for _, a := range queueSnapshots.byID {
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b anilist.MediaList) int { return cmp.Compare(a.Media.Id, b.Media.Id) })
	return out
}

// anilistLookup searches AniList for a title: the second place a found file's anime is looked for.
func anilistLookup(term string) []anilist.MediaSearchResult {
	results, err := anilist.SearchMedia(term, true)
	if err != nil {
		logger.Logger.Debug().Err(err).Str("term", term).Msg("Found files: the AniList search failed")
	}
	return results
}

// ownedPaths are the files the app already has: every placement's files and every record's library
// paths. A scan leaves them out.
func ownedPaths(fm FileManagerInterface, backend torrents.TorrentBackend) map[string]bool {
	owned := map[string]bool{}
	if backend != nil {
		for _, p := range backend.Placements() {
			for _, f := range p.Files {
				owned[filepath.Clean(f.Path)] = true
			}
		}
	}
	if saved, err := fm.LoadSavedEpisodes(); err == nil {
		for _, ep := range saved {
			for _, p := range ep.LibraryPaths {
				owned[filepath.Clean(p)] = true
			}
		}
	}
	return owned
}

// scanFoundFolder lists folder's video files into the store and guesses each one's anime: what
// byShoko names first (nil: none), then the names. A file listed before keeps its entry: an
// adopted one stays as it is, one the user picked the anime of keeps it, and the others are queued
// again (a scan of the same folder is "try again").
func scanFoundFolder(store *files.FoundStore, fm FileManagerInterface, backend torrents.TorrentBackend, folder string, followed []anilist.MediaList, lookup func(string) []anilist.MediaSearchResult, byShoko func([]files.FoundFile) map[string]foundGuess) (int, error) {
	owned := ownedPaths(fm, backend)
	var found []files.FoundFile
	err := filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			// An unreadable subfolder is skipped, not the whole scan.
			if d != nil && d.IsDir() && p != folder {
				return fs.SkipDir
			}
			return err
		}
		if d.IsDir() {
			if p != folder && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !nyaa.IsVideoFile(d.Name()) || owned[filepath.Clean(p)] {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() == 0 {
			return nil
		}
		found = append(found, files.FoundFile{ID: files.FoundFileID(p), Path: p, Size: info.Size(), Folder: folder})
		return nil
	})
	if err != nil {
		return 0, err
	}

	var shokoNamed map[string]foundGuess
	if byShoko != nil {
		shokoNamed = byShoko(found)
	}
	id := newAnimeIdentifier(followed, lookup)
	now := time.Now()
	for i := range found {
		if g, ok := shokoNamed[found[i].Path]; ok {
			found[i].AnimeID, found[i].AnimeName = g.id, g.name
			continue
		}
		found[i].AnimeID, found[i].AnimeName = id.identify(found[i].Path, folder)
	}
	_, err = store.Update(func(list []files.FoundFile) []files.FoundFile {
		byID := make(map[string]int, len(list))
		for i, f := range list {
			byID[f.ID] = i
		}
		for _, f := range found {
			i, ok := byID[f.ID]
			if !ok {
				f.State = files.FoundNoAnime
				if f.AnimeID != 0 {
					f.State = files.FoundWaiting
				}
				f.FoundAt, f.UpdatedAt = now, now
				list = append(list, f)
				byID[f.ID] = len(list) - 1
				continue
			}
			e := &list[i]
			if e.State == files.FoundAdopted && e.Size == f.Size {
				continue
			}
			e.Size, e.Folder = f.Size, folder
			if !e.AnimeByUser {
				e.AnimeID, e.AnimeName = f.AnimeID, f.AnimeName
			}
			e.State, e.Reason, e.OfflineTried, e.UpdatedAt = files.FoundNoAnime, "", false, now
			e.TorrentName, e.InfoHash, e.TorrentPath, e.TorrentNyaa, e.Episodes = "", "", "", 0, nil
			if e.AnimeID != 0 {
				e.State = files.FoundWaiting
			}
		}
		return list
	})
	return len(found), err
}

// animeIdentifier guesses a file's anime from names: the file's, then each folder's up to the
// scanned one. A name is matched against the last check's anime first, then against AniList's
// answers for its title, each search asked once per scan.
type animeIdentifier struct {
	followed []anilist.MediaList
	lookup   func(string) []anilist.MediaSearchResult
	searched map[string][]anilist.MediaSearchResult
}

func newAnimeIdentifier(followed []anilist.MediaList, lookup func(string) []anilist.MediaSearchResult) *animeIdentifier {
	return &animeIdentifier{followed: followed, lookup: lookup, searched: map[string][]anilist.MediaSearchResult{}}
}

func (a *animeIdentifier) identify(p, folder string) (int, string) {
	names := []string{filepath.Base(p)}
	for dir := filepath.Dir(p); ; dir = filepath.Dir(dir) {
		rel, err := filepath.Rel(folder, dir)
		if err != nil || !filepath.IsLocal(rel) && rel != "." {
			break
		}
		names = append(names, filepath.Base(dir))
		if rel == "." {
			break
		}
	}
	for _, name := range names {
		if id, title := bestTitleMatch(name, a.followedTitles()); id != 0 {
			return id, title
		}
	}
	if a.lookup == nil {
		return 0, ""
	}
	for _, name := range names {
		term := nyaa.ReleaseTitle(name)
		if len([]rune(term)) < 3 {
			continue
		}
		key := strings.ToLower(term)
		results, ok := a.searched[key]
		if !ok {
			results = a.lookup(term)
			a.searched[key] = results
		}
		var cands []foundAnimeTitles
		for _, r := range results {
			cands = append(cands, foundAnimeTitles{id: r.Id, titles: r.Title})
		}
		if id, title := bestTitleMatch(name, cands); id != 0 {
			return id, title
		}
	}
	return 0, ""
}

type foundAnimeTitles struct {
	id     int
	titles anilist.Title
}

func (a *animeIdentifier) followedTitles() []foundAnimeTitles {
	out := make([]foundAnimeTitles, 0, len(a.followed))
	for _, ml := range a.followed {
		out = append(out, foundAnimeTitles{id: ml.Media.Id, titles: ml.Media.Title})
	}
	return out
}

// bestTitleMatch is the anime one of whose titles name matches outright, the most specific title
// winning ("Sousou no Frieren 2nd Season" over "Sousou no Frieren"); 0 when none, or when two
// anime tie.
func bestTitleMatch(name string, cands []foundAnimeTitles) (int, string) {
	bestID, bestTitle, bestLen, tie := 0, "", 0, false
	for _, c := range cands {
		for _, t := range []*string{c.titles.Romaji, c.titles.English, c.titles.Native} {
			if t == nil || *t == "" {
				continue
			}
			if (nyaa.TitleSet{Titles: []string{*t}}).Verdict(name) != nyaa.MatchSure {
				continue
			}
			n := len(strings.Fields(nyaa.TitleKey(*t)))
			switch {
			case n > bestLen:
				bestID, bestTitle, bestLen, tie = c.id, displayTitle(c.titles), n, false
			case n == bestLen && c.id != bestID:
				tie = true
			}
		}
	}
	if tie {
		return 0, ""
	}
	return bestID, bestTitle
}

func displayTitle(t anilist.Title) string {
	for _, s := range []*string{t.English, t.Romaji, t.Native} {
		if s != nil && *s != "" {
			return *s
		}
	}
	return ""
}

// foundCandidate is a Nyaa upload that may hold some found files: its rounded size is all a listing
// tells.
type foundCandidate struct {
	nyaaID int
	name   string
	size   int64
	// online marks a candidate the online search brought, not a stored sweep's row: only a match of
	// one of those ends the category walk (decisions/279).
	online bool
}

// foundCandidates are an anime's candidates and which of them were read already. The candidates,
// their age and the online search's walk live in the found_candidates table too, so a restart
// within foundSearchFresh doesn't search Nyaa again; tried and unreadable stay in memory, since
// every .torrent file read is kept in nyaa-files/ and reading it again costs no request
// (decisions/271).
type foundCandidates struct {
	animeID int
	list    []foundCandidate
	// tried is, per found file (its id), the candidates read against it: a file that joins the set
	// later, or comes back to waiting through a scan, is read against every candidate too, not only
	// the ones read after it joined (decisions/287). unreadable is the candidates whose .torrent file
	// Nyaa didn't have or that didn't parse: never asked again within the set, for any file.
	tried      map[string]map[int]bool
	unreadable map[int]bool
	searchedAt time.Time
	// walked is the Nyaa categories the online search has searched, in the fallback order, and
	// matched marks a file matched by a torrent it brought. Once every candidate is read, what's left
	// is unmatched if a file matched or no category is left; otherwise the next category is searched
	// in a later slot, each category once per set (decisions/279) but for the episodes of files that
	// joined later (asked).
	walked  []string
	matched bool
	// asked is, per category walked, the episodes whose singles its searches asked for. A waiting
	// file of an episode a walked category didn't ask for has that category searched again for it,
	// in a slot of its own, before the walk goes on (decisions/287).
	asked map[string][]int
	// dirty marks a change of the list or the walk not written yet (persist).
	dirty bool
}

func newFoundCandidates(animeID int, searchedAt time.Time) *foundCandidates {
	return &foundCandidates{animeID: animeID, tried: map[string]map[int]bool{}, unreadable: map[int]bool{},
		asked: map[string][]int{}, searchedAt: searchedAt}
}

// forget drops what was read against targets: they are read against every candidate again.
func (c *foundCandidates) forget(targets []files.FoundFile) {
	for _, t := range targets {
		delete(c.tried, t.ID)
	}
}

// markTried records that cand was read against targets.
func (c *foundCandidates) markTried(nyaaID int, targets []files.FoundFile) {
	for _, t := range targets {
		if c.tried[t.ID] == nil {
			c.tried[t.ID] = map[int]bool{}
		}
		c.tried[t.ID][nyaaID] = true
	}
}

// untriedTargets are the targets cand wasn't read against yet; none for an unreadable candidate.
func (c *foundCandidates) untriedTargets(cand foundCandidate, targets []files.FoundFile) []files.FoundFile {
	if c.unreadable[cand.nyaaID] {
		return nil
	}
	var out []files.FoundFile
	for _, t := range targets {
		if !c.tried[t.ID][cand.nyaaID] {
			out = append(out, t)
		}
	}
	return out
}

// unasked is the first category walked, in the walk's order and still on, whose searches didn't ask
// for some of episodes, and those episodes; "" when every walked category asked for all of them.
func (c *foundCandidates) unasked(episodes []int, on []string) (string, []int) {
	for _, cat := range c.walked {
		if !slices.Contains(on, cat) {
			continue
		}
		var missing []int
		for _, ep := range episodes {
			if !slices.Contains(c.asked[cat], ep) {
				missing = append(missing, ep)
			}
		}
		if len(missing) > 0 {
			return cat, missing
		}
	}
	return "", nil
}

var foundSearches struct {
	sync.Mutex
	// byAnime is nil until the first use, which reads the found_candidates table.
	byAnime map[int]*foundCandidates
}

func candidatesOf(animeID int) *foundCandidates {
	foundSearches.Lock()
	defer foundSearches.Unlock()
	if foundSearches.byAnime == nil {
		foundSearches.byAnime = loadFoundCandidates(time.Now())
	}
	c := foundSearches.byAnime[animeID]
	if c == nil || time.Since(c.searchedAt) > foundSearchFresh {
		// A stale set's row is overwritten once the new one finds something, else dropped at the next
		// start (loadFoundCandidates): an empty set holds nothing worth a write.
		c = newFoundCandidates(animeID, time.Now())
		foundSearches.byAnime[animeID] = c
	}
	return c
}

// loadFoundCandidates reads the stored candidates. A set older than foundSearchFresh is dropped,
// its row too, the same rule as in memory. An unreadable table starts empty: the price is a search.
func loadFoundCandidates(now time.Time) map[int]*foundCandidates {
	out := map[int]*foundCandidates{}
	store := foundStore.Load()
	if store == nil {
		return out
	}
	stored, err := store.Candidates()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Found files: failed to read the stored candidates; their anime are searched again")
		return out
	}
	var stale []int
	for id, s := range stored {
		if now.Sub(s.SearchedAt) > foundSearchFresh {
			stale = append(stale, id)
			continue
		}
		c := newFoundCandidates(id, s.SearchedAt)
		c.walked, c.matched = s.Walked, s.Matched
		// A row from before asked had none: its walked categories ask again for the waiting files'
		// episodes once (decisions/287).
		maps.Copy(c.asked, s.Asked)
		for _, f := range s.List {
			c.list = append(c.list, foundCandidate{nyaaID: f.NyaaID, name: f.Name, size: f.Size, online: f.Online})
		}
		out[id] = c
	}
	if len(stale) > 0 {
		if err := store.DeleteCandidates(stale...); err != nil {
			logger.Logger.Warn().Err(err).Msg("Found files: failed to drop the stale candidates")
		}
	}
	return out
}

// add appends the candidates not in the set yet.
func (c *foundCandidates) add(list []foundCandidate) {
	for _, n := range list {
		if n.nyaaID > 0 && !slices.ContainsFunc(c.list, func(o foundCandidate) bool { return o.nyaaID == n.nyaaID }) {
			c.list = append(c.list, n)
			c.dirty = true
		}
	}
}

// walk records the categories an online search walked, and the episodes whose singles it asked
// for in each.
func (c *foundCandidates) walk(categories []string, episodes []int) {
	for _, cat := range categories {
		if !slices.Contains(c.walked, cat) {
			c.walked = append(c.walked, cat)
			c.dirty = true
		}
		for _, ep := range episodes {
			if !slices.Contains(c.asked[cat], ep) {
				c.asked[cat] = append(c.asked[cat], ep)
				slices.Sort(c.asked[cat])
				c.dirty = true
			}
		}
	}
}

// noteMatch records that cand matched a file: one the online search brought ends the category walk
// (decisions/279).
func (c *foundCandidates) noteMatch(cand foundCandidate) {
	if cand.online && !c.matched {
		c.matched, c.dirty = true, true
	}
}

// unmatchedReason says what a file left over was matched against: the stored sweeps and the
// categories the online search walked, no more.
func (c *foundCandidates) unmatchedReason() string {
	if len(c.walked) == 0 {
		return "no torrent of this anime in the stored daily sweeps holds a file of exactly this size and content"
	}
	what := "category"
	if len(c.walked) > 1 {
		what = "categories"
	}
	return fmt.Sprintf("no torrent of this anime in the stored daily sweeps or Nyaa's %s %s holds a file of exactly this size and content",
		strings.Join(c.walked, ", "), what)
}

// persist writes the set's row when its list or its walk changed since the last write, and nothing
// otherwise (decisions/225). A set RetryFound dropped meanwhile is not written back: the check and
// the write hold foundSearches, as RetryFound's drop and delete do.
func (c *foundCandidates) persist() {
	store := foundStore.Load()
	if store == nil || !c.dirty {
		return
	}
	foundSearches.Lock()
	defer foundSearches.Unlock()
	if foundSearches.byAnime[c.animeID] != c {
		return
	}
	rec := files.FoundCandidates{AnimeID: c.animeID, SearchedAt: c.searchedAt, Walked: c.walked, Matched: c.matched, Asked: c.asked}
	for _, f := range c.list {
		rec.List = append(rec.List, files.FoundCandidate{NyaaID: f.nyaaID, Name: f.name, Size: f.size, Online: f.online})
	}
	if err := store.PutCandidates(rec); err != nil {
		logger.Logger.Warn().Err(err).Msg("Found files: failed to save the candidates")
		return
	}
	c.dirty = false
}

// sizeTolerance is how far a size Nyaa shows ("1.4 GiB", one decimal) can be from the exact one.
func sizeTolerance(size int64) int64 {
	unit := int64(1)
	for unit < 1<<40 && unit*1024 <= size {
		unit *= 1024
	}
	return unit/20 + unit/500 + 1
}

// candidateScore orders the candidates to read: a size within rounding of one file first (a
// single-episode torrent), then the packs by how close they are to all the files together. ok is
// false for a candidate too small to hold any of them. An unknown size goes last.
func candidateScore(c foundCandidate, targets []files.FoundFile) (float64, bool) {
	if c.size <= 0 {
		return math.MaxFloat64, true
	}
	tol := sizeTolerance(c.size)
	var sum int64
	fits := false
	for _, t := range targets {
		sum += t.Size
		if abs64(c.size-t.Size) <= tol {
			return 0, true
		}
		if c.size+tol >= t.Size {
			fits = true
		}
	}
	if !fits || sum == 0 {
		return 0, false
	}
	return 1 + float64(abs64(c.size-sum))/float64(sum), true
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// foundPair is a found file and the torrent file it is.
type foundPair struct {
	found files.FoundFile
	file  torrents.MetaFile
}

// pairFoundFiles ties targets to meta's files: the same exact length, and every sampled piece of
// the file on disk hashing to the torrent's. A file no whole piece lies inside proves nothing and
// is left out.
func pairFoundFiles(meta torrents.Metainfo, targets []files.FoundFile) []foundPair {
	byLen := map[int64][]torrents.MetaFile{}
	for _, f := range meta.RealFiles() {
		byLen[f.Length] = append(byLen[f.Length], f)
	}
	used := map[string]bool{}
	var out []foundPair
	for _, t := range targets {
		for _, mf := range byLen[t.Size] {
			if used[mf.Path] {
				continue
			}
			checked, ok, err := meta.VerifySample(mf, t.Path, foundSamplePieces)
			if err != nil {
				logger.Logger.Debug().Err(err).Str("path", t.Path).Msg("Found files: could not read the file to verify it")
				break
			}
			if ok && checked > 0 {
				used[mf.Path] = true
				out = append(out, foundPair{found: t, file: mf})
				break
			}
		}
	}
	return out
}

// foundStep does the next piece of the found files' work and reports whether there was any. With
// slot false it does only what costs no search: a torrent the user named, the stored sweeps, the
// candidates of a search already made. With slot true it may run one anime's online search, the
// search queue's next slot being this one.
func foundStep(ctx context.Context, p StartLoopPayload, configs *files.Config, slot bool) bool {
	store := foundStore.Load()
	if store == nil || p.Backend == nil || foundNyaaDown(time.Now()) {
		return false
	}
	list, err := store.All()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Found files: failed to read the found files")
		return false
	}
	waiting := func(animeID int) []files.FoundFile {
		var out []files.FoundFile
		for _, f := range list {
			if f.State == files.FoundWaiting && f.AnimeID == animeID {
				out = append(out, f)
			}
		}
		return out
	}

	// A torrent the user named for a file.
	for _, f := range list {
		if f.State != files.FoundWaiting || f.NyaaID <= 0 || f.AnimeID == 0 {
			continue
		}
		ml, ok := foundMedia(store, f.AnimeID, waiting(f.AnimeID))
		if !ok {
			return true
		}
		named := newFoundCandidates(f.AnimeID, time.Time{})
		named.list = []foundCandidate{{nyaaID: f.NyaaID}}
		left, nyaaDown := matchFoundCandidates(ctx, p, configs, ml, waiting(f.AnimeID), named, 1)
		if nyaaDown {
			return false
		}
		if slices.ContainsFunc(left, func(l files.FoundFile) bool { return l.ID == f.ID }) {
			setFoundState(store, []files.FoundFile{f}, files.FoundUnmatched,
				fmt.Sprintf("Nyaa upload %d holds no file of exactly this size and content", f.NyaaID))
		}
		return true
	}

	// One anime at a time, in the order its files were found.
	var order []int
	for _, f := range list {
		if f.State == files.FoundWaiting && f.AnimeID != 0 && !slices.Contains(order, f.AnimeID) {
			order = append(order, f.AnimeID)
		}
	}
	for _, animeID := range order {
		targets := waiting(animeID)
		cands := candidatesOf(animeID)
		if slices.ContainsFunc(targets, func(f files.FoundFile) bool { return !f.OfflineTried }) {
			// The stored sweeps first: they cost nothing.
			ml, ok := foundMedia(store, animeID, targets)
			if !ok {
				return true
			}
			// A file just back to waiting (a new scan of its folder, Set anime) is read against every
			// candidate again, from the kept .torrent files: a scan of the folder retries it for real
			// (decisions/287).
			cands.forget(slices.DeleteFunc(slices.Clone(targets), func(f files.FoundFile) bool { return f.OfflineTried }))
			cands.add(sweepCandidates(ml))
			cands.persist()
			left, nyaaDown := matchFoundCandidates(ctx, p, configs, ml, targets, cands, foundFetchesPerStep)
			cands.persist()
			markOfflineTried(store, left)
			return !nyaaDown
		}
		if untried(cands, targets) {
			ml, ok := foundMedia(store, animeID, targets)
			if !ok {
				return true
			}
			_, nyaaDown := matchFoundCandidates(ctx, p, configs, ml, targets, cands, foundFetchesPerStep)
			cands.persist()
			return !nyaaDown
		}
		// Every candidate is read against every file. A walked category that never asked for the
		// singles of a waiting file's episode (a file that joined the set later) is searched again for
		// them first, one category per slot, in the walk's order (decisions/287).
		var ml anilist.MediaList
		haveMedia := false
		episodes := foundFileEpisodes(targets)
		search, searchEpisodes := cands.unasked(episodes, foundCategoriesOn(configs, animeID))
		if search != "" {
			if ml, haveMedia = foundMedia(store, animeID, targets); !haveMedia {
				return true
			}
			if isAnimeMovie(ml) {
				// A movie's search keeps its rows whatever the episode: there is nothing more to ask.
				search = ""
			}
		}
		var categories []string
		if search != "" {
			categories = []string{search}
		} else {
			// The walk goes on to the next category only while nothing it brought matched a file and a
			// category is left (decisions/279).
			categories, searchEpisodes = foundCategoriesLeft(configs, animeID, cands.walked), episodes
			if cands.matched || len(categories) == 0 {
				setFoundState(store, targets, files.FoundUnmatched, cands.unmatchedReason())
				return true
			}
		}
		if !slot {
			continue
		}
		if !haveMedia {
			if ml, haveMedia = foundMedia(store, animeID, targets); !haveMedia {
				return true
			}
		}
		results, walked, answered := searchFoundAnime(configs, ml, searchEpisodes, categories)
		if s := searchQueueStore.Load(); s != nil {
			if _, err := s.Update(func(st *files.SearchQueueState) { spendSearchSlot(st, configs, time.Now()) }); err != nil {
				logger.Logger.Warn().Err(err).Msg("Failed to save the search queue")
			}
		}
		cands.add(results)
		// The categories Nyaa answered for are walked even when a later one went unanswered: the next
		// search starts at the one that wasn't.
		cands.walk(walked, searchEpisodes)
		if !answered {
			// What Nyaa didn't answer is unknown, not "no torrent holds the files": the search runs
			// again after the wait.
			cands.persist()
			waitOutNyaaOutage(time.Now())
			return false
		}
		cands.persist()
		logger.Logger.Info().Str("anime", getAnimeTitleSafe(ml)).Strs("categories", walked).Ints("episodes", searchEpisodes).
			Int("candidates", len(results)).Int("files", len(targets)).Msg("Found files: searched Nyaa for the anime's torrents")
		_, nyaaDown := matchFoundCandidates(ctx, p, configs, ml, targets, cands, foundFetchesPerStep)
		cands.persist()
		return !nyaaDown
	}
	return false
}

// untried reports a candidate left to read against one of targets that could hold it.
func untried(c *foundCandidates, targets []files.FoundFile) bool {
	for _, cand := range c.list {
		if pending := c.untriedTargets(cand, targets); len(pending) > 0 {
			if _, ok := candidateScore(cand, pending); ok {
				return true
			}
		}
	}
	return false
}

// foundMedia is the anime's AniList entry. An anime AniList doesn't know any more fails its files.
func foundMedia(store *files.FoundStore, animeID int, targets []files.FoundFile) (anilist.MediaList, bool) {
	if ml, ok := snapshotOf(animeID); ok {
		return ml, true
	}
	ml, err := anilist.GetMediaByID(animeID, anilist.PriorityCritical)
	if ml == nil {
		if err == nil {
			setFoundState(store, targets, files.FoundFailed, fmt.Sprintf("anime %d does not exist on AniList", animeID))
		}
		// AniList unreachable: the files wait for the next step.
		return anilist.MediaList{}, false
	}
	return *ml, true
}

// sweepCandidates are the stored sweeps' rows whose name is the anime's (decisions/190).
func sweepCandidates(ml anilist.MediaList) []foundCandidate {
	s := sweepStore.Load()
	if s == nil {
		return nil
	}
	rows, _, err := s.All()
	if err != nil {
		return nil
	}
	set := animeNames(ml.Media, nil).titleSet(ml.Media.Title)
	var out []foundCandidate
	for _, r := range animeRows(rows) {
		if set.Verdict(r.Name) == nyaa.MatchNone {
			continue
		}
		out = append(out, foundCandidate{nyaaID: int(r.ID), name: r.Name, size: r.Size})
	}
	return out
}

// searchFoundAnime is the anime's online search in its download queue's categories, and whether Nyaa
// answered every category it walked. Every release of the anime counts as found for the category
// walk: the pack ceiling, the seeders floor and the anime's filters say what to download, and
// matching files already on disk downloads nothing (decisions/269). Judged by them, a category
// whose only releases were over the ceiling was passed over, and its packs never became candidates.
// The release ignore list doesn't apply either: a [Raw] or [Dub] release can be the user's file
// (decisions/288).
//
// episodes are the files' own episode numbers (foundFileEpisodes): the one anime search keeps the
// single-episode releases of those, as the check's does for the episodes it wants. Only its packs
// count, toward the pagination floor and as found for the walk, so it reads the pages and the
// categories it read for the packs alone, and the singles of each category walked come along
// (decisions/278).
//
// It walks only the categories of left, from the first, and returns the ones Nyaa answered for:
// those not walked yet (foundCategoriesLeft), the set's walk going on from there in a later slot when
// nothing they brought matches a file, each category searched once per set (decisions/279); or one
// category walked already, asked for the episodes of files that joined the set later
// (decisions/287). Never empty here.
func searchFoundAnime(configs *files.Config, ml anilist.MediaList, episodes []int, left []string) (found []foundCandidate, walked []string, answered bool) {
	_, queue := files.QueueOf(loadQueues(), ml.Media.Id)
	fallback := queueFallbackFor(configs, queue, nil).anyRow()
	fallback.sections.Categories = left
	fallback.noIgnoreList = true
	unanswered := false
	fallback.unanswered = &unanswered
	fallback.walked = &walked
	movie := isAnimeMovie(ml)
	fallback.packsOnly = !movie
	searcher := defaultNyaaSearcherFor(fallback, nil)
	var results []nyaa.TorrentResult
	if movie {
		results = searcher.searchMovie(ml.Media.Title, ml.Media.Format == anilist.MediaFormatMovie)
	} else {
		results = searcher.searchAnime(ml.Media, episodes)
	}
	found = make([]foundCandidate, 0, len(results))
	for _, r := range results {
		if id := nyaa.ParseNyaaID(r.DetailURL); id > 0 {
			found = append(found, foundCandidate{nyaaID: id, name: r.Name, size: r.Size, online: true})
		}
	}
	return found, walked, !unanswered
}

// foundCategoriesOn is the anime's download queue's Nyaa categories, in the fallback order.
func foundCategoriesOn(configs *files.Config, animeID int) []string {
	_, queue := files.QueueOf(loadQueues(), animeID)
	return searchSections(configs, queue).Normalized().Categories
}

// foundCategoriesLeft is foundCategoriesOn without the categories walked holds already.
func foundCategoriesLeft(configs *files.Config, animeID int, walked []string) []string {
	return slices.DeleteFunc(foundCategoriesOn(configs, animeID), func(c string) bool { return slices.Contains(walked, c) })
}

// foundFileEpisodes are the episode numbers targets' own names give, each once, in order. A renamed
// file whose name gives none adds nothing: its torrent can still be a pack.
func foundFileEpisodes(targets []files.FoundFile) []int {
	var out []int
	for _, t := range targets {
		if n := nyaa.ExtractEpisodeNumber(filepath.Base(t.Path)); n != nil && !slices.Contains(out, *n) {
			out = append(out, *n)
		}
	}
	slices.Sort(out)
	return out
}

// matchFoundCandidates reads up to limit of set's candidates not read yet against one of targets,
// best first, and adopts each torrent that holds some of targets, noting the match in set
// (noteMatch). A candidate is read against every target still unmatched, and a target joining
// later is read against the candidates read before it joined: their .torrent files are kept, so
// that costs no request (decisions/287). It returns the targets still unmatched, and nyaaDown when
// it stopped because Nyaa didn't answer a .torrent file: the found files' work then waits
// (waitOutNyaaOutage), and the candidates not read stay untried. A library that fails the gate at
// an adoption stops it the same way, the matched files left untried for that candidate
// (decisions/284).
func matchFoundCandidates(ctx context.Context, p StartLoopPayload, configs *files.Config, ml anilist.MediaList, targets []files.FoundFile, set *foundCandidates, limit int) (left []files.FoundFile, nyaaDown bool) {
	store := foundStore.Load()
	type scored struct {
		c     foundCandidate
		score float64
	}
	var order []scored
	for _, c := range set.list {
		pending := set.untriedTargets(c, targets)
		if len(pending) == 0 {
			continue
		}
		// Scored against the files it wasn't read against: a late file's single comes first.
		if s, ok := candidateScore(c, pending); ok {
			order = append(order, scored{c, s})
		}
	}
	slices.SortStableFunc(order, func(a, b scored) int { return cmp.Compare(a.score, b.score) })
	left = slices.Clone(targets)
	for i := 0; i < len(order) && i < limit && len(left) > 0; i++ {
		c := order[i].c
		data, err := nyaa.FetchTorrentMetafile(c.nyaaID)
		if errors.Is(err, nyaa.ErrNyaaUnavailable) {
			logger.Logger.Debug().Err(err).Int("nyaa_id", c.nyaaID).Msg("Found files: no answer from Nyaa for a torrent file")
			waitOutNyaaOutage(time.Now())
			return left, true
		}
		if err != nil {
			logger.Logger.Debug().Err(err).Int("nyaa_id", c.nyaaID).Msg("Found files: no torrent file")
			set.unreadable[c.nyaaID] = true
			continue
		}
		meta, err := torrents.ParseMetainfo(data)
		if err != nil {
			logger.Logger.Debug().Err(err).Int("nyaa_id", c.nyaaID).Msg("Found files: unreadable torrent file")
			set.unreadable[c.nyaaID] = true
			continue
		}
		set.markTried(c.nyaaID, left)
		pairs := pairFoundFiles(meta, left)
		if len(pairs) == 0 {
			continue
		}
		set.noteMatch(c)
		episodes, err := adoptFound(ctx, p, configs, ml, meta, data, c.nyaaID, pairs)
		matched := make([]files.FoundFile, len(pairs))
		for k, pr := range pairs {
			matched[k] = pr.found
		}
		if errors.Is(err, ErrLibraryUnavailable) {
			// The library went while the adoption waited for a check: nothing is recorded, the files
			// stay waiting and are read against this candidate again once it is back (decisions/284).
			set.forget(matched)
			return left, true
		}
		recordFoundMatch(store, pairs, meta, c.nyaaID, episodes, err)
		left = slices.DeleteFunc(left, func(f files.FoundFile) bool {
			return slices.ContainsFunc(matched, func(m files.FoundFile) bool { return m.ID == f.ID })
		})
	}
	return left, false
}

// errAlreadyHave is a matched torrent whose episodes the app has from another download.
var errAlreadyHave = errors.New("the app already has these episodes from another download")

// adoptFound adopts a matched torrent where its files are: records first, a placement mapping its
// files to the ones on disk (the others never download), then the torrent from its .torrent file,
// which qBittorrent rechecks and seeds. It returns each pair's episode (0 for none).
func adoptFound(ctx context.Context, p StartLoopPayload, configs *files.Config, ml anilist.MediaList, meta torrents.Metainfo, data []byte, nyaaID int, pairs []foundPair) (map[string]int, error) {
	backend := p.Backend
	hash := meta.InfoHash
	if _, ok := backend.Placement(hash); ok {
		return nil, errors.New("the app already has this torrent")
	}
	if _, ok := backend.Get(hash); ok {
		return nil, errors.New("this torrent is already in qBittorrent")
	}
	if sees, err := backend.SeesFile(pairs[0].found.Path); err != nil {
		return nil, fmt.Errorf("could not ask qBittorrent: %w", err)
	} else if !sees {
		return nil, fmt.Errorf("qBittorrent does not see %s; map the folder in the qBittorrent path map", filepath.Dir(pairs[0].found.Path))
	}

	common := filepath.Dir(pairs[0].found.Path)
	for _, pr := range pairs[1:] {
		common = commonDir(common, filepath.Dir(pr.found.Path))
	}
	root := filepath.Dir(common)
	if root == common {
		return nil, fmt.Errorf("the files sit at the top of the disk (%s)", common)
	}
	existing := make(map[string]string, len(pairs))
	for _, pr := range pairs {
		rel, err := filepath.Rel(root, pr.found.Path)
		if err != nil {
			return nil, err
		}
		existing[pr.file.Path] = filepath.ToSlash(rel)
	}

	title := getAnimeTitleSafe(ml)
	series := lookupSeries(ml.Media.Id)
	target := torrentTarget{anime: ml, series: series}
	videos := 0
	for _, f := range meta.RealFiles() {
		if nyaa.IsVideoFile(f.Path) {
			videos++
		}
	}
	req := torrents.PlacementRequest{
		Hash:       hash,
		SeriesDir:  filepath.Base(common),
		SeriesName: title,
		// No SeriesID: the folder is the user's, so it never names the series' next downloads
		// (pinSeriesDir) nor picks their root (rootOrder).
		Existing: existing,
	}
	// Inside the library itself, the root stays implicit like every library placement's, so a moved
	// library keeps it (decisions/154); anywhere else it is the files' own folder's parent.
	if filepath.Clean(root) != filepath.Clean(configs.CompletedAnimePath) {
		req.RootPath = root
	}
	switch {
	case isAnimeMovie(ml):
		req.Kind = torrents.PlacementMovie
	case videos > 1:
		req.Kind = torrents.PlacementPack
	default:
		req.Kind = torrents.PlacementEpisode
		req.Season = seasonNumber(target)
	}

	offset := 0
	if series != nil {
		offset = series.Offset
	}
	episodes := foundEpisodes(ml, offset, pairs)
	unlock, ok := holdCheckLock(ctx)
	if !ok {
		return nil, ctx.Err()
	}
	defer unlock()
	// The wait for a check can outlast the library: the worker's look found it, but an adoption
	// writes records only the check follows, and a missing library stops the check (decisions/284).
	if err := LibraryReady(configs, p.Backend); err != nil {
		return nil, err
	}
	saved, err := p.FileManager.LoadSavedEpisodes()
	if err != nil {
		return nil, err
	}
	have := map[files.EpisodeKey]bool{}
	for _, ep := range saved {
		have[ep.Key()] = true
	}
	var numbers []int
	for _, n := range episodes {
		if n > 0 && !have[files.EpisodeKey{AnimeID: ml.Media.Id, Episode: n}] && !slices.Contains(numbers, n) {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)
	if len(numbers) == 0 {
		if len(episodes) == 0 || !slices.ContainsFunc(mapValues(episodes), func(n int) bool { return n > 0 }) {
			return episodes, errors.New("matched, but no episode number could be read from the torrent's file names")
		}
		return episodes, errAlreadyHave
	}

	var library []string
	for _, pr := range pairs {
		if nyaa.IsVideoFile(pr.file.Path) {
			library = append(library, pr.found.Path)
		}
	}
	slices.Sort(library)
	season, _ := seasonPartOf(ml.Media)
	total := mediaTotalEpisodes(ml)
	batch := len(numbers) > 1 || req.Kind == torrents.PlacementPack
	now := time.Now()
	records := make([]files.EpisodeStruct, 0, len(numbers))
	for _, n := range numbers {
		rec := files.EpisodeStruct{
			AnimeID:            ml.Media.Id,
			AnimeTotalEpisodes: total,
			AnimeName:          title,
			EpisodeHash:        hash,
			EpisodeName:        fmt.Sprintf("%s - Episode %d", title, n),
			EpisodeNumber:      n,
			DownloadDate:       now,
			TorrentSize:        meta.TotalLength(),
			LibraryPaths:       library,
			DirectLibrary:      true,
			Found:              true,
			AnimeSeason:        season,
			SeriesOffset:       offset,
		}
		if batch {
			rec.IsBatch = true
			rec.BatchStart, rec.BatchEnd = numbers[0], numbers[len(numbers)-1]
			rec.EpisodeName = packDisplayName(title, rec.BatchStart, rec.BatchEnd)
		}
		records = append(records, rec)
	}

	if err := backend.SetPlacement(req); err != nil {
		return nil, fmt.Errorf("failed to place the torrent: %w", err)
	}
	if _, err := backend.AddMetafile(data); err != nil {
		_ = backend.ForgetPlacement(hash)
		return nil, fmt.Errorf("qBittorrent did not add the torrent: %w", err)
	}
	if err := p.FileManager.UpsertEpisodes(records); err != nil {
		// The torrent leaves, the files stay: keepData, whatever keep_found_files says.
		_ = backend.Remove(hash, true)
		_ = backend.ForgetPlacement(hash)
		return nil, fmt.Errorf("failed to save the episodes: %w", err)
	}
	// What the torrent was, for the anime page's card (decisions/150).
	recordRelease(hash, nyaa.TorrentResult{Name: meta.Name, DetailURL: nyaa.ViewURL(nyaaID), Size: meta.TotalLength()},
		files.ReleaseOriginFound, ml.Media.Id, numbers...)
	logger.Logger.Info().Str("anime", title).Str("torrent", meta.Name).Str("hash", hash).Ints("episodes", numbers).
		Int("files", len(pairs)).Msg("Found files: adopted a torrent from files on disk")
	return episodes, nil
}

func mapValues(m map[string]int) []int {
	out := make([]int, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// foundEpisodes reads each pair's episode from the torrent's own file names, which no rename
// touched: the way a pack's files map to episodes (nyaa.FilesInPackWindow, decisions/116), else the
// number in the name. A movie is episode 1.
func foundEpisodes(ml anilist.MediaList, offset int, pairs []foundPair) map[string]int {
	out := map[string]int{}
	var videos []string
	for _, pr := range pairs {
		if nyaa.IsVideoFile(pr.file.Path) {
			videos = append(videos, pr.file.Path)
		}
	}
	if isAnimeMovie(ml) {
		for _, v := range videos {
			out[v] = 1
		}
		return out
	}
	total := mediaTotalEpisodes(ml)
	season, _ := seasonPartOf(ml.Media)
	window := nyaa.FilesInPackWindow(videos, offset, total, season)
	for _, v := range videos {
		n, ok := window[v]
		if !ok {
			if num := nyaa.ExtractEpisodeNumber(path.Base(v)); num != nil {
				n = *num
				if offset > 0 && n > offset {
					n -= offset
				}
			}
		}
		if n <= 0 || (total > 0 && n > total) {
			n = 0
		}
		out[v] = n
	}
	return out
}

// commonDir is the deepest folder holding both a and b.
func commonDir(a, b string) string {
	for {
		rel, err := filepath.Rel(a, b)
		if err == nil && (rel == "." || filepath.IsLocal(rel)) {
			return a
		}
		parent := filepath.Dir(a)
		if parent == a {
			return a
		}
		a = parent
	}
}

// recordFoundMatch writes a matched torrent into the store: adopted, or failed with why.
func recordFoundMatch(store *files.FoundStore, pairs []foundPair, meta torrents.Metainfo, nyaaID int, episodes map[string]int, adoptErr error) {
	byID := make(map[string]foundPair, len(pairs))
	for _, pr := range pairs {
		byID[pr.found.ID] = pr
	}
	now := time.Now()
	if _, err := store.Update(func(list []files.FoundFile) []files.FoundFile {
		for i := range list {
			pr, ok := byID[list[i].ID]
			if !ok {
				continue
			}
			e := &list[i]
			e.TorrentName, e.InfoHash, e.TorrentPath, e.TorrentNyaa = meta.Name, meta.InfoHash, pr.file.Path, nyaaID
			e.Episodes = nil
			if n := episodes[pr.file.Path]; n > 0 {
				e.Episodes = []int{n}
			}
			e.UpdatedAt = now
			if adoptErr != nil {
				e.State, e.Reason = files.FoundFailed, adoptErr.Error()
				continue
			}
			e.State, e.Reason = files.FoundAdopted, ""
		}
		return list
	}); err != nil {
		logger.Logger.Warn().Err(err).Msg("Found files: failed to save the found files")
	}
}

// setFoundState sets targets' state and reason.
func setFoundState(store *files.FoundStore, targets []files.FoundFile, state, reason string) {
	ids := make(map[string]bool, len(targets))
	for _, t := range targets {
		ids[t.ID] = true
	}
	now := time.Now()
	if _, err := store.Update(func(list []files.FoundFile) []files.FoundFile {
		for i := range list {
			if ids[list[i].ID] {
				list[i].State, list[i].Reason, list[i].UpdatedAt = state, reason, now
			}
		}
		return list
	}); err != nil {
		logger.Logger.Warn().Err(err).Msg("Found files: failed to save the found files")
	}
}

// markOfflineTried marks the files the stored sweeps didn't match: their anime's next step is
// online.
func markOfflineTried(store *files.FoundStore, left []files.FoundFile) {
	ids := make(map[string]bool, len(left))
	for _, t := range left {
		ids[t.ID] = true
	}
	if _, err := store.Update(func(list []files.FoundFile) []files.FoundFile {
		for i := range list {
			if ids[list[i].ID] && list[i].State == files.FoundWaiting {
				list[i].OfflineTried = true
			}
		}
		return list
	}); err != nil {
		logger.Logger.Warn().Err(err).Msg("Found files: failed to save the found files")
	}
}

// SetFoundAnime sets the anime of a found file by hand, and of every other file in its folder that
// isn't adopted when sameFolder; they wait for their search.
func SetFoundAnime(id string, animeID int, sameFolder bool) (files.FoundFile, error) {
	store := foundStore.Load()
	if store == nil {
		return files.FoundFile{}, ErrFoundUnavailable
	}
	target, err := store.Get(id)
	if err != nil {
		return files.FoundFile{}, err
	}
	animeName, err := foundAnimeTitle(animeID)
	if err != nil {
		return files.FoundFile{}, err
	}
	dir := filepath.Dir(target.Path)
	now := time.Now()
	var out files.FoundFile
	_, err = store.Update(func(list []files.FoundFile) []files.FoundFile {
		for i := range list {
			e := &list[i]
			if e.ID != id && (!sameFolder || filepath.Dir(e.Path) != dir || e.State == files.FoundAdopted) {
				continue
			}
			e.AnimeID, e.AnimeName, e.AnimeByUser = animeID, animeName, true
			e.State, e.Reason, e.OfflineTried, e.NyaaID, e.UpdatedAt = files.FoundWaiting, "", false, 0, now
			if e.ID == id {
				out = *e
			}
		}
		return list
	})
	WakeSearchQueue()
	return out, err
}

// ErrFoundAnimeUnknown is an anime id AniList doesn't know.
var ErrFoundAnimeUnknown = errors.New("AniList has no anime with that id")

// foundAnimeTitle is the anime's title for the list: from the last check, else AniList.
func foundAnimeTitle(animeID int) (string, error) {
	if ml, ok := snapshotOf(animeID); ok {
		return getAnimeTitleSafe(ml), nil
	}
	ml, err := anilist.GetMediaByID(animeID, anilist.PriorityCritical)
	if ml == nil {
		if err == nil {
			err = ErrFoundAnimeUnknown
		}
		return "", err
	}
	return getAnimeTitleSafe(*ml), nil
}

// SetFoundTorrent names the Nyaa upload a found file came from: the next step tries it alone.
func SetFoundTorrent(id string, nyaaID int) (files.FoundFile, error) {
	store := foundStore.Load()
	if store == nil {
		return files.FoundFile{}, ErrFoundUnavailable
	}
	out, err := store.Edit(id, func(f *files.FoundFile) error {
		if f.State == files.FoundAdopted {
			return errors.New("the file is adopted already")
		}
		if f.AnimeID == 0 {
			return errors.New("pick the file's anime first")
		}
		f.NyaaID, f.State, f.Reason = nyaaID, files.FoundWaiting, ""
		return nil
	})
	WakeSearchQueue()
	return out, err
}

// RetryFound queues an unmatched or failed file again. Its anime's candidates are read again from
// a new search.
func RetryFound(id string) (files.FoundFile, error) {
	store := foundStore.Load()
	if store == nil {
		return files.FoundFile{}, ErrFoundUnavailable
	}
	out, err := store.Edit(id, func(f *files.FoundFile) error {
		switch {
		case f.State == files.FoundAdopted:
			return errors.New("the file is adopted already")
		case f.AnimeID == 0:
			return errors.New("pick the file's anime first")
		}
		f.State, f.Reason, f.OfflineTried = files.FoundWaiting, "", false
		return nil
	})
	if err == nil {
		// The stored set too, or a restart would bring it back instead of the new search; under the
		// lock, so a persist of the old set can't write it back in between.
		foundSearches.Lock()
		delete(foundSearches.byAnime, out.AnimeID)
		if err := store.DeleteCandidates(out.AnimeID); err != nil {
			logger.Logger.Warn().Err(err).Msg("Found files: failed to drop the anime's stored candidates")
		}
		foundSearches.Unlock()
		WakeSearchQueue()
	}
	return out, err
}
