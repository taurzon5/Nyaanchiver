package torrents

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

const testHash = "0123456789abcdef0123456789abcdef01234567"

func noFile(string) bool { return false }

func plan(t *testing.T, req PlacementRequest, paths ...string) []PlacedFile {
	t.Helper()
	files, err := planFiles(req, paths, noFile, noFile)
	if err != nil {
		t.Fatalf("planFiles: %v", err)
	}
	return files
}

func TestPlanFiles_EpisodeGoesToSeasonFolder(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "Frieren", Kind: PlacementEpisode, Season: 1}
	files := plan(t, req, "[SubsPlease] Frieren - 05 (1080p).mkv")
	if got, want := files[0].Path, "Frieren/Season 01/[SubsPlease] Frieren - 05 (1080p).mkv"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlanFiles_EpisodeRenameOnlyTouchesTheSingleVideo(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "Frieren", Kind: PlacementEpisode, Season: 2, RenameVideo: "Frieren - S02E05"}
	files := plan(t, req, "Release/ep05.mkv", "Release/ep05.ass")
	if got, want := files[0].Path, "Frieren/Season 02/Frieren - S02E05.mkv"; got != want {
		t.Fatalf("video: got %q, want %q", got, want)
	}
	if got, want := files[1].Path, "Frieren/Season 02/ep05.ass"; got != want {
		t.Fatalf("subtitle keeps its name: got %q, want %q", got, want)
	}
}

func TestPlanFiles_EpisodeWithTwoVideosKeepsRawNames(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "S", Kind: PlacementEpisode, Season: 1, RenameVideo: "S - S01E01"}
	files := plan(t, req, "R/ep01.mkv", "R/NCOP.mkv")
	if filepath.Base(files[0].Path) != "ep01.mkv" || filepath.Base(files[1].Path) != "NCOP.mkv" {
		t.Fatalf("two videos must keep raw names, got %v", files)
	}
}

func TestPlanFiles_PackKeepsItsOwnLayout(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "Kaguya", Kind: PlacementPack}
	files := plan(t, req, "[EMBER] Kaguya S1+S2/Season 1/S01E01.mkv", "[EMBER] Kaguya S1+S2/Season 2/S02E01.mkv")
	if got, want := files[0].Path, "Kaguya/[EMBER] Kaguya S1+S2/Season 1/S01E01.mkv"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, want := files[1].Path, "Kaguya/[EMBER] Kaguya S1+S2/Season 2/S02E01.mkv"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlanFiles_MovieGoesToSpecials(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "Kimetsu", Kind: PlacementMovie}
	files := plan(t, req, "Mugen Train/Mugen Train (2020).mkv")
	if got, want := files[0].Path, "Kimetsu/Specials/Mugen Train (2020).mkv"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlanFiles_SameFlatNameInOneTorrentStaysUnique(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "S", Kind: PlacementEpisode, Season: 1}
	files := plan(t, req, "R/a/ep.mkv", "R/b/ep.mkv")
	if files[0].Path == files[1].Path {
		t.Fatalf("two files must not share a destination: %v", files)
	}
}

func TestPlanFiles_ExistingOrClaimedDestinationGetsTheHash(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "S", Kind: PlacementEpisode, Season: 1}
	exists := func(p string) bool { return p == "S/Season 01/ep.mkv" }
	files, err := planFiles(req, []string{"ep.mkv"}, exists, noFile)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := files[0].Path, "S/Season 01/ep [01234567].mkv"; got != want {
		t.Fatalf("a file already on disk must not be adopted: got %q, want %q", got, want)
	}

	taken := func(p string) bool { return p == "S/Season 01/ep.mkv" }
	files, err = planFiles(req, []string{"ep.mkv"}, noFile, taken)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := files[0].Path, "S/Season 01/ep [01234567].mkv"; got != want {
		t.Fatalf("a path another placement claims must not be shared: got %q, want %q", got, want)
	}
}

func TestPlanFiles_RejectsPathsLeavingTheTorrent(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "S", Kind: PlacementPack}
	if _, err := planFiles(req, []string{"../../etc/passwd"}, noFile, noFile); err == nil {
		t.Fatal("a path outside the torrent must be rejected")
	}
}

func TestPlacementStore_RegisterKeepsTheFirstPlacement(t *testing.T) {
	s := newPlacementStore("")
	first := PlacementRequest{Hash: testHash, SeriesDir: "A", Kind: PlacementEpisode, Season: 1}
	if _, err := s.register(first); err != nil {
		t.Fatal(err)
	}
	if _, err := s.register(PlacementRequest{Hash: testHash, SeriesDir: "B", Kind: PlacementPack}); err != nil {
		t.Fatal(err)
	}
	p, _ := s.get(testHash)
	if p.SeriesDir != "A" {
		t.Fatalf("the frozen placement must win, got %q", p.SeriesDir)
	}
}

func TestPlacementStore_RejectsBadRequests(t *testing.T) {
	s := newPlacementStore("")
	for _, req := range []PlacementRequest{
		{SeriesDir: "A", Kind: PlacementEpisode},
		{Hash: testHash, SeriesDir: "/abs/olute", Kind: PlacementEpisode},
		{Hash: testHash, SeriesDir: "../escape", Kind: PlacementEpisode},
		{Hash: testHash, SeriesDir: "A", Kind: "nope"},
	} {
		if _, err := s.register(req); err == nil {
			t.Errorf("register(%+v) should fail", req)
		}
	}
}

func TestPlacementStore_PersistsAcrossLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), placementsFileName)
	s := newPlacementStore(path)
	if _, err := s.register(PlacementRequest{Hash: testHash, SeriesDir: "A", Kind: PlacementEpisode, Season: 3}); err != nil {
		t.Fatal(err)
	}
	reloaded := newPlacementStore(path)
	p, ok := reloaded.get(testHash)
	if !ok || p.Season != 3 {
		t.Fatalf("placement must survive a reload, got %+v %v", p, ok)
	}
}

// A placements table that can't be read (here an old placements.json that fails to import on every
// start) is not an empty table: each start saves what it changed and never deletes the rows it
// could not read, so the previous run's placements are still there once the table reads again
// (decisions/246).
func TestPlacementStore_AnUnreadableTableKeepsTheRowsItCouldNotRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), placementsFileName)
	if err := os.WriteFile(path, []byte(`{"broken`), 0o644); err != nil {
		t.Fatal(err)
	}
	const hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	first := newPlacementStore(path)
	if first.readable() {
		t.Fatal("a table whose import failed must not read as loaded")
	}
	if _, err := first.register(PlacementRequest{Hash: hashA, SeriesDir: "A", Kind: PlacementEpisode, Season: 1}); err != nil {
		t.Fatal(err)
	}
	// The next start: the import fails again, and the store knows no placement.
	second := newPlacementStore(path)
	if _, err := second.register(PlacementRequest{Hash: hashB, SeriesDir: "B", Kind: PlacementEpisode, Season: 1}); err != nil {
		t.Fatal(err)
	}
	if err := second.forget(hashB); err != nil {
		t.Fatal(err)
	}
	if _, err := second.register(PlacementRequest{Hash: hashB, SeriesDir: "B", Kind: PlacementEpisode, Season: 1}); err != nil {
		t.Fatal(err)
	}
	// The user moves the broken file away: the table reads again, with both runs' placements.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	third := newPlacementStore(path)
	if !third.readable() {
		t.Fatal("the table should read once the broken file is gone")
	}
	if _, ok := third.get(hashA); !ok {
		t.Error("the first run's placement was deleted by a run that could not read it")
	}
	if p, ok := third.get(hashB); !ok || p.SeriesDir != "B" {
		t.Errorf("the second run's placement = %+v, %v", p, ok)
	}
}

// newPlaced registers an episode placement over a temp library, plans it with the given torrent
// files and writes them at their final paths, as a finished download leaves them.
func newPlaced(t *testing.T, paths ...string) (*placementStore, Placement, string) {
	t.Helper()
	lib := t.TempDir()
	store := newPlacementStore(filepath.Join(t.TempDir(), placementsFileName))
	req := PlacementRequest{Hash: testHash, SeriesDir: "Show", Kind: PlacementEpisode, Season: 1}
	if _, err := store.register(req); err != nil {
		t.Fatal(err)
	}
	files, err := planFiles(req, paths, func(string) bool { return false }, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := store.get(testHash)
	stored.Files = files
	if err := store.update(stored); err != nil {
		t.Fatal(err)
	}
	placed := stored.Resolve(lib)
	for _, f := range placed.Files {
		if err := os.MkdirAll(filepath.Dir(f.Path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.Path, []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return store, placed, lib
}

func TestRemovePlacedFiles_DeletesFilesAndEmptyFoldersOnly(t *testing.T) {
	_, p, lib := newPlaced(t, "ep.mkv")
	if err := os.WriteFile(filepath.Join(lib, "Show", "tvshow.nfo"), []byte("<tvshow/>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := RemovePlacedFiles(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(lib, "Show")); !os.IsNotExist(err) {
		t.Fatalf("the emptied season and series folders must go (an nfo alone counts as empty): %v", err)
	}
	if _, err := os.Stat(lib); err != nil {
		t.Fatalf("the library root must stay: %v", err)
	}
}

func TestRemovePlacedFiles_LeavesOtherFilesOfTheSeries(t *testing.T) {
	_, p, lib := newPlaced(t, "ep.mkv")
	other := filepath.Join(lib, "Show", "Season 01", "other.mkv")
	if err := os.WriteFile(other, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := RemovePlacedFiles(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("another episode in the folder must survive: %v", err)
	}
}

func TestPlacementVideoPaths(t *testing.T) {
	p := Placement{Files: []PlacedFile{{Path: "/l/S/b.mkv"}, {Path: "/l/S/a.ass"}, {Path: "/l/S/a.mkv"}}}
	got := p.VideoPaths()
	if len(got) != 2 || got[0] != "/l/S/a.mkv" || got[1] != "/l/S/b.mkv" {
		t.Fatalf("VideoPaths = %v", got)
	}
}

// Jellyfin leaves an episode .nfo sidecar and a .chapters folder next to a video. Deleting the
// torrent must not leave them keeping Season NN/ and the series folder alive (decisions/106, 110).
func TestRemovePlacedFiles_ClearsJellyfinLeftovers(t *testing.T) {
	_, p, lib := newPlaced(t, "ep.mkv")
	season := filepath.Join(lib, "Show", "Season 01")
	if err := os.WriteFile(filepath.Join(season, "ep.nfo"), []byte("<episode/>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(season, ".chapters"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(season, ".chapters", "ep.xml"), []byte("<chapters/>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "Show", "tvshow.nfo"), []byte("<tvshow/>"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := RemovePlacedFiles(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(lib, "Show")); !os.IsNotExist(err) {
		t.Fatalf("leftover metadata must not keep the series folder: %v", err)
	}
}

func TestPlacementResolve(t *testing.T) {
	p := Placement{PlacementRequest: PlacementRequest{SeriesDir: "Show"}, Files: []PlacedFile{{Torrent: "a.mkv", Path: "Show/Season 01/a.mkv"}}}
	r := p.Resolve("/lib")
	if r.SeriesDir != "/lib/Show" || r.Files[0].Path != "/lib/Show/Season 01/a.mkv" || r.Files[0].Torrent != "a.mkv" {
		t.Fatalf("Resolve = %+v", r)
	}
	if p.Files[0].Path != "Show/Season 01/a.mkv" {
		t.Fatal("Resolve must not modify the stored placement")
	}
	if same := p.Resolve(""); same.SeriesDir != "Show" {
		t.Fatalf("an empty root leaves paths relative, got %q", same.SeriesDir)
	}
}

// keep_data, then the same torrent comes back (the pass re-downloads the episode): the kept
// placement is reused with its frozen map — the re-add resumes into the files instead of planning
// a [hash] copy. It stays Kept until the daemon's sweep sees the torrent back in the session: the
// add may still fail.
func TestPlacementStore_ReAddedKeptPlacementResumes(t *testing.T) {
	s := newPlacementStore("")
	req := PlacementRequest{Hash: testHash, SeriesDir: "Show", Kind: PlacementEpisode, Season: 1}
	if _, err := s.register(req); err != nil {
		t.Fatal(err)
	}
	p, _ := s.get(testHash)
	p.Files = []PlacedFile{{Torrent: "ep.mkv", Path: "Show/Season 01/ep.mkv"}}
	if err := s.update(p); err != nil {
		t.Fatal(err)
	}
	if err := s.setKept(testHash, true); err != nil {
		t.Fatal(err)
	}
	again, err := s.register(req)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Kept || len(again.Files) != 1 || again.Files[0].Path != "Show/Season 01/ep.mkv" {
		t.Fatalf("the re-add must reuse the kept placement, still kept, with its frozen map; got %+v", again)
	}
}

func TestRemovePlacedFiles_RefusesAnUnresolvedPlacement(t *testing.T) {
	p := Placement{PlacementRequest: PlacementRequest{Hash: testHash, SeriesDir: "Show"}, Files: []PlacedFile{{Path: "Show/Season 01/ep.mkv"}}}
	if err := RemovePlacedFiles(p); err == nil {
		t.Fatal("relative paths would resolve against the working directory; must refuse")
	}
}

// Registering a hash again keeps its placement but refreshes CreatedAt: the daemon's orphan sweep
// waits out the gap between registration and the add by that timestamp, for a re-add too.
func TestPlacementStore_ReRegisterRefreshesCreatedAt(t *testing.T) {
	s := newPlacementStore("")
	req := PlacementRequest{Hash: testHash, SeriesDir: "Show", Kind: PlacementEpisode, Season: 1}
	if _, err := s.register(req); err != nil {
		t.Fatal(err)
	}
	p, _ := s.get(testHash)
	p.CreatedAt = p.CreatedAt.Add(-48 * time.Hour)
	if err := s.update(p); err != nil {
		t.Fatal(err)
	}
	again, err := s.register(req)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(again.CreatedAt) > time.Minute {
		t.Fatalf("re-registering must refresh CreatedAt, got %v", again.CreatedAt)
	}
}

func TestRemovePlacedFiles_RemovesStagedFiles(t *testing.T) {
	lib, staging := t.TempDir(), t.TempDir()
	p := Placement{
		PlacementRequest: PlacementRequest{Hash: testHash, SeriesDir: "Show", Kind: PlacementEpisode, IncompleteRoot: staging},
		Files:            []PlacedFile{{Torrent: "ep.mkv", Path: filepath.Join("Show", "Season 01", "ep.mkv")}},
	}.Resolve(lib)
	staged := p.StagingPath(p.Files[0])
	if err := os.MkdirAll(filepath.Dir(staged), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := RemovePlacedFiles(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(staging, testHash)); err == nil {
		t.Errorf("%s must be removed", filepath.Join(staging, testHash))
	}
	if _, err := os.Stat(staging); err != nil {
		t.Error("the incomplete folder itself must stay")
	}
}

// The picker's unticked files (PlacementRequest.Skip, Nyaa's paths) come out Skipped. Nyaa names
// the torrent's top folder like the client; a client without it, or with another top folder,
// still matches by the path inside (decisions/165).
func TestPlanFiles_MarksTheUntickedFilesSkipped(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "Kimetsu", Kind: PlacementPack,
		Skip: []string{"[Trix] Kimetsu S01-05/S02/ep01.mkv", "[Trix] Kimetsu S01-05/NCOP.mkv"}}
	files := plan(t, req, "[Trix] Kimetsu S01-05/S01/ep01.mkv", "[Trix] Kimetsu S01-05/S02/ep01.mkv", "[Trix] Kimetsu S01-05/NCOP.mkv")
	got := []bool{files[0].Skipped, files[1].Skipped, files[2].Skipped}
	if want := []bool{false, true, true}; !reflect.DeepEqual(got, want) {
		t.Fatalf("skipped = %v, want %v", got, want)
	}
	files = plan(t, req, "S01/ep01.mkv", "S02/ep01.mkv", "NCOP.mkv")
	got = []bool{files[0].Skipped, files[1].Skipped, files[2].Skipped}
	if want := []bool{false, true, true}; !reflect.DeepEqual(got, want) {
		t.Fatalf("skipped without the top folder = %v, want %v", got, want)
	}
	files = plan(t, PlacementRequest{Hash: testHash, SeriesDir: "Kimetsu", Kind: PlacementPack}, "Pack/ep01.mkv")
	if files[0].Skipped {
		t.Fatal("no Skip skips nothing")
	}
}
