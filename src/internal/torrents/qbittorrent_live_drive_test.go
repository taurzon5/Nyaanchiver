package torrents

import (
	"bytes"
	"context"
	appenv "github.com/taurzon5/Nyaanchiver/src/internal/env"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestQBitLiveLibraryDriveAway takes the library's drive away under a real qBittorrent
// (decisions/284): the library sits under a folder the downloader mounts as a whole (drive/, the
// mount point), so removing drive/library removes it inside qBittorrent too, as an unmounted drive
// does. drive/ is read-only, as a mount point owned by root is to qBittorrent's user: measured on
// 5.3.0 (2026-12-10), a qBittorrent that can write the mount point recreates the library at its
// next write, before any poll sees it gone, which is the limit decisions/284 records. A
// finished, seeding torrent whose drive goes is stopped, the folder is not recreated, and once it
// is back it is started, rechecked and seeds again with the same bytes. A torrent half downloaded
// is held the same way and runs again once the drive is back. Runs against the containers of
// scripts/qbittorrent-live.sh, like TestQBitLive.
func TestQBitLiveLibraryDriveAway(t *testing.T) {
	if appenv.Get("LIVE_QBITTORRENT") != "1" {
		t.Skip("set NYAANCHIVER_LIVE_QBITTORRENT=1 and the NYAANCHIVER_QBIT_* variables to run against a real qBittorrent")
	}
	need := func(key string) string {
		v := appenv.Get(key)
		if v == "" {
			t.Fatalf("%s is not set (run scripts/qbittorrent-live.sh up again)", appenv.Prefix+key)
		}
		return v
	}
	library := need("QBIT_DRIVE_LIBRARY")
	seedData := need("QBIT_SEED_DATA")
	settings := QBitSettings{
		URL: need("QBIT_URL"), Username: "admin", Password: need("QBIT_PASSWORD"), Category: "aad-live-drive",
		PathMap: []QBitPathMapping{{App: library, QBittorrent: need("QBIT_DRIVE_LIBRARY_IN_QBIT")}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	login := func(address string) *qbitClient {
		t.Helper()
		c, err := newQBitClient(address, settings.Username, settings.Password, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.login(ctx); err != nil {
			t.Fatalf("login to %s: %v", address, err)
		}
		return c
	}
	admin := login(settings.URL)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	packMagnet, singleMagnet := need("QBIT_PACK_MAGNET"), need("QBIT_SINGLE_MAGNET")
	packHash, _ := InfoHash(packMagnet)
	singleHash, _ := InfoHash(singleMagnet)
	hidden := library + ".away"
	drive := filepath.Dir(library)
	// The mount point is read-only to qBittorrent's user, which is this user (PUID): it is opened
	// only for the moment the test moves the library away or back.
	must(os.Chmod(drive, 0o555))
	move := func(from, to string) {
		t.Helper()
		must(os.Chmod(drive, 0o755))
		err := os.Rename(from, to)
		must(os.Chmod(drive, 0o555))
		must(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(drive, 0o755)
		if pathExists(hidden) && !pathExists(library) {
			_ = os.Rename(hidden, library)
		}
		cctx, ccancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer ccancel()
		_ = admin.remove(cctx, packHash, true)
		_ = admin.remove(cctx, singleHash, true)
	})

	b := NewQBitBackend(t.TempDir(), func() (QBitSettings, error) { return settings, nil })
	b.pollInterval = 500 * time.Millisecond
	defer b.Close()
	completed := make(chan string, 8)
	var mu sync.Mutex
	var failures []error
	b.SetCallbacks(func(hash string) { completed <- hash }, func(hash string, err error) {
		mu.Lock()
		failures = append(failures, err)
		mu.Unlock()
	})
	if _, err := b.Ensure(library); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	state := func(hash string) qbitTorrent {
		list, err := admin.info(ctx, settings.Category, hash)
		if err != nil || len(list) != 1 {
			return qbitTorrent{}
		}
		return list[0]
	}
	notRunning := func(hash string) bool { s := state(hash); return qbitIsStopped(s.State) || qbitIsFailed(s) }
	// awayAndBack takes the drive away: the torrent must stop (or fail on its next write) and the
	// library must not come back on its own; then it brings the drive back.
	awayAndBack := func(hash, what string) {
		t.Helper()
		move(library, hidden)
		if !qbitWaitFor(10*time.Second, func() bool { return notRunning(hash) }) {
			t.Fatalf("%s: still running with its library gone: %+v", what, state(hash))
		}
		time.Sleep(3 * time.Second)
		if pathExists(library) {
			t.Fatalf("%s: qBittorrent recreated the missing library folder", what)
		}
		t.Logf("%s, drive away: state %s at %.0f%%, library not recreated", what, state(hash).State, state(hash).Progress*100)
		move(hidden, library)
	}

	// 1. A finished, seeding torrent: stopped while the drive is away, seeding again with the same
	// bytes once it is back (started, then rechecked: needs no peer).
	must(b.SetPlacement(PlacementRequest{Hash: packHash, SeriesDir: "Live Show", Kind: PlacementPack, PartFiles: true}))
	if _, err := b.Add(packMagnet); err != nil {
		t.Fatalf("Add: %v", err)
	}
	select {
	case <-completed:
	case <-time.After(2 * time.Minute):
		t.Fatalf("the pack did not complete: %+v", state(packHash))
	}
	must(b.FinalizePlacement(packHash))
	same := func(when string) {
		t.Helper()
		for _, rel := range []string{"Live Show - 01.mkv", "Live Show - 02.mkv", filepath.Join("Extras", "NCOP.mkv")} {
			got, errA := os.ReadFile(filepath.Join(library, "Live Show", "LivePack", rel))
			seed, errB := os.ReadFile(filepath.Join(seedData, "LivePack", rel))
			if errA != nil || errB != nil || !bytes.Equal(got, seed) {
				t.Errorf("%s: %s differs from the seed (%v / %v)", when, rel, errA, errB)
			}
		}
	}
	same("finished")
	if !qbitWaitFor(20*time.Second, func() bool { info, _ := b.Get(packHash); return info.Status == "seeding" }) {
		t.Fatalf("not seeding after it finished: %+v", state(packHash))
	}
	awayAndBack(packHash, "seeding pack")
	if !qbitWaitFor(30*time.Second, func() bool { info, _ := b.Get(packHash); return info.Status == "seeding" }) {
		t.Fatalf("not seeding again after the library came back: %+v", state(packHash))
	}
	same("after seeding resumed")

	// 2. A torrent half downloaded: held while the drive is away, running again once it is back.
	// Whether it then completes depends on finding its peer again, which these two containers with
	// no tracker don't always do, so only "running" is checked.
	must(b.SetPlacement(PlacementRequest{Hash: singleHash, SeriesDir: "Live Show", Kind: PlacementEpisode, Season: 1,
		RenameVideo: "Live Show - S01E03", PartFiles: true}))
	if _, err := b.Add(singleMagnet); err != nil {
		t.Fatalf("Add: %v", err)
	}
	// 128 KiB/s: the 2 MiB episode takes about 16 s, long enough to catch it half downloaded.
	if _, err := admin.call(ctx, http.MethodPost, "torrents/setDownloadLimit", url.Values{"hashes": {singleHash}, "limit": {"131072"}}); err != nil {
		t.Fatalf("torrents/setDownloadLimit: %v", err)
	}
	if !qbitWaitFor(60*time.Second, func() bool { p := state(singleHash).Progress; return p > 0.05 && p < 0.7 }) {
		t.Fatalf("never caught the episode half downloaded: %+v", state(singleHash))
	}
	awayAndBack(singleHash, "downloading episode")
	if !qbitWaitFor(15*time.Second, func() bool { s := state(singleHash); return s.State != "" && !notRunning(singleHash) }) {
		t.Fatalf("not running again once the library came back: %+v", state(singleHash))
	}
	t.Logf("downloading episode, drive back: state %s at %.0f%%", state(singleHash).State, state(singleHash).Progress*100)

	// 3. A mount point qBittorrent can write (one it owns, root in a container): it recreates the
	// library at its next write, before a poll sees it gone (measured). That folder has no marker,
	// so the poll holds the torrent all the same, and the gate holds the library (decisions/290).
	// It needs the episode receiving data, which these containers don't always manage after a
	// restart: without it, there is nothing to make qBittorrent write, and this part is skipped.
	if _, err := admin.call(ctx, http.MethodPost, "torrents/setDownloadLimit", url.Values{"hashes": {singleHash}, "limit": {"65536"}}); err != nil {
		t.Fatalf("torrents/setDownloadLimit: %v", err)
	}
	if !qbitWaitFor(20*time.Second, func() bool { return state(singleHash).DlSpeed > 0 }) {
		t.Logf("writable mount point: skipped, the episode receives nothing (%+v)", state(singleHash))
	} else {
		must(os.Chmod(drive, 0o755))
		must(os.Rename(library, hidden))
		if !qbitWaitFor(10*time.Second, func() bool { return notRunning(singleHash) }) {
			t.Fatalf("writable mount point: still running with its library gone: %+v", state(singleHash))
		}
		recreated, foreign := pathExists(library), b.LibraryForeign(library)
		t.Logf("writable mount point: library recreated %v, read as foreign %v, state %s", recreated, foreign, state(singleHash).State)
		if recreated && !foreign {
			t.Fatal("writable mount point: the folder qBittorrent recreated was taken as the library")
		}
		time.Sleep(2 * time.Second)
		if !notRunning(singleHash) {
			t.Fatalf("writable mount point: the torrent runs again in the recreated folder: %+v", state(singleHash))
		}
		// The drive is mounted again over the stray folder: here, the stray folder goes.
		must(os.RemoveAll(library))
		must(os.Rename(hidden, library))
		must(os.Chmod(drive, 0o555))
		if !qbitWaitFor(15*time.Second, func() bool { s := state(singleHash); return s.State != "" && !notRunning(singleHash) }) {
			t.Fatalf("writable mount point: not running again once the library came back: %+v", state(singleHash))
		}
	}

	mu.Lock()
	t.Logf("failure callbacks on the way: %v", failures)
	mu.Unlock()
	must(b.Remove(singleHash, false))
	must(b.Remove(packHash, false))
}
