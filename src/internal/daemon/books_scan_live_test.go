package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	appenv "github.com/taurzon5/Nyaanchiver/src/internal/env"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/kitsu"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"github.com/taurzon5/Nyaanchiver/src/internal/vpncheck"
)

// Live dry run of the daily and the past book scan (decisions/291, decisions/292): Nyaa's real
// English Literature listings and file lists, AniList's real searches, the real judge and fixed
// rule. The adds go to the fake qBittorrent, throwaway records and a scratch books folder, so
// nothing downloads and nothing of the user's is touched. It writes what each release came to, and
// what a taken one would download and where, to NYAANCHIVER_MEASURE_OUT (else the test log).
//
// Only runs with NYAANCHIVER_LIVE_NYAA=1, so `go test ./...` doesn't depend on the network.
// NYAANCHIVER_PAST_PAGES sets the past scan's pages (default 2); NYAANCHIVER_DAILY_HOURS how far
// back the daily scan's listing reads (default 48: a sweep after a day off).
func TestBookScansLiveDryRun(t *testing.T) {
	if appenv.Get("LIVE_NYAA") != "1" {
		t.Skip("set NYAANCHIVER_LIVE_NYAA=1 to dry-run the book scans against live Nyaa and AniList")
	}
	// Live requests go out only through the VPN (decisions/293).
	restoreTransport, err := vpncheck.Guard(nyaa.BaseHost(), vpncheck.AniList, kitsu.Host())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restoreTransport)
	restoreDelay := nyaa.SetRequestDelay(2)
	t.Cleanup(restoreDelay)
	downloads := withBookStores(t)
	cfg, books := scanConfig(t)
	cfg.MinSeeders = files.DefaultConfig().MinSeeders
	prevSpace := diskSpace
	diskSpace = func(string) (uint64, uint64, error) { return 1 << 50, 1 << 49, nil }
	t.Cleanup(func() { diskSpace = prevSpace })
	backend := torrentsFake(t)
	prevDetails := bookDetailsSearch
	bookDetailsSearch = kitsu.Search
	t.Cleanup(func() { bookDetailsSearch = prevDetails })

	var out strings.Builder
	fmt.Fprintf(&out, "Book scans dry run, %s (min_seeders %d, kinds %v, anilist %v, details %v)\n", time.Now().Format(time.RFC3339),
		cfg.MinSeeders, cfg.BookScanKinds, cfg.BookScanAniList, cfg.BookScanDetails)

	hours := envInt("DAILY_HOURS", 48)
	start := time.Now()
	rows, pages, err := nyaa.ReadListing(nyaa.LiteratureEnglish, 0, time.Now().Add(-time.Duration(hours)*time.Hour))
	if err != nil {
		t.Fatalf("reading the listing: %v", err)
	}
	fmt.Fprintf(&out, "\n== Daily scan: %d uploads of the last %d h, %d listing pages\n", len(rows), hours, pages)
	scan, retry := judgeBookScan(cfg, backend, nil, rows)
	fmt.Fprintf(&out, "judged in %s, retry %v\n", time.Since(start).Round(time.Second), retry)
	seeders := map[int]string{}
	for _, r := range rows {
		seeders[nyaa.ParseNyaaID(r.DetailURL)] = r.Seeders
	}
	writeDryRun(&out, scan.Releases, seeders, downloads, backend, books)

	pastPages := envInt("PAST_PAGES", 2)
	start = time.Now()
	if _, err := StartPastScan(cfg, backend, PastScanRequest{Pages: pastPages, MaxGB: 100000}); err != nil {
		t.Fatalf("StartPastScan: %v", err)
	}
	var st PastScanStatus
	for deadline := time.Now().Add(45 * time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		if st = GetPastScan(); !st.Running {
			break
		}
	}
	t.Cleanup(func() { StopPastScan() })
	fmt.Fprintf(&out, "\n== Past scan: %d pages by seeders, ended %q %s in %s; %d judged, %d taken\n", pastPages, st.End, st.Error,
		time.Since(start).Round(time.Second), st.Judged, st.Taken)
	reasons := make([]string, 0, len(st.Skipped))
	for r := range st.Skipped {
		reasons = append(reasons, r)
	}
	sort.Slice(reasons, func(i, k int) bool { return st.Skipped[reasons[i]] > st.Skipped[reasons[k]] })
	for _, r := range reasons {
		fmt.Fprintf(&out, "  skipped %4d  %s\n", st.Skipped[r], r)
	}
	writeDryRun(&out, st.Releases, nil, downloads, backend, books)

	if path := appenv.Get("MEASURE_OUT"); path != "" {
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Log(out.String())
}

// writeDryRun lists each release's verdict with what its name reads as, and for a taken one its
// record: the files it would download, their volumes and its folder.
func writeDryRun(out *strings.Builder, releases []files.BookScanRelease, seeders map[int]string, downloads *files.BookDownloadStore, backend *torrents.FakeBackend, books string) {
	all, _ := downloads.All()
	byNyaa := map[int]files.BookDownload{}
	for _, rec := range all {
		byNyaa[rec.NyaaID] = rec
	}
	for _, r := range releases {
		rel := nyaa.ParseBookRelease(r.Name)
		media := "-"
		if r.MediaID != 0 {
			media = strconv.Itoa(r.MediaID)
		}
		seed := ""
		if s, ok := seeders[r.NyaaID]; ok {
			seed = " seeders " + s
		}
		fmt.Fprintf(out, "\n[%s] %s\n  %d · %s%s · kind %q · anilist %s · title %q\n  reads: title %q alts %v vols %v ch %v unmarked %v src %q pub %q fan_tl %v groups %v\n",
			r.Verdict, r.Name, r.NyaaID, sizeLabel(r.SizeBytes), seed, r.Kind, media, r.Title,
			rel.Title, rel.AltTitles, rel.Volumes, rel.Chapters, rel.Unmarked, rel.Source, rel.Publisher, rel.FanTL, rel.Groups)
		if r.Reason != "" {
			fmt.Fprintf(out, "  why: %s\n", r.Reason)
		}
		if rec, ok := byNyaa[r.NyaaID]; ok && r.Verdict == files.BookScanTaken {
			dir := ""
			if p, ok := backend.Placement(rec.Hash); ok {
				dir, _ = filepath.Rel(books, p.SeriesDir)
			}
			fmt.Fprintf(out, "  takes %d files (%s), volumes %v, format %q, origin %s, folder %q\n",
				len(rec.Files), sizeLabel(rec.SizeBytes), rec.Volumes, rec.Format, rec.Origin, dir)
			for i, f := range rec.Files {
				if i == 3 && len(rec.Files) > 4 {
					fmt.Fprintf(out, "    … %d more\n", len(rec.Files)-3)
					break
				}
				fmt.Fprintf(out, "    %s\n", f)
			}
		}
	}
}

func sizeLabel(b int64) string {
	if b >= 1<<30 {
		return fmt.Sprintf("%.1f GiB", float64(b)/(1<<30))
	}
	return fmt.Sprintf("%.0f MiB", float64(b)/(1<<20))
}

// envInt is a NYAANCHIVER_ (or AAD_) number from the environment, def when unset (decisions/227).
func envInt(name string, def int) int {
	if n, err := strconv.Atoi(appenv.Get(name)); err == nil && n > 0 {
		return n
	}
	return def
}
