package daemon

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// The daily scan (book_daily_scan; the books spec, section 9, "the firehose"; decisions/291): once
// per daily sweep, the sweep's new English Literature uploads that pass the scan's filters are
// downloaded, whatever title they are. A release that matches a followed title, or an AniList title
// by name, goes through that title's fixed rule, and the title is followed from then on; one that
// matches none lands in a folder named after its name's title (book_scan_unmatched). It runs in the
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
	if !slices.ContainsFunc(configs.BookRoots(), func(r files.DownloadRoot) bool { return dirExists(r.Path) }) {
		return // nothing is judged until a books folder is there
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
	scan, retry := judgeBookScan(configs, backend, titles, lit)
	scan.At = now
	scan.SweepReadAt = last.ReadAt
	if retry && now.Sub(last.ReadAt) < bookScanRetryWindow {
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
	state  bookTitleState
	follow bool
	items  []*scanItem
}

// judgeBookScan judges rows, newest sweep's included, and adds what passes. retry says a release
// couldn't be judged for now (Nyaa's file list or AniList couldn't be read).
func judgeBookScan(configs *files.Config, backend torrents.TorrentBackend, titles []bookTitleState, rows []nyaa.Row) (files.BookScan, bool) {
	recorded := map[int]files.BookDownload{}
	if all, ok := loadBookDownloads(); ok {
		for _, rec := range all {
			if rec.NyaaID != 0 {
				recorded[rec.NyaaID] = rec
			}
		}
	}
	var items []*scanItem
	seen := map[int]bool{}
	for _, r := range rows {
		c := nyaa.BookCandidate{Row: r, NyaaID: nyaa.ParseNyaaID(r.DetailURL), Release: nyaa.ParseBookRelease(r.Name)}
		if c.NyaaID != 0 && seen[c.NyaaID] {
			continue
		}
		seen[c.NyaaID] = true
		items = append(items, &scanItem{cand: c, out: files.BookScanRelease{NyaaID: c.NyaaID, Name: r.Name, SizeBytes: r.Size}})
	}
	retry := false
	skip := func(it *scanItem, reason string) {
		it.out.Verdict, it.out.Reason = files.BookScanSkipped, reason
	}
	fail := func(it *scanItem, reason string) {
		it.out.Verdict, it.out.Reason = files.BookScanFailed, reason
		retry = true
	}
	groups := map[string]*scanGroup{}
	var order []string
	join := func(key string, g scanGroup, it *scanItem) {
		if groups[key] == nil {
			groups[key] = &g
			order = append(order, key)
		}
		groups[key].items = append(groups[key].items, it)
	}
	searched := map[string][]anilist.BookMedia{}
	searchFailed := map[string]bool{}
	for _, it := range items {
		c := it.cand
		if c.NyaaID == 0 {
			skip(it, "no Nyaa page")
			continue
		}
		if rec, ok := recorded[c.NyaaID]; ok {
			if rec.Origin == files.BookOriginScan {
				// Taken by an earlier try at this sweep, which had to judge it again.
				it.out.Verdict, it.out.MediaID, it.out.Title, it.out.Kind = files.BookScanTaken, rec.MediaID, rec.Name, rec.Kind
				continue
			}
			skip(it, "already downloaded")
			continue
		}
		if reason := scanNameReason(configs, c); reason != "" {
			skip(it, reason)
			continue
		}
		list, err := bookFileList(c.NyaaID)
		if err != nil {
			fail(it, fmt.Sprintf("couldn't read its files from Nyaa: %v", err))
			continue
		}
		bookFiles, kind := nyaa.BookFiles(list, bookFormats(configs))
		it.out.Kind = kind
		if reason := scanFilesReason(configs, c, bookFiles, kind); reason != "" {
			skip(it, reason)
			continue
		}
		if len(it.cand.Release.Volumes) == 0 && len(it.cand.Release.Unmarked) == 0 {
			// A whole series named without its volumes: the files number them.
			var vols []nyaa.NumberRange
			for _, f := range bookFiles {
				if f.Ticked {
					vols = append(vols, f.Volumes...)
				}
			}
			it.cand.Release.Volumes = nyaa.MergeNumberRanges(vols)
		}
		if len(it.cand.Release.Volumes) == 0 && len(it.cand.Release.Unmarked) == 0 {
			skip(it, "neither its name nor its files number a volume")
			continue
		}
		if t, ok := followedScanTitle(titles, it.cand.Release, kind); ok {
			it.out.MediaID, it.out.Title = t.media.Id, t.media.Name()
			if !t.title.AutoDownloads() {
				skip(it, "a followed title whose auto-download is off")
				continue
			}
			join("id:"+strconv.Itoa(t.media.Id), scanGroup{state: t}, it)
			continue
		}
		m, err := anilistScanTitle(it.cand.Release, kind, searched, searchFailed)
		if err != nil {
			fail(it, fmt.Sprintf("couldn't search AniList: %v", err))
			continue
		}
		if m != nil {
			it.out.MediaID, it.out.Title = m.Id, m.Name()
			join("id:"+strconv.Itoa(m.Id), scanGroup{state: bookTitleState{media: *m, title: files.BookTitle{MediaID: m.Id, Name: m.Name(), Kind: m.Kind()}}, follow: true}, it)
			continue
		}
		title := strings.TrimSpace(it.cand.Release.Title)
		it.out.Title = title
		if !configs.BookScanUnmatched {
			skip(it, "no AniList title matches it")
			continue
		}
		if bookTitleKey(title) == "" {
			skip(it, "its name has no title")
			continue
		}
		join("name:"+kind+":"+bookTitleKey(title), scanGroup{state: bookTitleState{media: unmatchedBookMedia(title, kind)}}, it)
	}
	for _, key := range order {
		g := groups[key]
		cands := make([]nyaa.BookCandidate, 0, len(g.items))
		for _, it := range g.items {
			cands = append(cands, it.cand)
		}
		_, added, err := applyBookRule(configs, backend, g.state, cands, files.BookOriginScan)
		if len(added) > 0 && g.follow {
			if _, ferr := FollowBook(g.state.media.Id); ferr != nil && !errors.Is(ferr, ErrBookFollowed) {
				logger.Logger.Warn().Err(ferr).Str("title", g.state.media.Name()).Msg("Daily book scan: added a release but couldn't follow its title")
			}
		}
		for _, it := range g.items {
			switch {
			case slices.Contains(added, it.cand.Name):
				it.out.Verdict = files.BookScanTaken
			case err != nil && (errors.Is(err, ErrInsufficientDiskSpace) || errors.Is(err, ErrNoBooksFolder)):
				// Not retried: the next sweep's releases wait for the same disk.
				it.out.Verdict, it.out.Reason = files.BookScanFailed, err.Error()
			case err != nil:
				fail(it, err.Error())
			default:
				skip(it, "its volumes are owned already, or another release had them")
			}
		}
	}
	scan := files.BookScan{Releases: make([]files.BookScanRelease, 0, len(items))}
	for _, it := range items {
		scan.Releases = append(scan.Releases, it.out)
	}
	return scan, retry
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
	case len(rel.Chapters) > 0 && len(rel.Volumes) == 0:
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
// since a wrong match would follow a title nobody asked for. nil when none has; searched and failed
// keep one scan from searching a title twice.
func anilistScanTitle(rel nyaa.BookRelease, kind string, searched map[string][]anilist.BookMedia, failed map[string]bool) (*anilist.BookMedia, error) {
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
			if found, err = bookScanSearch(n); err != nil {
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
	view.Last = &scan
	return view, nil
}
