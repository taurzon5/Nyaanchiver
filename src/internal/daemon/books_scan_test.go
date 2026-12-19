package daemon

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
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

// The scan's verdicts: a release AniList knows is taken and its title followed; one it doesn't
// know is taken into a folder named after its name's title, and two such titles never share a
// folder; a followed title's release goes through its own rule; bundles, chapters, excluded words
// and kinds the scan doesn't take are skipped with why; of two releases of one title, the fixed rule
// takes the one covering more and skips the other (decisions/291).
func TestJudgeBookScan_Verdicts(t *testing.T) {
	downloads := withBookStores(t)
	fakeBookByID(t, 500, "Harem Camp")
	cfg, books := scanConfig(t)
	cfg.BookScanKinds = []string{nyaa.BookFileManga}
	cfg.BookScanExclude = []string{"avif"}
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
		5: files.BookScanSkipped, 6: files.BookScanTaken, 7: files.BookScanSkipped, 8: files.BookScanSkipped, 9: files.BookScanSkipped}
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
	if ids, _ := FollowedBookIDs(); !ids[500] {
		t.Error("the title AniList knows wasn't followed")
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
	if len(all) != 4 {
		t.Fatalf("records = %d, want 4", len(all))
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
	// scan's own releases still read as taken, and the followed title's too.
	again, _ := judgeBookScan(cfg, backend, followed, rows)
	if n, _ := downloads.All(); len(n) != 4 {
		t.Errorf("records after judging again = %d, want the same 4", len(n))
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
	cfg.BookScanUnmatched = false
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
