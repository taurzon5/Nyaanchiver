package daemon

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/kitsu"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// scanRow is a Literature upload as the sweep stores it.
func scanRow(id int, name string, size int64) nyaa.Row {
	return nyaa.Row{ID: int64(id), Name: name, Size: size, Seeders: "10", Category: nyaa.LiteratureEnglish,
		Magnet: fmt.Sprintf("magnet:?xt=urn:btih:%040d", id), DetailURL: fmt.Sprintf("https://nyaa.si/view/%d", id)}
}

// stubBookScan swaps the scan's AniList search and Nyaa file-list reader; searches counts the
// searches made.
func stubBookScan(t *testing.T, titles map[string][]anilist.BookMedia, lists map[int][]nyaa.TorrentFile, searches *int) {
	t.Helper()
	prevSearch, prevFiles := bookScanSearch, bookFileList
	bookScanSearch = func(term string) ([]anilist.BookMedia, error) {
		*searches++
		return titles[term], nil
	}
	bookFileList = func(id int) ([]nyaa.TorrentFile, error) {
		if l, ok := lists[id]; ok {
			return l, nil
		}
		return nil, errors.New("page gone")
	}
	t.Cleanup(func() {
		bookScanSearch, bookFileList = prevSearch, prevFiles
		bookScanWaitUntil.Store(0)
		bookScanRetrying.Store(nil)
	})
}

// fakeBookByID answers every AniList books read with the given title, as FollowBook reads it.
func fakeBookByID(t *testing.T, id int, title string) {
	t.Helper()
	restore := anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		payload := fmt.Sprintf(`{"data":{"Page":{"media":[{"id":%d,"status":"RELEASING","format":"MANGA","title":{"romaji":%q},"synonyms":[]}]}}}`, id, title)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	t.Cleanup(restore)
}

func scanConfig(t *testing.T) (*files.Config, string) {
	t.Helper()
	cfg, books := booksConfig(t)
	cfg.BooksEnabled = true
	cfg.BookDailyScan = true
	return cfg, books
}

func verdicts(scan files.BookScan) map[int]files.BookScanRelease {
	out := map[int]files.BookScanRelease{}
	for _, r := range scan.Releases {
		out[r.NyaaID] = r
	}
	return out
}

// The scan's verdicts: a release AniList knows is taken under its title, which nobody follows for
// that; one it doesn't know is taken into a folder named after its name's title, and two such titles never share a
// folder; a followed title's release is left alone (decisions/296); bundles, chapters, excluded words
// and kinds the scan doesn't take are skipped with why; of two releases of one title, the fixed rule
// takes the one covering more and skips the other (decisions/291).
func TestJudgeBookScan_Verdicts(t *testing.T) {
	downloads := withBookStores(t)
	fakeBookByID(t, 500, "Harem Camp")
	cfg, books := scanConfig(t)
	cfg.BookScanKinds = []string{nyaa.BookFileManga}
	cfg.BookScanExclude = []string{"avif"}
	cfg.BookScanAniList = true
	backend := torrentsFake(t)
	harem := "Harem Camp"
	searches := 0
	stubBookScan(t, map[string][]anilist.BookMedia{
		"Harem Camp": {{Id: 500, Format: anilist.MediaFormatManga, Title: anilist.Title{Romaji: &harem}}},
	}, map[int][]nyaa.TorrentFile{
		1: volumeFiles("Harem Camp", 1, 1, 130<<20),
		2: volumeFiles("Unknown Title", 1, 3, 150<<20),
		3: volumeFiles("Unknown Title", 2, 2, 150<<20),
		4: volumeFiles("Another Unknown", 1, 1, 150<<20),
		5: {{Name: "Liar Liar v01.epub", SizeBytes: 5 << 20}},
		6: volumeFiles("Drops of God", 5, 5, 150<<20),
	}, &searches)
	rows := []nyaa.Row{
		scanRow(1, "Harem Camp v01 (2026) (Digital) (Ushi)", 130<<20),
		scanRow(2, "Unknown Title v01-03 (2026) (Digital) (Ushi)", 450<<20),
		scanRow(3, "Unknown Title v02 (2026) (Digital) (Oak)", 150<<20),
		scanRow(4, "Another Unknown v01 (2026) (Digital) (Oak)", 150<<20),
		scanRow(5, "Liar Liar v01 [Yen Press]", 5<<20),
		scanRow(6, "Drops of God v05 (Digital) (Rillant)", 150<<20),
		scanRow(7, "(Partial) Weekly K Manga Chapter Updates - Week 51 2026 (Digital) (The K-Team)", 800<<20),
		scanRow(8, "Dealing With Mikadono Sisters is a Breeze Chapter 229 (2021) (Digital) (Anonymous)", 22<<20),
		scanRow(9, "Doomed as the Villainous Noble 001-007 as v01-02 (Digital-Compilation) (Oak-AVIF)", 250<<20),
	}
	drops := finishedManga(10)
	followed := []bookTitleState{{media: drops, title: files.BookTitle{MediaID: drops.Id, ByHand: true}}}

	scan, retry := judgeBookScan(cfg, backend, followed, rows)
	if retry {
		t.Fatal("retry = true, want every release judged")
	}
	got := verdicts(scan)
	want := map[int]string{1: files.BookScanTaken, 2: files.BookScanTaken, 3: files.BookScanSkipped, 4: files.BookScanTaken,
		5: files.BookScanSkipped, 6: files.BookScanSkipped, 7: files.BookScanSkipped, 8: files.BookScanSkipped, 9: files.BookScanSkipped}
	for id, v := range want {
		if got[id].Verdict != v {
			t.Errorf("release %d: verdict %q (%s), want %q", id, got[id].Verdict, got[id].Reason, v)
		}
	}
	if got[1].MediaID != 500 || got[6].MediaID != drops.Id || got[2].MediaID != 0 || got[2].Title != "Unknown Title" {
		t.Errorf("titles: 1 → %d, 6 → %d, 2 → %d %q", got[1].MediaID, got[6].MediaID, got[2].MediaID, got[2].Title)
	}
	if !strings.Contains(got[5].Reason, "light novel") || !strings.Contains(got[9].Reason, "avif") || !strings.Contains(got[7].Reason, "bundle") {
		t.Errorf("reasons: 5 %q, 9 %q, 7 %q", got[5].Reason, got[9].Reason, got[7].Reason)
	}
	if ids, _ := FollowedBookIDs(); len(ids) != 0 {
		t.Errorf("the scan followed %v, want none: it is independent of what is followed", ids)
	}
	if got[6].Reason != followedScanReason {
		t.Errorf("the followed title's release: %q, want it left to its own downloads", got[6].Reason)
	}
	all, _ := downloads.All()
	dirs := map[string]string{}
	for hash, rec := range all {
		if rec.Origin != files.BookOriginScan {
			t.Errorf("%s: origin %q, want scan", rec.Release, rec.Origin)
		}
		p, _ := backend.Placement(hash)
		dirs[rec.Release] = p.SeriesDir
	}
	if len(all) != 3 {
		t.Fatalf("records = %d, want 3", len(all))
	}
	if d := dirs["Unknown Title v01-03 (2026) (Digital) (Ushi)"]; d != filepath.Join(books, "Manga", "Unknown Title") {
		t.Errorf("unmatched title's folder = %q", d)
	}
	if d := dirs["Another Unknown v01 (2026) (Digital) (Oak)"]; d != filepath.Join(books, "Manga", "Another Unknown") {
		t.Errorf("the second unmatched title's folder = %q, want its own", d)
	}
	if searches != 3 {
		t.Errorf("AniList searches = %d, want one per title not followed (Harem Camp, Unknown Title, Another Unknown)", searches)
	}

	// Judged again (a retry, or a restart before the mark was saved): nothing is added twice, the
	// scan's own releases still read as taken.
	again, _ := judgeBookScan(cfg, backend, followed, rows)
	if n, _ := downloads.All(); len(n) != 3 {
		t.Errorf("records after judging again = %d, want the same 3", len(n))
	}
	if v := verdicts(again)[2]; v.Verdict != files.BookScanTaken || v.Title != "Unknown Title" {
		t.Errorf("an already-taken release judged again: %+v, want taken", v)
	}
	// A later release of the unmatched title skips the volumes its records hold.
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{10: volumeFiles("Unknown Title", 3, 4, 150<<20)}, &searches)
	later, _ := judgeBookScan(cfg, backend, nil, []nyaa.Row{scanRow(10, "Unknown Title v03-04 (Digital) (Oak)", 300<<20)})
	if v := verdicts(later)[10]; v.Verdict != files.BookScanTaken {
		t.Fatalf("later release: %+v", v)
	}
	all, _ = downloads.All()
	for _, rec := range all {
		if rec.NyaaID == 10 && (len(rec.Files) != 1 || !strings.Contains(rec.Files[0], "v04")) {
			t.Errorf("later release took %v, want volume 4 alone", rec.Files)
		}
	}
}

// Unmatched off: a release no AniList title matches is skipped, not taken.
func TestJudgeBookScan_UnmatchedOff(t *testing.T) {
	withBookStores(t)
	cfg, _ := scanConfig(t)
	cfg.BookScanAniList, cfg.BookScanUnmatched = true, false
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{2: volumeFiles("Unknown Title", 1, 3, 150<<20)}, &searches)
	scan, _ := judgeBookScan(cfg, torrentsFake(t), nil, []nyaa.Row{scanRow(2, "Unknown Title v01-03 (Digital) (Ushi)", 450<<20)})
	if v := verdicts(scan)[2]; v.Verdict != files.BookScanSkipped || !strings.Contains(v.Reason, "AniList") {
		t.Errorf("verdict = %+v, want skipped for no AniList match", v)
	}
}

// The name filters: size bounds, official only, seeders.
func TestScanNameReason(t *testing.T) {
	cfg := files.DefaultConfig()
	cfg.BookScanMinMB, cfg.BookScanMaxMB, cfg.BookScanOfficialOnly, cfg.MinSeeders = 50, 1000, true, 3
	cases := []struct {
		name  string
		size  int64
		seeds int
		want  string
	}{
		{"Harem Camp v01 (2026) (Digital) (Ushi)", 130 << 20, 10, ""},
		{"Harem Camp v01 (2026) (Digital) (Ushi)", 10 << 20, 10, "minimum"},
		{"Kemono Jihen v01-23 (2022-2026) (Digital) (Stick)", 4608 << 20, 10, "maximum"},
		{"Higher Than the Sky v01-27 (1995-2002) (Scanlation) (Hokuto no Gun)", 300 << 20, 10, "official"},
		{"Garasu no Kamen -v01-v49-", 300 << 20, 10, "official"},
		{"Didn't I Say to Make My Abilities Average in the Next Life! v01-v21 [Airship]", 236 << 20, 10, ""},
		{"Harem Camp v01 (2026) (Digital) (Ushi)", 130 << 20, 1, "seeders"},
		{"Harem Camp Vol.01 Ch.003 (Digital) (Ushi)", 130 << 20, 10, "chapters only"},
	}
	for _, c := range cases {
		got := scanNameReason(cfg, bookCand(1, c.name, c.size, c.seeds))
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s (%d MiB, %d seeders): %q, want %q", c.name, c.size>>20, c.seeds, got, c.want)
		}
	}
}

// Each sweep is judged once, restarts included (the mark is saved); a newer sweep's uploads are
// judged on their own; a release Nyaa couldn't show keeps the sweep unjudged until the retry wait
// is over, then within the retry window it is judged again.
func TestScanDailyBooks_EachSweepOnce(t *testing.T) {
	withBookStores(t)
	dir := t.TempDir()
	sweeps := files.NewSweepStore(filepath.Join(dir, "sweeps"))
	sweepStore.Store(sweeps)
	scans := files.NewBookScanStore(filepath.Join(dir, files.BookScanFileName))
	SetBookScanStore(scans)
	t.Cleanup(func() { sweepStore.Store(nil); SetBookScanStore(nil) })
	cfg, _ := scanConfig(t)
	backend := torrentsFake(t)
	lists := map[int][]nyaa.TorrentFile{2: volumeFiles("Unknown Title", 1, 3, 150<<20)}
	searches := 0
	stubBookScan(t, nil, lists, &searches)

	first := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	if err := sweeps.Save(files.SweepRun{ReadAt: first, Newest: map[string]int64{}, Rows: []nyaa.Row{
		scanRow(2, "Unknown Title v01-03 (Digital) (Ushi)", 450<<20),
		scanRow(3, "Gone Title v01 (Digital) (Ushi)", 150<<20),
	}}, 7); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	scanDailyBooks(cfg, backend, nil, now)
	// Nothing saved (decisions/225): the try is in memory for the page, the mark stays.
	if saved, _ := scans.Load(); !saved.At.IsZero() {
		t.Fatalf("a release Nyaa couldn't show: saved %+v, want nothing saved", saved)
	}
	if view, _ := GetBookScan(cfg); !view.Waiting || view.Last == nil || verdicts(*view.Last)[3].Verdict != files.BookScanFailed {
		t.Fatalf("the page during the retry: %+v", view)
	}
	n := searches
	scanDailyBooks(cfg, backend, nil, now.Add(time.Minute))
	if searches != n {
		t.Error("judged again inside the retry wait")
	}
	lists[3] = volumeFiles("Gone Title", 1, 1, 150<<20)
	scanDailyBooks(cfg, backend, nil, now.Add(bookScanRetry+time.Minute))
	saved, _ := scans.Load()
	if !saved.SweepReadAt.Equal(first) || verdicts(saved)[3].Verdict != files.BookScanTaken || verdicts(saved)[2].Verdict != files.BookScanTaken {
		t.Fatalf("after the wait: %+v", saved)
	}
	n = searches
	scanDailyBooks(cfg, backend, nil, now.Add(2*bookScanRetry))
	if searches != n {
		t.Error("the judged sweep was judged again")
	}

	second := first.Add(time.Hour)
	if err := sweeps.Save(files.SweepRun{ReadAt: second, Newest: map[string]int64{}, Rows: []nyaa.Row{
		scanRow(4, "Another Unknown v01 (Digital) (Oak)", 150<<20),
	}}, 7); err != nil {
		t.Fatal(err)
	}
	lists[4] = volumeFiles("Another Unknown", 1, 1, 150<<20)
	scanDailyBooks(cfg, backend, nil, now.Add(3*bookScanRetry))
	saved, _ = scans.Load()
	if !saved.SweepReadAt.Equal(second) || len(saved.Releases) != 1 || saved.Releases[0].NyaaID != 4 {
		t.Fatalf("the newer sweep: %+v, want its upload alone", saved)
	}
	if view, _ := GetBookScan(cfg); !view.Enabled || view.Waiting || view.Last == nil || len(view.Last.Releases) != 1 {
		t.Errorf("GetBookScan = %+v", view)
	}
}

// With the scan on, the sweep reads English Literature even with book_sweep_literature off.
func TestSweepCategories_DailyScan(t *testing.T) {
	cfg := files.DefaultConfig()
	cfg.BooksEnabled, cfg.BookSweepLiterature, cfg.BookDailyScan = true, false, true
	cats := sweepCategories(cfg, nil)
	if cats[len(cats)-1] != nyaa.LiteratureEnglish {
		t.Errorf("categories = %v, want English Literature", cats)
	}
	cfg.BooksEnabled = false
	for _, c := range sweepCategories(cfg, nil) {
		if c == nyaa.LiteratureEnglish {
			t.Error("books off still reads Literature")
		}
	}
}

// Two titles with no AniList id are told apart by name: never one's folder for the other.
func TestSameBookTitle(t *testing.T) {
	cases := []struct {
		id      int
		name    string
		recID   int
		recName string
		want    bool
	}{
		{30013, "", 30013, "One Piece", true},
		{30013, "One Piece", 1, "One Piece", false},
		{0, "Unknown Title", 0, "unknown title!", true},
		{0, "Unknown Title", 0, "Another Unknown", false},
		{0, "Unknown Title", 7, "Unknown Title", false},
		{0, "", 0, "", false},
		// A title followed without AniList has what the scans took of it by name, never AniList's.
		{files.KitsuBookIDBase + 62, "Unknown Title", 0, "unknown title!", true},
		{0, "Unknown Title", files.KitsuBookIDBase + 62, "Unknown Title", true},
		{files.KitsuBookIDBase + 62, "Unknown Title", 7, "Unknown Title", false},
		{files.KitsuBookIDBase + 62, "Unknown Title", files.KitsuBookIDBase + 63, "Another Unknown", false},
	}
	for _, c := range cases {
		if got := sameBookTitle(c.id, c.name, c.recID, c.recName); got != c.want {
			t.Errorf("sameBookTitle(%d %q, %d %q) = %v", c.id, c.name, c.recID, c.recName, got)
		}
	}
}

// With the books folder away nothing is judged and the sweep stays unjudged: its uploads wait for
// the drive instead of being skipped.
func TestScanDailyBooks_WaitsForTheBooksFolder(t *testing.T) {
	withBookStores(t)
	dir := t.TempDir()
	sweeps := files.NewSweepStore(filepath.Join(dir, "sweeps"))
	sweepStore.Store(sweeps)
	scans := files.NewBookScanStore(filepath.Join(dir, files.BookScanFileName))
	SetBookScanStore(scans)
	t.Cleanup(func() { sweepStore.Store(nil); SetBookScanStore(nil) })
	cfg, _ := scanConfig(t)
	cfg.DownloadRoots[0].Path = filepath.Join(dir, "unmounted")
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{2: volumeFiles("Unknown Title", 1, 3, 150<<20)}, &searches)
	if err := sweeps.Save(files.SweepRun{ReadAt: time.Now().Add(-time.Hour), Newest: map[string]int64{},
		Rows: []nyaa.Row{scanRow(2, "Unknown Title v01-03 (Digital) (Ushi)", 450<<20)}}, 7); err != nil {
		t.Fatal(err)
	}
	scanDailyBooks(cfg, torrentsFake(t), nil, time.Now())
	if saved, _ := scans.Load(); !saved.At.IsZero() {
		t.Errorf("judged with the books folder away: %+v", saved)
	}
}

// With the manga folder there and the light novels' away, nothing is judged either: the light
// novels would fail while the manga went on, and the mark would move past them (decisions/295).
func TestScanDailyBooks_WaitsForEachKindsFolder(t *testing.T) {
	withBookStores(t)
	dir := t.TempDir()
	sweeps := files.NewSweepStore(filepath.Join(dir, "sweeps"))
	sweepStore.Store(sweeps)
	scans := files.NewBookScanStore(filepath.Join(dir, files.BookScanFileName))
	SetBookScanStore(scans)
	t.Cleanup(func() { sweepStore.Store(nil); SetBookScanStore(nil) })
	cfg, _ := scanConfig(t)
	cfg.DownloadRoots[0].BookKinds = []string{nyaa.BookFileManga}
	cfg.DownloadRoots = append(cfg.DownloadRoots, files.DownloadRoot{Name: "novels", Path: filepath.Join(dir, "unmounted"),
		Kind: files.RootKindBooks, BookKinds: []string{nyaa.BookFileLightNovel}})
	cfg.BookScanKinds = []string{nyaa.BookFileManga, nyaa.BookFileLightNovel}
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{2: volumeFiles("Unknown Title", 1, 3, 150<<20)}, &searches)
	if err := sweeps.Save(files.SweepRun{ReadAt: time.Now().Add(-time.Hour), Newest: map[string]int64{},
		Rows: []nyaa.Row{scanRow(2, "Unknown Title v01-03 (Digital) (Ushi)", 450<<20)}}, 7); err != nil {
		t.Fatal(err)
	}
	scanDailyBooks(cfg, torrentsFake(t), nil, time.Now())
	if saved, _ := scans.Load(); !saved.At.IsZero() {
		t.Errorf("judged with the light novels' folder away: %+v", saved)
	}
	// The scan doesn't take light novels: their folder being away is no wait.
	cfg.BookScanKinds = []string{nyaa.BookFileManga}
	scanDailyBooks(cfg, torrentsFake(t), nil, time.Now())
	if saved, _ := scans.Load(); saved.At.IsZero() {
		t.Error("waited for the folder of a kind the scan doesn't take")
	}
}

// A books folder that goes away mid-scan keeps the mark even past the retry window: the next try
// waits at the gate, as for a folder away before the scan (decisions/291).
func TestScanDailyBooks_FolderGoneMidScanKeepsTheMark(t *testing.T) {
	withBookStores(t)
	dir := t.TempDir()
	sweeps := files.NewSweepStore(filepath.Join(dir, "sweeps"))
	sweepStore.Store(sweeps)
	scans := files.NewBookScanStore(filepath.Join(dir, files.BookScanFileName))
	SetBookScanStore(scans)
	t.Cleanup(func() { sweepStore.Store(nil); SetBookScanStore(nil) })
	cfg, _ := scanConfig(t)
	cfg.BookScanKinds = []string{nyaa.BookFileManga}
	searches := 0
	stubBookScan(t, nil, nil, &searches)
	bookFileList = func(id int) ([]nyaa.TorrentFile, error) {
		// The drive goes while the scan reads Nyaa, after the gate let it through.
		_ = os.RemoveAll(cfg.DownloadRoots[0].Path)
		return volumeFiles("Unknown Title", 1, 3, 150<<20), nil
	}
	if err := sweeps.Save(files.SweepRun{ReadAt: time.Now().Add(-bookScanRetryWindow - time.Hour), Newest: map[string]int64{},
		Rows: []nyaa.Row{scanRow(2, "Unknown Title v01-03 (Digital) (Ushi)", 450<<20)}}, 7); err != nil {
		t.Fatal(err)
	}
	scanDailyBooks(cfg, torrentsFake(t), nil, time.Now())
	if saved, _ := scans.Load(); !saved.At.IsZero() {
		t.Errorf("the mark moved past a sweep whose books folder went away mid-scan: %+v", saved)
	}
}

// A full disk stops the scan: the release it refused and every release after it fail with why, none
// is left without a verdict, and the sweep isn't judged again for it.
func TestJudgeBookScan_FullDiskFailsTheRest(t *testing.T) {
	withBookStores(t)
	cfg, _ := scanConfig(t)
	prevSpace := diskSpace
	diskSpace = func(string) (uint64, uint64, error) { return 1 << 40, 0, nil }
	t.Cleanup(func() { diskSpace = prevSpace })
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{
		2: volumeFiles("Unknown Title", 1, 3, 150<<20),
		4: volumeFiles("Another Unknown", 1, 1, 150<<20),
	}, &searches)
	scan, retry := judgeBookScan(cfg, torrentsFake(t), nil, []nyaa.Row{
		scanRow(2, "Unknown Title v01-03 (Digital) (Ushi)", 450<<20),
		scanRow(4, "Another Unknown v01 (Digital) (Oak)", 150<<20),
	})
	if retry {
		t.Error("a full disk asked for a retry")
	}
	for _, r := range scan.Releases {
		if r.Verdict != files.BookScanFailed || r.Reason == "" {
			t.Errorf("release %d: %q (%s), want failed with the disk's reason", r.NyaaID, r.Verdict, r.Reason)
		}
	}
}

// Under the lock the followed titles are read again: a title whose auto-download was turned off
// after the page was read adds nothing (decisions/292).
func TestBookJudge_RefreshSeesAutoDownloadTurnedOff(t *testing.T) {
	withBookStores(t)
	fakeBookByID(t, 500, "Followed Title")
	followByHand(t, 500)
	cfg, _ := scanConfig(t)
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{3: volumeFiles("Followed Title", 1, 1, 150<<20)}, &searches)
	j := newBookJudge(t.Context(), cfg, followedBookStates(), bookScanSearch, files.BookOriginPastScan)
	if len(j.titles) != 1 {
		t.Fatalf("followed titles = %d, want 1", len(j.titles))
	}
	items, groups := j.judge([]nyaa.Row{scanRow(3, "Followed Title v01 (Digital) (Oak)", 150<<20)})
	if len(groups) != 1 || items[0].out.MediaID != 500 {
		t.Fatalf("judged %+v into %d groups", items[0].out, len(groups))
	}
	off := false
	if _, err := bookStore.Load().Update(func(all map[int]files.BookTitle) error {
		bt := all[500]
		bt.AutoDownload = &off
		all[500] = bt
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	j.refresh(groups)
	j.take(torrentsFake(t), groups, nil)
	if v := items[0].out; v.Verdict != files.BookScanSkipped || !strings.Contains(v.Reason, "auto-download is off") {
		t.Errorf("verdict = %+v, want skipped for auto-download off", v)
	}
	if searches != 0 {
		t.Errorf("searched AniList %d times for a followed title", searches)
	}
}

// A followed title AniList can't be read for while the page is added stays followed: refresh asks
// the records, not AniList, and keeps the media it judged with (decisions/239).
func TestBookJudge_RefreshKeepsATitleAniListCantRead(t *testing.T) {
	withBookStores(t)
	fakeBookByID(t, 500, "Followed Title")
	followByHand(t, 500)
	cfg, _ := scanConfig(t)
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{3: volumeFiles("Followed Title", 1, 1, 150<<20)}, &searches)
	j := newBookJudge(t.Context(), cfg, followedBookStates(), bookScanSearch, files.BookOriginPastScan)
	items, groups := j.judge([]nyaa.Row{scanRow(3, "Followed Title v01 (Digital) (Oak)", 150<<20)})
	aniListDown(t)
	if states := followedBookStates(); len(states) != 0 {
		t.Fatalf("followedBookStates with AniList down = %d titles, want none (the case this guards)", len(states))
	}
	j.refresh(groups)
	j.take(torrentsFake(t), groups, nil)
	if v := items[0].out; v.Verdict != files.BookScanTaken {
		t.Errorf("verdict = %+v, want taken: the title is still followed", v)
	}
	if len(j.titles) != 1 || j.titles[0].media.Id != 500 {
		t.Errorf("next pages' titles = %d, want the followed title kept", len(j.titles))
	}
}

// By default the scans ask AniList nothing: every release is filed by its own title, and a release
// of a followed title still goes to that title, matched from memory (decisions/291).
func TestJudgeBookScan_AniListOffByDefault(t *testing.T) {
	withBookStores(t)
	cfg, books := scanConfig(t)
	if cfg.BookScanAniList {
		t.Fatal("book_scan_anilist is on by default")
	}
	harem := "Harem Camp"
	searches := 0
	stubBookScan(t, map[string][]anilist.BookMedia{"Harem Camp": {{Id: 500, Format: anilist.MediaFormatManga, Title: anilist.Title{Romaji: &harem}}}},
		map[int][]nyaa.TorrentFile{1: volumeFiles("Harem Camp", 1, 1, 130<<20), 6: volumeFiles("Drops of God", 5, 5, 150<<20)}, &searches)
	drops := finishedManga(10)
	backend := torrentsFake(t)
	scan, retry := judgeBookScan(cfg, backend, []bookTitleState{{media: drops, title: files.BookTitle{MediaID: drops.Id, ByHand: true}}}, []nyaa.Row{
		scanRow(1, "Harem Camp v01 (2026) (Digital) (Ushi)", 130<<20),
		scanRow(6, "Drops of God v05 (Digital) (Rillant)", 150<<20),
	})
	got := verdicts(scan)
	if searches != 0 || retry {
		t.Errorf("AniList searched %d times (retry %v), want none", searches, retry)
	}
	if v := got[1]; v.Verdict != files.BookScanTaken || v.MediaID != 0 || v.Title != "Harem Camp" {
		t.Errorf("Harem Camp: %+v, want taken under its own title", v)
	}
	if v := got[6]; v.Verdict != files.BookScanSkipped || v.MediaID != drops.Id || v.Reason != followedScanReason {
		t.Errorf("the followed title's release: %+v, want it left to its own downloads", v)
	}
	_ = books
}

// With AniList on, a search it refuses doesn't fail the release: it is filed by its own title.
func TestJudgeBookScan_AniListRefusedFilesByName(t *testing.T) {
	withBookStores(t)
	cfg, _ := scanConfig(t)
	cfg.BookScanAniList = true
	prevSearch, prevFiles := bookScanSearch, bookFileList
	t.Cleanup(func() { bookScanSearch, bookFileList = prevSearch, prevFiles })
	bookScanSearch = func(string) ([]anilist.BookMedia, error) { return nil, anilist.ErrBudgetLow }
	bookFileList = func(int) ([]nyaa.TorrentFile, error) { return volumeFiles("Harem Camp", 1, 1, 130<<20), nil }
	scan, retry := judgeBookScan(cfg, torrentsFake(t), nil, []nyaa.Row{scanRow(1, "Harem Camp v01 (2026) (Digital) (Ushi)", 130<<20)})
	if v := verdicts(scan)[1]; v.Verdict != files.BookScanTaken || retry {
		t.Errorf("verdict %+v, retry %v; want taken by name, no retry", v, retry)
	}
}

// A release named with bare numbers only is numbered by its files' marked volumes; a chapter's bare
// number says it isn't a volume, instead of "owned already".
func TestJudgeBookScan_NumbersFromTheFiles(t *testing.T) {
	withBookStores(t)
	cfg, _ := scanConfig(t)
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{
		1: {{Name: "The Apothecary Diaries Volume 01.epub", SizeBytes: 5 << 20}, {Name: "The Apothecary Diaries Volume 02.epub", SizeBytes: 5 << 20}},
		2: {{Name: "Chainsaw Man 231.cbz", SizeBytes: 4 << 20}},
	}, &searches)
	scan, _ := judgeBookScan(cfg, torrentsFake(t), nil, []nyaa.Row{
		scanRow(1, "The Apothecary Diaries 01-02 [J-Novel Club] [CleanBookGuy]", 10<<20),
		scanRow(2, "Chainsaw Man 231 (2026)", 4<<20),
	})
	got := verdicts(scan)
	if got[1].Verdict != files.BookScanTaken {
		t.Errorf("bare numbers the files mark as volumes: %+v, want taken", got[1])
	}
	if v := got[2]; v.Verdict != files.BookScanSkipped || !strings.Contains(v.Reason, "isn't one of the title's volumes") {
		t.Errorf("a chapter's bare number: %+v", v)
	}
}

// A retry keeps what the try before settled: a release skipped after reading its files isn't read
// again, only the one that failed is.
func TestScanDailyBooks_RetryJudgesOnlyWhatFailed(t *testing.T) {
	withBookStores(t)
	dir := t.TempDir()
	sweeps := files.NewSweepStore(filepath.Join(dir, "sweeps"))
	sweepStore.Store(sweeps)
	SetBookScanStore(files.NewBookScanStore(filepath.Join(dir, files.BookScanFileName)))
	t.Cleanup(func() { sweepStore.Store(nil); SetBookScanStore(nil) })
	cfg, _ := scanConfig(t)
	cfg.BookScanKinds = []string{nyaa.BookFileManga}
	searches := 0
	stubBookScan(t, nil, nil, &searches)
	reads := map[int]int{}
	gone := true
	bookFileList = func(id int) ([]nyaa.TorrentFile, error) {
		reads[id]++
		switch {
		case id == 5:
			return []nyaa.TorrentFile{{Name: "Liar Liar v01.epub", SizeBytes: 5 << 20}}, nil
		case id == 3 && gone:
			return nil, errors.New("page gone")
		}
		return volumeFiles("Gone Title", 1, 1, 150<<20), nil
	}
	if err := sweeps.Save(files.SweepRun{ReadAt: time.Now().Add(-time.Hour), Newest: map[string]int64{}, Rows: []nyaa.Row{
		scanRow(5, "Liar Liar v01 [Yen Press]", 5<<20),
		scanRow(3, "Gone Title v01 (Digital) (Ushi)", 150<<20),
	}}, 7); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	scanDailyBooks(cfg, torrentsFake(t), nil, now)
	gone = false
	scanDailyBooks(cfg, torrentsFake(t), nil, now.Add(bookScanRetry+time.Minute))
	// The picking step reads a taken release's list once more (from the file-list cache in the app).
	if reads[5] != 1 || reads[3] < 2 {
		t.Errorf("file lists read: %v, want the skipped one once and the failed one again", reads)
	}
	if view, _ := GetBookScan(cfg); view.Waiting || view.Last == nil || verdicts(*view.Last)[3].Verdict != files.BookScanTaken || verdicts(*view.Last)[5].Verdict != files.BookScanSkipped {
		t.Errorf("after the retry: %+v", view)
	}
}

// stubKitsu answers the details lookup from a map of title to hits.
func stubKitsu(t *testing.T, hits map[string][]kitsu.Manga) {
	t.Helper()
	prev := bookDetailsSearch
	bookDetailsSearch = func(term string) ([]kitsu.Manga, error) { return hits[term], nil }
	t.Cleanup(func() { bookDetailsSearch = prev })
}

// Kitsu's name files every group's release of a series in one folder, its volume count numbers a
// bare release, and its one-shot makes a single numberless file volume 1 (decisions/294).
func TestJudgeBookScan_KitsuDetails(t *testing.T) {
	withBookStores(t)
	cfg, books := scanConfig(t)
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{
		1: volumeFiles("Kaette Kudasai Akutsu-san", 1, 2, 150<<20),
		2: volumeFiles("Please Go Home, Miss Akutsu!", 3, 3, 150<<20),
		3: {{Name: "Goodbye, Eri (2023) (Digital) (1r0n).cbz", SizeBytes: 320 << 20}},
		4: {{Name: "Look Back (2022) (Digital) (1r0n).cbz", SizeBytes: 300 << 20}},
	}, &searches)
	akutsu := kitsu.Manga{Canonical: "Kaette Kudasai! Akutsu-san", English: "Please Go Home, Miss Akutsu!", Subtype: "manga", Volumes: 11,
		Names: []string{"Kaette Kudasai! Akutsu-san", "Please Go Home, Miss Akutsu!"}}
	stubKitsu(t, map[string][]kitsu.Manga{
		"Kaette Kudasai! Akutsu-san":   {akutsu},
		"Please Go Home, Miss Akutsu!": {akutsu},
		"Goodbye, Eri":                 {{Canonical: "Sayonara Eri", English: "Goodbye, Eri", Subtype: "oneshot", Volumes: 1, Names: []string{"Sayonara Eri", "Goodbye, Eri"}}},
	})
	backend := torrentsFake(t)
	scan, _ := judgeBookScan(cfg, backend, nil, []nyaa.Row{
		scanRow(1, "Kaette Kudasai! Akutsu-san v01-02 (2023) (Digital) (1r0n)", 300<<20),
		scanRow(2, "Please Go Home, Miss Akutsu! v03 (2024) (Digital) (Ushi)", 150<<20),
		scanRow(3, "Goodbye, Eri (2023) (Digital) (1r0n)", 320<<20),
		scanRow(4, "Look Back (2022) (Digital) (1r0n)", 300<<20),
	})
	got := verdicts(scan)
	for _, id := range []int{1, 2, 3} {
		if got[id].Verdict != files.BookScanTaken {
			t.Errorf("release %d: %+v, want taken", id, got[id])
		}
	}
	if got[1].Title != "Kaette Kudasai! Akutsu-san" || got[2].Title != got[1].Title {
		t.Errorf("titles %q and %q, want both Kitsu's canonical name", got[1].Title, got[2].Title)
	}
	if v := got[4]; v.Verdict != files.BookScanSkipped {
		t.Errorf("a numberless release Kitsu doesn't know: %+v, want skipped", v)
	}
	all, _ := bookDownloadStore.Load().All()
	dirs := map[string]bool{}
	for hash, rec := range all {
		if p, ok := backend.Placement(hash); ok {
			dirs[p.SeriesDir] = true
		}
		if rec.NyaaID == 3 && (len(rec.Volumes) != 1 || rec.Volumes[0] != (nyaa.NumberRange{From: 1, To: 1})) {
			t.Errorf("the one-shot's volumes = %v, want 1", rec.Volumes)
		}
	}
	if !dirs[filepath.Join(books, "Manga", "Kaette Kudasai! Akutsu-san")] || !dirs[filepath.Join(books, "Manga", "Sayonara Eri")] || len(dirs) != 2 {
		t.Errorf("folders = %v, want one for the series and one for the one-shot", dirs)
	}
}

// A light novel's records never count as a same-named manga's volumes; a running series' Kitsu
// count doesn't cap what is taken; a slash in the title becomes a dash in the folder.
func TestJudgeBookScan_KindsCountsAndSlashes(t *testing.T) {
	withBookStores(t)
	cfg, books := scanConfig(t)
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{
		1: {{Name: "Tanya v01.epub", SizeBytes: 5 << 20}, {Name: "Tanya v02.epub", SizeBytes: 5 << 20}},
		2: volumeFiles("The Saga of Tanya the Evil", 1, 3, 150<<20),
		3: volumeFiles("Chainsaw Man", 1, 19, 150<<20),
		4: volumeFiles("Killing me", 1, 1, 150<<20),
	}, &searches)
	stubKitsu(t, map[string][]kitsu.Manga{
		// Kitsu's main entry is the first part: finished, 11 volumes.
		"Chainsaw Man": {{Canonical: "Chainsaw Man", Subtype: "manga", Volumes: 11, Status: "finished", Names: []string{"Chainsaw Man"}}},
		"KILLING ME":   {{Canonical: "Killing me/Killing you", Subtype: "manga", Volumes: 3, Status: "current", Names: []string{"Killing me/Killing you", "KILLING ME"}}},
	})
	backend := torrentsFake(t)
	scan, _ := judgeBookScan(cfg, backend, nil, []nyaa.Row{
		scanRow(1, "The Saga of Tanya the Evil v01-02 [Yen Press]", 10<<20),
		scanRow(2, "The Saga of Tanya the Evil v01-03 (Digital) (Oak)", 450<<20),
		scanRow(3, "Chainsaw Man v01-19 (2020-2025) (Digital) (1r0n)", 19*150<<20),
		scanRow(4, "KILLING ME v01 (2026) (Digital) (Ushi)", 150<<20),
	})
	got := verdicts(scan)
	for id := 1; id <= 4; id++ {
		if got[id].Verdict != files.BookScanTaken {
			t.Errorf("release %d: %+v, want taken", id, got[id])
		}
	}
	all, _ := bookDownloadStore.Load().All()
	for hash, rec := range all {
		switch rec.NyaaID {
		case 2:
			if len(rec.Files) != 3 {
				t.Errorf("the manga took %d files, want all 3: the novels are another kind", len(rec.Files))
			}
		case 3:
			if len(rec.Files) != 19 {
				t.Errorf("Chainsaw Man took %d files, want 19: Kitsu's count of 11 (one part) doesn't cap it", len(rec.Files))
			}
		case 4:
			if p, _ := backend.Placement(hash); p.SeriesDir != filepath.Join(books, "Manga", "Killing me-Killing you") {
				t.Errorf("folder %q, want the slash as a dash", p.SeriesDir)
			}
		}
	}
}

// With a books folder for manga only, a light novel is skipped and says why; the manga beside it is
// still taken: no folder for a kind isn't a stop of the scan (decisions/295).
func TestJudgeBookScan_NoFolderForAKind(t *testing.T) {
	withBookStores(t)
	cfg, _ := scanConfig(t)
	cfg.DownloadRoots[0].BookKinds = []string{nyaa.BookFileManga}
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{
		1: {{Name: "Liar Liar v01.epub", SizeBytes: 5 << 20}},
		2: volumeFiles("Harem Camp", 1, 1, 130<<20),
	}, &searches)
	scan, retry := judgeBookScan(cfg, torrentsFake(t), nil, []nyaa.Row{
		scanRow(1, "Liar Liar v01 [Yen Press]", 5<<20),
		scanRow(2, "Harem Camp v01 (2026) (Digital) (Ushi)", 130<<20),
	})
	got := verdicts(scan)
	if v := got[1]; v.Verdict != files.BookScanSkipped || !strings.Contains(v.Reason, "no books folder takes light novels") {
		t.Errorf("the light novel: %+v", v)
	}
	if got[2].Verdict != files.BookScanTaken || retry {
		t.Errorf("the manga: %+v (retry %v), want taken", got[2], retry)
	}
}
