package daemon

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// seededRow is a Literature listing row with its seeders.
func seededRow(id int, name string, size int64, seeders int) nyaa.Row {
	r := scanRow(id, name, size)
	r.Seeders = fmt.Sprint(seeders)
	return r
}

// stubPastScanPages serves pages[i] as page i+1 and an empty page after them; asked collects the
// pages read.
func stubPastScanPages(t *testing.T, pages [][]nyaa.Row, asked *[]int) {
	t.Helper()
	prev := bookLiteraturePage
	bookLiteraturePage = func(query string, page int) ([]nyaa.Row, error) {
		*asked = append(*asked, page)
		if page <= len(pages) {
			return pages[page-1], nil
		}
		return nil, nil
	}
	t.Cleanup(func() {
		bookLiteraturePage = prev
		pastScanMu.Lock()
		pastScanState, pastScanCancel = PastScanStatus{}, nil
		pastScanMu.Unlock()
	})
}

// waitPastScan waits for the running past scan to end and returns its status.
func waitPastScan(t *testing.T) PastScanStatus {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if st := GetPastScan(); !st.Running {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the past scan didn't end")
	return PastScanStatus{}
}

// The past scan reads by seeders and stops at the first release with too few; what passes is taken
// with origin past-scan; a release already downloaded (here by the daily scan) is skipped, not
// counted as taken again; the size budget skips a release larger than what is left (decisions/292).
func TestPastScan_ReadsBySeedersWithinTheBudget(t *testing.T) {
	downloads := withBookStores(t)
	cfg, _ := scanConfig(t)
	cfg.BookDailyScan = false // the past scan doesn't need it
	backend := torrentsFake(t)
	searches := 0
	stubBookScan(t, nil, map[int][]nyaa.TorrentFile{
		1: volumeFiles("Old Title", 1, 3, 100<<20),
		2: volumeFiles("Big Title", 1, 10, 100<<20),
		3: volumeFiles("Small Title", 1, 1, 50<<20),
		4: volumeFiles("Daily Title", 1, 1, 100<<20),
		5: volumeFiles("Dead Title", 1, 1, 100<<20),
		6: volumeFiles("Pair Title", 1, 1, 100<<20),
		7: volumeFiles("Pair Title", 2, 2, 100<<20),
	}, &searches)
	// The daily scan took release 4 already.
	if err := downloads.Update(func(all map[string]files.BookDownload) error {
		all[strings.Repeat("4", 40)] = files.BookDownload{Hash: strings.Repeat("4", 40), NyaaID: 4, Name: "Daily Title", Kind: "manga", Origin: files.BookOriginScan}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var asked []int
	stubPastScanPages(t, [][]nyaa.Row{
		{
			seededRow(1, "Old Title v01-03 (2019) (Digital) (Oak)", 300<<20, 40),
			seededRow(2, "Big Title v01-10 (2018) (Digital) (Oak)", 1000<<20, 30),
			seededRow(3, "Small Title v01 (2017) (Digital) (Oak)", 50<<20, 20),
			seededRow(4, "Daily Title v01 (2026) (Digital) (Oak)", 100<<20, 10),
		},
		{
			// Two releases of one title, each fitting what is left but not both together.
			seededRow(6, "Pair Title v01 (2016) (Digital) (Oak)", 100<<20, 9),
			seededRow(7, "Pair Title v02 (2016) (Digital) (Oak)", 100<<20, 9),
			seededRow(5, "Dead Title v01 (2015) (Digital) (Oak)", 100<<20, 2),
		},
	}, &asked)

	started, err := StartPastScan(cfg, backend, PastScanRequest{MaxGB: 0.5})
	if err != nil {
		t.Fatalf("StartPastScan: %v", err)
	}
	if started.Pages != pastScanDefaultPages || started.MinSeeders != cfg.MinSeeders {
		t.Errorf("defaults = %+v", started)
	}
	st := waitPastScan(t)
	if st.End != PastScanEndFinished || st.PagesRead != 2 || len(asked) != 2 {
		t.Fatalf("ended %q after %d pages (asked %v), want finished after 2: %+v", st.End, st.PagesRead, asked, st)
	}
	verdict := map[int]files.BookScanRelease{}
	for _, r := range st.Releases {
		verdict[r.NyaaID] = r
	}
	if verdict[1].Verdict != files.BookScanTaken || verdict[3].Verdict != files.BookScanTaken {
		t.Errorf("taken: 1 %+v, 3 %+v", verdict[1], verdict[3])
	}
	if v := verdict[2]; v.Verdict != files.BookScanSkipped || !strings.Contains(v.Reason, "budget") {
		t.Errorf("the release past the budget: %+v", v)
	}
	if v := verdict[4]; v.Verdict != files.BookScanSkipped || v.Reason != "already downloaded" {
		t.Errorf("the daily scan's release: %+v, want skipped as already downloaded", v)
	}
	if _, judged := verdict[5]; judged {
		t.Error("a release under the seeders was judged")
	}
	// 512 MiB: 300 + 50 taken leaves 162, so one Pair release fits and the other doesn't.
	taken, overBudget := 0, 0
	for _, v := range []files.BookScanRelease{verdict[6], verdict[7]} {
		switch {
		case v.Verdict == files.BookScanTaken:
			taken++
		case v.Verdict == files.BookScanSkipped && strings.Contains(v.Reason, "budget"):
			overBudget++
		}
	}
	if taken != 1 || overBudget != 1 {
		t.Errorf("one title's two releases past the budget together: %+v %+v, want one taken, one over budget", verdict[6], verdict[7])
	}
	if st.Taken != 3 || st.TakenBytes != 450<<20 || st.Judged != 6 || st.Skipped["already downloaded"] != 1 {
		t.Errorf("counts: taken %d (%d bytes), judged %d, skipped %v", st.Taken, st.TakenBytes, st.Judged, st.Skipped)
	}
	all, _ := downloads.All()
	for _, rec := range all {
		if rec.NyaaID == 1 && rec.Origin != files.BookOriginPastScan {
			t.Errorf("origin = %q, want past-scan", rec.Origin)
		}
	}
}

// Start refuses a second scan, a bad request, books off and no books folder; Stop ends a running one.
func TestPastScan_StartAndStop(t *testing.T) {
	withBookStores(t)
	cfg, books := scanConfig(t)
	backend := torrentsFake(t)
	searches := 0
	stubBookScan(t, nil, nil, &searches)
	release := make(chan struct{})
	prev := bookLiteraturePage
	bookLiteraturePage = func(string, int) ([]nyaa.Row, error) {
		<-release
		return []nyaa.Row{seededRow(9, "Some Title v01 (Digital)", 100<<20, 50)}, nil
	}
	t.Cleanup(func() {
		bookLiteraturePage = prev
		pastScanMu.Lock()
		pastScanState, pastScanCancel = PastScanStatus{}, nil
		pastScanMu.Unlock()
	})

	if _, err := StartPastScan(cfg, backend, PastScanRequest{Pages: 101}); !errors.Is(err, ErrPastScanRequest) {
		t.Errorf("101 pages = %v, want ErrPastScanRequest", err)
	}
	off := *cfg
	off.BooksEnabled, off.BooksHandDownloads = false, false
	if _, err := StartPastScan(&off, backend, PastScanRequest{}); !errors.Is(err, ErrBooksOff) {
		t.Errorf("books off = %v, want ErrBooksOff", err)
	}
	gone := *cfg
	gone.DownloadRoots = []files.DownloadRoot{{Name: "books", Path: books + "-unmounted", Kind: files.RootKindBooks}}
	if _, err := StartPastScan(&gone, backend, PastScanRequest{}); !errors.Is(err, ErrNoBooksFolder) {
		t.Errorf("no books folder = %v, want ErrNoBooksFolder", err)
	}

	if _, err := StartPastScan(cfg, backend, PastScanRequest{}); err != nil {
		t.Fatalf("StartPastScan: %v", err)
	}
	if _, err := StartPastScan(cfg, backend, PastScanRequest{}); !errors.Is(err, ErrPastScanRunning) {
		t.Errorf("a second scan = %v, want ErrPastScanRunning", err)
	}
	if !StopPastScan() {
		t.Error("Stop found nothing running")
	}
	close(release)
	if st := waitPastScan(t); st.End != PastScanEndStopped || st.Taken != 0 {
		t.Errorf("after Stop: %+v, want stopped with nothing taken", st)
	}
	if StopPastScan() {
		t.Error("Stop with nothing running said it stopped one")
	}
}

// AniList refusing a search to keep its budget makes the past scan wait and ask again.
func TestPastScanSearch_WaitsForTheBudget(t *testing.T) {
	prevSearch, prevWait := bookScanSearch, pastScanBudgetWait
	t.Cleanup(func() { bookScanSearch, pastScanBudgetWait = prevSearch, prevWait })
	pastScanBudgetWait = time.Millisecond
	calls := 0
	title := "Old Title"
	bookScanSearch = func(string) ([]anilist.BookMedia, error) {
		calls++
		if calls < 3 {
			return nil, anilist.ErrBudgetLow
		}
		return []anilist.BookMedia{{Id: 7, Title: anilist.Title{Romaji: &title}}}, nil
	}
	found, err := pastScanSearch(t.Context())("Old Title")
	if err != nil || len(found) != 1 || calls != 3 {
		t.Errorf("found %v, err %v after %d calls; want the title on the third", found, err, calls)
	}
}

// Nyaa not answering a release's page makes the past scan wait and ask again.
func TestPastScanFiles_WaitsOutNyaa(t *testing.T) {
	prevFiles, prevWait := bookFileList, pastScanNyaaWait
	t.Cleanup(func() { bookFileList, pastScanNyaaWait = prevFiles, prevWait })
	pastScanNyaaWait = time.Millisecond
	calls := 0
	bookFileList = func(int) ([]nyaa.TorrentFile, error) {
		calls++
		if calls < 2 {
			return nil, fmt.Errorf("view 1: %w", nyaa.ErrNyaaUnavailable)
		}
		return volumeFiles("Old Title", 1, 1, 100<<20), nil
	}
	if list, err := pastScanFiles(t.Context())(1); err != nil || len(list) != 1 || calls != 2 {
		t.Errorf("list %d files, err %v after %d calls; want the list on the second", len(list), err, calls)
	}
}
