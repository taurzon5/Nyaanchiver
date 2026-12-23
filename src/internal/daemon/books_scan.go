package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/kitsu"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// The daily scan (book_daily_scan; the books spec, section 9, "the firehose"; decisions/291): once
// per daily sweep, the sweep's new English Literature uploads that pass the scan's filters are
// downloaded, whatever title they are, each into a folder named after its title. It is independent of
// the followed titles (decisions/296): it follows none, and leaves their releases to matchSweptBooks and
// the search queue, which take them by the title's own rules whether the scan is on or not. Only what
// those would miss it files under the title itself: a release only Kitsu shows to be the title's, and
// all of them with book_sweep_literature off. It runs in the
// book check, under the check lock, and reads no Nyaa listing of its own: only the file list of each
// release it judges. What it judged is saved in one row (book_scan) with the sweep it read, so a
// sweep is never judged twice, restarts included.

// bookScanStore is the book_scan table, set once at start (SetBookScanStore). Unset (tests, debug):
// no scan runs.
var bookScanStore atomic.Pointer[files.BookScanStore]

// SetBookScanStore is called once by the daemon's main.
func SetBookScanStore(s *files.BookScanStore) { bookScanStore.Store(s) }

// bookScanRetry is how long a scan that couldn't read Nyaa or search AniList waits before judging
// the same sweep again; bookScanRetryWindow is how long after the sweep it keeps trying before it
// saves the failures and moves on, so a release whose page is gone isn't retried forever.
const (
	bookScanRetry       = 30 * time.Minute
	bookScanRetryWindow = 6 * time.Hour
)

// bookScanWaitUntil is when a scan that has to try again may run (unix nanoseconds).
var bookScanWaitUntil atomic.Int64

// bookScanRetrying is the verdicts of a scan that has to judge its sweep again, for the page: kept
// in memory, so a failing sweep doesn't rewrite the saved row every bookScanRetry (decisions/225).
// Cleared once a scan is saved.
var bookScanRetrying atomic.Pointer[files.BookScan]

// bookScanSearch is the scan's AniList search; the tests swap it, and bookFileList.
var bookScanSearch = anilist.SearchBooks

// scanDailyBooks judges the uploads of the sweeps read since the last scan, once a books folder is
// there. The first scan judges the newest sweep only: older uploads are a past scan's job.
func scanDailyBooks(configs *files.Config, backend torrents.TorrentBackend, titles []bookTitleState, now time.Time) {
	if !configs.BookDailyScan {
		return
	}
	sweeps, scans := sweepStore.Load(), bookScanStore.Load()
	if sweeps == nil || scans == nil || backend == nil || bookDownloadStore.Load() == nil {
		return
	}
	last, err := sweeps.Last()
	if err != nil || last == nil {
		return
	}
	prev, err := scans.Load()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Daily book scan: failed to read the last scan; trying at the next check")
		return
	}
	if !last.ReadAt.After(prev.SweepReadAt) || now.UnixNano() < bookScanWaitUntil.Load() {
		return
	}
	if scanFoldersAway(configs) != nil {
		return // nothing is judged until the books folders are there
	}
	since := last.ReadAt
	if !prev.SweepReadAt.IsZero() {
		since = prev.SweepReadAt.Add(time.Nanosecond)
	}
	rows, _, err := sweeps.Recent(since)
	if err != nil {
		return
	}
	var lit []nyaa.Row
	for _, r := range rows {
		if r.Category == nyaa.LiteratureEnglish {
			lit = append(lit, r)
		}
	}
	// A retry of the same sweep keeps what the try before settled and judges only what failed.
	var settled map[int]files.BookScanRelease
	if try := bookScanRetrying.Load(); try != nil && try.SweepReadAt.Equal(last.ReadAt) {
		settled = map[int]files.BookScanRelease{}
		for _, r := range try.Releases {
			if r.Verdict != files.BookScanFailed {
				settled[r.NyaaID] = r
			}
		}
	}
	scan, retry, folderGone := judgeBookScanKeeping(configs, backend, titles, lit, settled)
	scan.At = now
	scan.SweepReadAt = last.ReadAt
	// A books folder that went away mid-scan keeps the mark however long it stays away: the gate
	// waits for it, as for one away before the scan (decisions/291).
	if retry && (folderGone || now.Sub(last.ReadAt) < bookScanRetryWindow) {
		// Not saved: the mark stays and the same sweep is judged again. The page shows this try.
		bookScanRetrying.Store(&scan)
		bookScanWaitUntil.Store(now.Add(bookScanRetry).UnixNano())
	} else {
		bookScanRetrying.Store(nil)
		if err := scans.Save(scan); err != nil {
			logger.Logger.Warn().Err(err).Msg("Daily book scan: failed to save what it judged")
		}
	}
	taken := 0
	for _, r := range scan.Releases {
		if r.Verdict == files.BookScanTaken {
			taken++
		}
	}
	logger.Logger.Info().Int("uploads", len(scan.Releases)).Int("taken", taken).Bool("retry", retry).
		Msg("Daily book scan judged the sweep's Literature uploads")
}

// scanItem is one release the scan judges, and what it made of it.
type scanItem struct {
	cand nyaa.BookCandidate
	out  files.BookScanRelease
}

// scanGroup is the releases of one title: a followed one, one AniList knows, or one known only by
// its name (media.Id 0).
type scanGroup struct {
	state bookTitleState
	// unfollowed says the title is AniList's match and nobody follows it.
	unfollowed bool
	items      []*scanItem
}

// judgeBookScan judges rows, newest sweep's included, and adds what passes. retry says a release
// couldn't be judged for now (Nyaa's file list or AniList couldn't be read).
func judgeBookScan(configs *files.Config, backend torrents.TorrentBackend, titles []bookTitleState, rows []nyaa.Row) (files.BookScan, bool) {
	scan, retry, _ := judgeBookScanKeeping(configs, backend, titles, rows, nil)
	return scan, retry
}

// judgeBookScanKeeping is judgeBookScan keeping the settled verdicts of a try before. folderGone
// says the scan stopped because a books folder went away.
func judgeBookScanKeeping(configs *files.Config, backend torrents.TorrentBackend, titles []bookTitleState, rows []nyaa.Row, settled map[int]files.BookScanRelease) (scan files.BookScan, retry, folderGone bool) {
	j := newBookJudge(context.Background(), configs, append(slices.Clone(titles), unreadBookStates(titles)...), bookScanSearch, files.BookOriginScan)
	// With the sweep's own matching off (book_sweep_literature) the followed titles would miss the day's
	// uploads: the scan files them there instead (decisions/296).
	j.settled, j.leaveFollowed = settled, configs.BookSweepLiterature
	items, groups := j.judge(rows)
	j.take(backend, groups, nil)
	scan = files.BookScan{Releases: make([]files.BookScanRelease, 0, len(items))}
	for _, it := range items {
		scan.Releases = append(scan.Releases, it.out)
	}
	return scan, j.retry, errors.Is(j.stop, ErrNoBooksFolder)
}

// bookJudge judges Literature rows for the daily and the past scan, in two halves: judge reads
// each row's name, files and title (Nyaa and AniList, no lock), take adds each title's releases by
// the fixed rule (under the check lock). It keeps what it learned across calls: the rows seen and
// the AniList searches, so the past scan's pages don't repeat them.
type bookJudge struct {
	ctx     context.Context
	configs *files.Config
	titles  []bookTitleState
	search  func(string) ([]anilist.BookMedia, error)
	// files reads a release's file list: bookFileList, or the past scan's, which waits out Nyaa.
	files func(int) ([]nyaa.TorrentFile, error)
	// settled are the verdicts a retry keeps from the try before: only what failed is judged again.
	settled map[int]files.BookScanRelease
	// details are the Kitsu searches of this judge, by title.
	details map[string][]kitsu.Manga
	// leaveFollowed skips the releases whose names show a followed title: the daily scan's, while the
	// sweep is matched for those titles. The past scan files them under their title.
	leaveFollowed bool
	// origin is what the adds record: BookOriginScan for the daily scan, BookOriginPastScan.
	origin       string
	searched     map[string][]anilist.BookMedia
	searchFailed map[string]bool
	seen         map[int]bool
	// retry is set once a release couldn't be judged for now; stop once the books folder or the
	// disk refused an add.
	retry bool
	stop  error
}

func newBookJudge(ctx context.Context, configs *files.Config, titles []bookTitleState, search func(string) ([]anilist.BookMedia, error), origin string) *bookJudge {
	return &bookJudge{ctx: ctx, configs: configs, titles: titles, search: search, origin: origin, files: bookFileList,
		searched: map[string][]anilist.BookMedia{}, searchFailed: map[string]bool{}, seen: map[int]bool{},
		details: map[string][]kitsu.Manga{}}
}

func (j *bookJudge) skip(it *scanItem, reason string) {
	it.out.Verdict, it.out.Reason = files.BookScanSkipped, reason
}

func (j *bookJudge) fail(it *scanItem, reason string) {
	it.out.Verdict, it.out.Reason = files.BookScanFailed, reason
	j.retry = true
}

// judge gives each new row its verdict or its title's group. A row seen by an earlier call is left
// out; when ctx ends, the rows not judged yet are left out too.
func (j *bookJudge) judge(rows []nyaa.Row) ([]*scanItem, []*scanGroup) {
	// A search that failed is tried again on the next page: one refusal mustn't fail a title for a
	// whole past scan.
	clear(j.searchFailed)
	recorded := map[int]files.BookDownload{}
	if all, ok := loadBookDownloads(); ok {
		for _, rec := range all {
			if rec.NyaaID != 0 {
				recorded[rec.NyaaID] = rec
			}
		}
	}
	var items []*scanItem
	groups := map[string]*scanGroup{}
	var order []*scanGroup
	join := func(key string, g scanGroup, it *scanItem) {
		if groups[key] == nil {
			groups[key] = &g
			order = append(order, groups[key])
		}
		groups[key].items = append(groups[key].items, it)
	}
	for _, r := range rows {
		if j.ctx.Err() != nil {
			break
		}
		c := nyaa.BookCandidate{Row: r, NyaaID: nyaa.ParseNyaaID(r.DetailURL), Release: nyaa.ParseBookRelease(r.Name)}
		if c.NyaaID != 0 && j.seen[c.NyaaID] {
			continue
		}
		j.seen[c.NyaaID] = true
		it := &scanItem{cand: c, out: files.BookScanRelease{NyaaID: c.NyaaID, Name: r.Name, SizeBytes: r.Size}}
		items = append(items, it)
		if prev, ok := j.settled[c.NyaaID]; ok {
			it.out = prev
			continue
		}
		if c.NyaaID == 0 {
			j.skip(it, "no Nyaa page")
			continue
		}
		if rec, ok := recorded[c.NyaaID]; ok {
			if rec.Origin == files.BookOriginScan && j.origin == files.BookOriginScan {
				// Taken by an earlier try at this sweep, which had to judge it again.
				it.out.Verdict, it.out.MediaID, it.out.Title, it.out.Kind = files.BookScanTaken, rec.MediaID, rec.Name, rec.Kind
				continue
			}
			j.skip(it, "already downloaded")
			continue
		}
		if reason := scanNameReason(j.configs, c); reason != "" {
			j.skip(it, reason)
			continue
		}
		list, err := j.files(c.NyaaID)
		if err != nil {
			j.fail(it, fmt.Sprintf("couldn't read its files from Nyaa: %v", err))
			continue
		}
		bookFiles, kind := nyaa.BookFiles(list, bookFormats(j.configs))
		it.out.Kind = kind
		if reason := scanFilesReason(j.configs, c, bookFiles, kind); reason != "" {
			j.skip(it, reason)
			continue
		}
		// A release with no number of its own takes its files' (numberedByFiles). One with none there
		// either is a one-shot when it is a single file and its title is one (AniList's ONE_SHOT, or a
		// count of one; Kitsu's oneshot): "Goodbye, Eri". Decided once its title is known; any other is
		// skipped.
		noNumber := !numberedByFiles(&it.cand.Release, bookFiles, false)
		if noNumber && tickedFiles(bookFiles) != 1 {
			j.skip(it, "neither its name nor its files number a volume")
			continue
		}
		volumeOne := func(oneShot bool) bool {
			if noNumber && !numberedByFiles(&it.cand.Release, bookFiles, oneShot) {
				j.skip(it, "neither its name nor its files number a volume")
				return false
			}
			return true
		}
		// toFollowed files the release under a followed title, by its own settings.
		toFollowed := func(t bookTitleState) {
			it.out.MediaID, it.out.Title = t.media.Id, t.media.Name()
			if !t.title.AutoDownloads() {
				j.skip(it, "a followed title whose auto-download is off")
			} else if volumeOne(oneShotMedia(t.media)) {
				join("id:"+strconv.Itoa(t.media.Id), scanGroup{state: t}, it)
			}
		}
		if t, ok := followedScanTitle(j.titles, it.cand.Release, kind); ok {
			if j.leaveFollowed && t.title.AutoDownloads() {
				it.out.MediaID, it.out.Title = t.media.Id, t.media.Name()
				j.skip(it, followedScanReason)
			} else {
				toFollowed(t)
			}
			continue
		}
		// AniList only when asked (book_scan_anilist, off by default), and it decides nothing: a
		// search it refuses files the release as one it doesn't know (decisions/291).
		if j.configs.BookScanAniList {
			m, err := anilistScanTitle(it.cand.Release, kind, j.search, j.searched, j.searchFailed)
			switch {
			case err != nil && !j.configs.BookScanUnmatched:
				j.fail(it, fmt.Sprintf("couldn't search AniList: %v", err))
				continue
			case m != nil:
				it.out.MediaID, it.out.Title = m.Id, m.Name()
				if !volumeOne(oneShotMedia(*m)) {
					continue
				}
				join("id:"+strconv.Itoa(m.Id), scanGroup{state: bookTitleState{media: *m, title: files.BookTitle{MediaID: m.Id, Name: m.Name(), Kind: m.Kind()}}, unfollowed: true}, it)
				continue
			case err == nil && !j.configs.BookScanUnmatched:
				j.skip(it, "no AniList title matches it")
				continue
			}
		}
		// Filed by title: Kitsu's (book_scan_details, decisions/294), so every group's release of a
		// series lands in one folder, else the name's own. Kitsu decides nothing either: a failed or
		// empty lookup leaves the name's title.
		title := strings.TrimSpace(it.cand.Release.Title)
		media := unmatchedBookMedia(title, kind)
		if j.configs.BookScanDetails {
			if d := j.detail(it.cand.Release, kind); d != nil {
				// A followed title the release's own name didn't show ("CSM v20"): its own matching wouldn't
				// find it either, so the scan files it there.
				if t, ok := j.followedAs(d.Names, kind); ok {
					toFollowed(t)
					continue
				}
				title = d.Name()
				media = unmatchedBookMedia(title, kind)
				if count := d.FinishedVolumes(); count > 0 {
					media.Volumes = &count
				}
				if d.Subtype == "oneshot" {
					media.Format = anilist.MediaFormatOneShot
				}
			}
		}
		it.out.Title = title
		if bookTitleKey(title) == "" {
			j.skip(it, "its name has no title")
			continue
		}
		if !volumeOne(oneShotMedia(media)) {
			continue
		}
		join("name:"+kind+":"+bookTitleKey(title), scanGroup{state: bookTitleState{media: media}}, it)
	}
	return items, order
}

// followedAs is the followed title of the kind with exactly one of names.
func (j *bookJudge) followedAs(names []string, kind string) (bookTitleState, bool) {
	keys := bookNameKeys(names)
	for _, t := range j.titles {
		if t.media.Kind() == scanBookKind(kind) && shareKey(newFollowedTitle(t.title, &t.media).keys, keys) {
			return t, true
		}
	}
	return bookTitleState{}, false
}

// followedScanReason is the daily scan's skip of a followed title's release.
const followedScanReason = "a title you follow, which downloads on its own"

// take adds each group's releases by the fixed rule, with the judge's origin. budget, when set, is the bytes still to spend: a
// release larger than what is left is skipped, and applyBookRule takes each add off it, so a group
// never goes over. A full disk or no books folder sets stop, and every release not added yet fails
// with it.
func (j *bookJudge) take(backend torrents.TorrentBackend, groups []*scanGroup, budget *int64) {
	for _, g := range groups {
		if j.stop != nil {
			for _, it := range g.items {
				if it.out.Verdict == "" {
					it.out.Verdict, it.out.Reason = files.BookScanFailed, j.stop.Error()
				}
			}
			continue
		}
		cands := make([]nyaa.BookCandidate, 0, len(g.items))
		for _, it := range g.items {
			if it.out.Verdict != "" {
				continue
			}
			if budget != nil && it.cand.Size > *budget {
				j.skip(it, pastScanBudgetReason)
				continue
			}
			cands = append(cands, it.cand)
		}
		if len(cands) == 0 {
			continue
		}
		_, added, err := applyBookRule(j.configs, backend, g.state, cands, j.origin, budget)
		for _, it := range g.items {
			if it.out.Verdict != "" {
				continue
			}
			switch {
			case slices.Contains(added, it.cand.Name):
				it.out.Verdict = files.BookScanTaken
			case err != nil && (errors.Is(err, ErrInsufficientDiskSpace) || errors.Is(err, ErrNoBooksFolder)):
				// Not retried: the next releases wait for the same disk.
				it.out.Verdict, it.out.Reason = files.BookScanFailed, err.Error()
				j.stop = err
				// A folder that went away mid-scan (a kind with none set is skipped before take):
				// the mark stays, and the next try waits for it at the gate (decisions/291).
				if errors.Is(err, ErrNoBooksFolder) {
					j.retry = true
				}
			case err != nil:
				j.fail(it, err.Error())
			case budget != nil && it.cand.Size > *budget:
				j.skip(it, pastScanBudgetReason)
			case len(candidateVolumes(g.state.media, it.cand)) == 0:
				j.skip(it, "its number isn't one of the title's volumes (a chapter, or no volume count to tell)")
			default:
				j.skip(it, "its volumes are owned already, another release had them, or its files are single chapters")
			}
		}
	}
}

// pastScanBudgetReason is the skip of a release larger than what is left of the budget.
const pastScanBudgetReason = "larger than what is left of the past scan's size budget"

// refresh reads the followed titles again for a judge whose reads ran without the check lock, and
// is called under it (decisions/292). Whether a title is followed, and its own settings, come from
// the records (FollowedBookIDs, book_titles), with no AniList request; AniList's media is taken when
// it could be read and kept from judge time when it couldn't, since followedBookStates leaves out
// the titles AniList couldn't be read for (decisions/239). A group of a title no longer followed is
// skipped, one whose auto-download was turned off adds nothing, and one followed since judge takes
// the title's own state.
func (j *bookJudge) refresh(groups []*scanGroup) {
	store := bookStore.Load()
	if store == nil {
		return
	}
	records, err := store.All()
	if err != nil {
		return
	}
	followed, err := FollowedBookIDs()
	if err != nil {
		return
	}
	read := followedBookStates()
	byID := map[int]bookTitleState{}
	for _, t := range read {
		byID[t.media.Id] = t
	}
	current := func(t bookTitleState) bookTitleState {
		if r, ok := byID[t.media.Id]; ok {
			return r
		}
		if rec, ok := records[t.media.Id]; ok {
			t.title = rec
		}
		return t
	}
	// The next pages' followed titles: those read now, then the followed ones AniList couldn't be
	// read for, as judge saw them.
	next := read
	for _, t := range j.titles {
		if _, ok := byID[t.media.Id]; !ok && followed[t.media.Id] {
			next = append(next, current(t))
		}
	}
	j.titles = next
	for _, g := range groups {
		id := g.state.media.Id
		if id == 0 {
			continue
		}
		var reason string
		switch {
		case !followed[id] && !g.unfollowed:
			reason = "no longer followed"
		case followed[id]:
			g.state, g.unfollowed = current(g.state), false
			if !g.state.title.AutoDownloads() {
				reason = "a followed title whose auto-download is off"
			}
		}
		if reason == "" {
			continue
		}
		for _, it := range g.items {
			if it.out.Verdict == "" {
				j.skip(it, reason)
			}
		}
	}
}

// scanNameReason is why the scan skips a release by its name, size and seeders alone; "" when it
// reads its files.
func scanNameReason(configs *files.Config, c nyaa.BookCandidate) string {
	rel := c.Release
	switch {
	case rel.Bundle:
		return "a bundle of several titles"
	case rel.Video:
		return "a video filed in Literature"
	case rel.Audiobook:
		return "an audiobook (not downloaded yet)"
	case rel.VolumeChapter || (len(rel.Chapters) > 0 && len(rel.Volumes) == 0):
		return "chapters only (chapters aren't downloaded yet)"
	case configs.BookScanMinMB > 0 && c.Size < int64(configs.BookScanMinMB)<<20:
		return fmt.Sprintf("smaller than the scan's %d MiB minimum", configs.BookScanMinMB)
	case configs.BookScanMaxMB > 0 && c.Size > int64(configs.BookScanMaxMB)<<20:
		return fmt.Sprintf("larger than the scan's %d MiB maximum", configs.BookScanMaxMB)
	case configs.BookScanOfficialOnly && !officialBookRelease(rel):
		return "not an official release"
	}
	lower := strings.ToLower(c.Name)
	for _, w := range configs.BookScanExclude {
		if strings.Contains(lower, strings.ToLower(w)) {
			return fmt.Sprintf("its name holds %q", w)
		}
	}
	if seeders, _ := strconv.Atoi(c.Seeders); seeders < configs.MinSeeders {
		return "fewer seeders than min_seeders"
	}
	return ""
}

// scanFilesReason is why the scan skips a release by its files; "" when it takes it.
func scanFilesReason(configs *files.Config, c nyaa.BookCandidate, bookFiles []nyaa.BookFile, kind string) string {
	if kind != nyaa.BookFileManga && kind != nyaa.BookFileLightNovel {
		return "its files aren't a book"
	}
	if len(configs.BookRootsFor(kind)) == 0 {
		// A books folder for the other kind only: skipped, not a stop of the scan (decisions/295).
		return "no books folder takes " + bookKindWords(kind)
	}
	if !slices.Contains(configs.BookScanKinds, kind) {
		if kind == nyaa.BookFileLightNovel {
			return "a light novel, which the scan doesn't take"
		}
		return "a manga, which the scan doesn't take"
	}
	if c.Size > int64(configs.BookPackCeilingGB(kind)*(1<<30)) {
		return "larger than book_max_pack_gb"
	}
	if len(configs.BookScanFormats) > 0 && !slices.ContainsFunc(bookFiles, func(f nyaa.BookFile) bool {
		return f.Ticked && slices.Contains(configs.BookScanFormats, strings.ToLower(f.Format))
	}) {
		return "no file in the scan's formats"
	}
	return ""
}

// officialBookRelease says whether a name reads as an official release: "(Digital)" or a publisher,
// and not a fan translation or a scan.
func officialBookRelease(rel nyaa.BookRelease) bool {
	return (rel.Source == "digital" || rel.Publisher != "") && !rel.FanTL && rel.Source != "scan"
}

// scanBookKind is the AniList kind of a release's file kind.
func scanBookKind(kind string) string {
	if kind == nyaa.BookFileLightNovel {
		return anilist.BookKindLightNovel
	}
	return anilist.BookKindManga
}

// followedScanTitle is the followed title of the release's kind whose names it matches, as the
// sweep's offline matching reads it (matchSweptBooks).
func followedScanTitle(titles []bookTitleState, rel nyaa.BookRelease, kind string) (bookTitleState, bool) {
	for _, t := range titles {
		if t.media.Kind() != scanBookKind(kind) {
			continue
		}
		if _, names := bookTitles(t.media); nyaa.BookReleaseMatches(rel, names) {
			return t, true
		}
	}
	return bookTitleState{}, false
}

// anilistScanTitle is the AniList title of the release's kind with one of the release's titles as
// one of its names, case and punctuation left out: stricter than the followed titles' matching,
// since a wrong match would file a series under another's name. nil when none has; searched and failed
// keep one scan from searching a title twice.
func anilistScanTitle(rel nyaa.BookRelease, kind string, search func(string) ([]anilist.BookMedia, error), searched map[string][]anilist.BookMedia, failed map[string]bool) (*anilist.BookMedia, error) {
	names := append([]string{rel.Title}, rel.AltTitles...)
	want := map[string]bool{}
	for _, n := range names {
		if k := bookTitleKey(n); k != "" {
			want[k] = true
		}
	}
	for _, n := range names {
		key := bookTitleKey(n)
		if key == "" {
			continue
		}
		if failed[key] {
			return nil, errors.New("AniList couldn't be read")
		}
		found, ok := searched[key]
		if !ok {
			var err error
			if found, err = search(n); err != nil {
				failed[key] = true
				return nil, err
			}
			searched[key] = found
		}
		for i := range found {
			m := found[i]
			if m.Kind() != scanBookKind(kind) {
				continue
			}
			_, mediaNames := bookTitles(m)
			for _, mn := range mediaNames {
				if want[bookTitleKey(mn)] {
					return &m, nil
				}
			}
		}
	}
	return nil, nil
}

// tickedFiles counts the files a download of the release would take.
func tickedFiles(bookFiles []nyaa.BookFile) int {
	n := 0
	for _, f := range bookFiles {
		if f.Ticked {
			n++
		}
	}
	return n
}

// oneShotMedia says a title is a single book: AniList's (or Kitsu's) one-shot, or a count of one.
func oneShotMedia(m anilist.BookMedia) bool {
	return m.Format == anilist.MediaFormatOneShot || (m.Volumes != nil && *m.Volumes == 1)
}

// bookDetailsSearch is the details site's search (Kitsu); the tests swap it.
var bookDetailsSearch = kitsu.Search

// detail is the Kitsu entry of the release's kind with one of the release's titles as one of its
// names, case and punctuation left out, as strict as the AniList match (anilistScanTitle); nil when
// none has, or when Kitsu can't be read. Each title is searched once per judge.
func (j *bookJudge) detail(rel nyaa.BookRelease, kind string) *kitsu.Manga {
	names := append([]string{rel.Title}, rel.AltTitles...)
	want := map[string]bool{}
	for _, n := range names {
		if k := bookTitleKey(n); k != "" {
			want[k] = true
		}
	}
	for _, n := range names {
		key := bookTitleKey(n)
		if key == "" {
			continue
		}
		found, ok := j.details[key]
		if !ok {
			var err error
			if found, err = bookDetailsSearch(n); err != nil {
				logger.Logger.Debug().Err(err).Str("title", n).Msg("Book scan: Kitsu couldn't be read; filing by the name's title")
			}
			j.details[key] = found
		}
		if m := matchKitsu(found, want, kind); m != nil {
			return m
		}
	}
	return nil
}

// unmatchedBookMedia stands for a title AniList doesn't know, by the name's title: id 0, no volume
// count, so a bare number is never read as a volume (volumeFits).
func unmatchedBookMedia(title, kind string) anilist.BookMedia {
	format := anilist.MediaFormatManga
	if kind == nyaa.BookFileLightNovel {
		format = anilist.MediaFormatNovel
	}
	return anilist.BookMedia{Format: format, Title: anilist.Title{Romaji: &title}}
}

// BookScanView is GET /books/daily's answer: the scan's settings that matter and the last scan.
type BookScanView struct {
	Enabled bool `json:"enabled"`
	// Last is the last scan; nil before the first one.
	Last *files.BookScan `json:"last"`
	// Waiting says Last is a try that has to judge its sweep again (Nyaa or AniList couldn't be read),
	// kept in memory until it is saved.
	Waiting bool `json:"waiting,omitempty"`
}

// GetBookScan is the last daily scan, for GET /books/daily and `books daily`.
func GetBookScan(configs *files.Config) (BookScanView, error) {
	view := BookScanView{Enabled: configs.BooksEnabled && configs.BookDailyScan}
	if try := bookScanRetrying.Load(); try != nil {
		scan := *try
		scan.Releases = slices.Clone(scan.Releases)
		followedReleases(scan.Releases)
		view.Last, view.Waiting = &scan, true
		return view, nil
	}
	store := bookScanStore.Load()
	if store == nil {
		return view, nil
	}
	scan, err := store.Load()
	if err != nil {
		return view, err
	}
	if scan.At.IsZero() {
		return view, nil
	}
	followedReleases(scan.Releases)
	view.Last = &scan
	return view, nil
}
