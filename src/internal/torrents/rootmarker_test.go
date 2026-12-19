package torrents

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// newSwapTest is a backend on a fake qBittorrent that has NOT connected yet, with two download
// paths a test can move a folder between: the first exists, the second doesn't yet.
func newSwapTest(t *testing.T) (*QBitBackend, string, string) {
	t.Helper()
	fake := newFakeQBit(t)
	lib := t.TempDir()
	b := NewQBitBackend(t.TempDir(), func() (QBitSettings, error) {
		return QBitSettings{URL: fake.server.URL, Username: "admin", Password: "secret", Category: "aad"}, nil
	})
	b.pollInterval = time.Hour
	t.Cleanup(func() { _ = b.Close() })
	first := filepath.Join(lib, "a")
	if err := os.Mkdir(first, 0o755); err != nil {
		t.Fatal(err)
	}
	return b, first, filepath.Join(lib, "b")
}

// moveAway simulates what the user does in a file manager: the download folder (marker
// included) is moved somewhere else and an empty folder is left at the configured path.
func moveAway(t *testing.T, downloadPath string) string {
	t.Helper()
	moved := downloadPath + "-moved-by-the-user"
	if err := os.Rename(downloadPath, moved); err != nil {
		t.Fatalf("simulating the move: %v", err)
	}
	if err := os.MkdirAll(downloadPath, 0755); err != nil {
		t.Fatalf("recreating the empty download folder: %v", err)
	}
	return moved
}

func readMarker(t *testing.T, path string) string {
	t.Helper()
	id, err := readRootID(path)
	if err != nil {
		t.Fatalf("reading marker %s: %v", path, err)
	}
	return id
}

// A folder the user moved, trashed or replaced loses its marker: it is held, never swapped on its
// own. Ensure neither latches the swap nor marks the folder, and LibraryForeign says so until the
// user adopts it; the adoption marks it with the recorded id and latches the swap once, through
// other Ensure calls (decisions/034, decisions/290).
func TestRootSwapIsHeldUntilTheUserAdoptsIt(t *testing.T) {
	b, downloadPath, _ := newSwapTest(t)
	if _, err := b.Ensure(downloadPath); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	if b.ConsumeRootSwap() {
		t.Error("a first run has no recorded root, so it must not be reported as a swap")
	}
	id := readMarker(t, filepath.Join(downloadPath, RootMarkerName))
	if id == "" {
		t.Fatal("Ensure must write the root marker inside the download folder")
	}
	if got := readMarker(t, b.idPath); got != id {
		t.Errorf("recorded id = %q, want the marker's %q", got, id)
	}
	if b.LibraryForeign(downloadPath) {
		t.Fatal("the library on record must not read as foreign")
	}
	if err := b.AdoptLibrary(downloadPath); !errors.Is(err, ErrLibraryNotHeld) {
		t.Fatalf("adopting the library on record = %v, want ErrLibraryNotHeld", err)
	}

	moveAway(t, downloadPath)
	for i := 0; i < 2; i++ {
		if _, err := b.Ensure(downloadPath); err != nil {
			t.Fatalf("Ensure %d after the move: %v", i+1, err)
		}
	}
	if b.ConsumeRootSwap() {
		t.Fatal("a folder that lost its marker must be held, not swapped on its own")
	}
	if got := readMarker(t, filepath.Join(downloadPath, RootMarkerName)); got != "" {
		t.Fatalf("the held folder was marked (%q): the next check would take it as the library", got)
	}
	if !b.LibraryForeign(downloadPath) {
		t.Fatal("the folder without the marker must read as foreign")
	}

	if err := b.AdoptLibrary(downloadPath); err != nil {
		t.Fatalf("AdoptLibrary: %v", err)
	}
	if readMarker(t, filepath.Join(downloadPath, RootMarkerName)) != id {
		t.Error("the adopted folder must carry the recorded id")
	}
	if b.LibraryForeign(downloadPath) {
		t.Error("the adopted folder must no longer read as foreign")
	}
	for i := 0; i < 2; i++ {
		if _, err := b.Ensure(downloadPath); err != nil {
			t.Fatalf("Ensure %d after the adoption: %v", i+1, err)
		}
	}
	if !b.ConsumeRootSwap() {
		t.Fatal("the adoption must latch the swap for the next check, through other Ensure calls")
	}
	if b.ConsumeRootSwap() {
		t.Error("consuming the swap must clear it")
	}
}

// A folder carrying another library's marker is held the same way: the app never takes a folder as
// its library on its own (decisions/290).
func TestAnotherLibrarysMarkerIsHeld(t *testing.T) {
	b, library, _ := newSwapTest(t)
	if _, err := b.Ensure(library); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	if err := writeRootID(filepath.Join(library, RootMarkerName), "ffffffffffffffffffffffffffffffff"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Ensure(library); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if b.ConsumeRootSwap() || !b.LibraryForeign(library) {
		t.Fatal("a folder with another library's marker must be held, not swapped")
	}
}

// The marker travels with the folder, which makes the legitimate move a no-op: a user who
// moves the library AND repoints the config at the new location keeps their data.
func TestRootMovedAndRepointedIsNotASwap(t *testing.T) {
	b, pathA, pathB := newSwapTest(t)
	if _, err := b.Ensure(pathA); err != nil {
		t.Fatalf("Ensure(pathA): %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(pathB), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(pathA, pathB); err != nil {
		t.Fatalf("moving the folder: %v", err)
	}
	created, err := b.Ensure(pathB)
	if err != nil {
		t.Fatalf("Ensure(pathB): %v", err)
	}
	if b.ConsumeRootSwap() {
		t.Error("a folder moved with its marker is the same root; nothing should be redownloaded")
	}
	if !created {
		t.Error("the save path changed, so the backend must connect again for the new location")
	}
}

// An install with downloads but no recorded id has nothing to compare against, so adopting it
// silently is the only safe reading — the alternative wipes a healthy library.
func TestRootFirstRunAdoptsExistingFolder(t *testing.T) {
	b, downloadPath, _ := newSwapTest(t)
	if err := os.MkdirAll(filepath.Join(downloadPath, "abc123"), 0755); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if _, err := b.Ensure(downloadPath); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if b.ConsumeRootSwap() {
		t.Error("an existing download folder with no id on record must be adopted, not treated as swapped")
	}
}

// Hardlink mode kept the library's marker in <library>/.torrents. The first start after that mode
// went finds it there: not a swap, and the marker is written at its new place, the library itself.
func TestRootMarkerInTheOldTorrentsFolderIsNotASwap(t *testing.T) {
	b, library, _ := newSwapTest(t)
	const id = "0123456789abcdef0123456789abcdef"
	if err := writeRootID(b.idPath, id); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(library, legacyMarkerDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeRootID(filepath.Join(library, legacyMarkerDir, RootMarkerName), id); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Ensure(library); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if b.ConsumeRootSwap() {
		t.Fatal("the marker in the old .torrents folder must count: no swap")
	}
	if got := readMarker(t, filepath.Join(library, RootMarkerName)); got != id {
		t.Fatalf("marker in the library = %q, want the recorded id written there", got)
	}
}

// An empty .aad_root is a write that was cut short (older versions wrote it in place), not a
// folder that lost its marker: it is no swap, and the connect writes it whole (decisions/034).
func TestEmptyRootMarkerIsNotASwap(t *testing.T) {
	data, library := t.TempDir(), t.TempDir()
	idPath := filepath.Join(data, rootIDFileName)
	if err := os.WriteFile(idPath, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(library, RootMarkerName)
	if err := os.WriteFile(marker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	state, id, err := readMarkers(idPath, library)
	if err != nil || state != markersMatch || id != "abc" {
		t.Fatalf("readMarkers = (%v, %q, %v); want a match, id abc", state, id, err)
	}
	writeRootMarkers(idPath, library, id)
	if got := readMarker(t, marker); got != "abc" {
		t.Fatalf("marker after the connect = %q, want abc", got)
	}
}

// The markers are written only when they change, through a temp file: rewritten in place on every
// connect, a crash in between left an empty marker (decisions/034, decisions/225).
func TestRootMarkersAreWrittenOnlyWhenTheyChange(t *testing.T) {
	data, library := t.TempDir(), t.TempDir()
	idPath := filepath.Join(data, rootIDFileName)
	marker := filepath.Join(library, RootMarkerName)
	writeRootMarkers(idPath, library, "abc")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, p := range []string{idPath, marker} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	writeRootMarkers(idPath, library, "abc")
	for _, p := range []string{idPath, marker} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(old) {
			t.Errorf("%s was rewritten with the same id", p)
		}
	}
	if entries, _ := os.ReadDir(library); len(entries) != 1 {
		t.Errorf("the library holds %d entries after the writes, want only the marker", len(entries))
	}
}

// A library folder that isn't there may be a drive that isn't mounted: the markers never create it,
// and no id is recorded without the marker it pairs with (decisions/034).
func TestRootMarkersNeverCreateTheLibraryFolder(t *testing.T) {
	data := t.TempDir()
	idPath := filepath.Join(data, rootIDFileName)
	library := filepath.Join(t.TempDir(), "unmounted", "Animes")
	writeRootMarkers(idPath, library, "abc")
	if _, err := os.Stat(library); !os.IsNotExist(err) {
		t.Fatalf("the library folder was created: %v", err)
	}
	if _, err := os.Stat(idPath); !os.IsNotExist(err) {
		t.Errorf("the id was recorded without the library's marker: %v", err)
	}
}

// A first connect to a library that doesn't exist yet creates nothing and records no id, so the
// check, on this first run, still creates the folder (decisions/276); once it appears, the next
// pass marks it as a first run, not as a swapped library.
func TestMissingLibraryIsMarkedOnceItAppearsWithoutASwap(t *testing.T) {
	b, _, library := newSwapTest(t)
	if _, err := b.Ensure(library); err != nil {
		t.Fatalf("Ensure on a missing library: %v", err)
	}
	if _, err := os.Stat(library); !os.IsNotExist(err) {
		t.Fatalf("connecting created the library folder: %v", err)
	}
	if b.ConsumeRootSwap() {
		t.Fatal("a library with no id on record is no swap")
	}
	if b.LibraryOnRecord() {
		t.Fatal("no id is recorded before the library holds its marker: the first run's check must still create it")
	}

	if err := os.Mkdir(library, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Ensure(library); err != nil {
		t.Fatalf("Ensure once the library exists: %v", err)
	}
	if b.ConsumeRootSwap() {
		t.Fatal("the folder appearing after the connect was read as a swapped library")
	}
	id := readMarker(t, filepath.Join(library, RootMarkerName))
	if id == "" || readMarker(t, b.idPath) != id {
		t.Errorf("marker %q, recorded id %q: want the library marked and its id recorded", id, readMarker(t, b.idPath))
	}
	if !b.LibraryOnRecord() {
		t.Error("a marked library must be on record")
	}
}

// A library on record that is gone (its drive unmounted) is no swap while nothing is at its path,
// and it isn't created under the mount point. A connect that saw it missing, at start or for a
// download by hand, latches nothing, so the drive coming back with the marker is no swap either
// (decisions/276).
func TestVanishedLibraryComesBackWithoutASwap(t *testing.T) {
	b, library, _ := newSwapTest(t)
	if _, err := b.Ensure(library); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	unmounted := library + "-unmounted"
	if err := os.Rename(library, unmounted); err != nil {
		t.Fatal(err)
	}

	restarted := NewQBitBackend(filepath.Dir(b.idPath), b.settings)
	restarted.pollInterval = time.Hour
	t.Cleanup(func() { _ = restarted.Close() })
	for i := 0; i < 2; i++ {
		if _, err := restarted.Ensure(library); err != nil {
			t.Fatalf("Ensure %d while the library is missing: %v", i+1, err)
		}
	}
	if _, err := os.Stat(library); !os.IsNotExist(err) {
		t.Fatalf("the vanished library folder was created again: %v", err)
	}
	if !restarted.LibraryOnRecord() {
		t.Fatal("the id must stay on record while the library is missing")
	}

	if err := os.Rename(unmounted, library); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.Ensure(library); err != nil {
		t.Fatalf("Ensure once the library is back: %v", err)
	}
	if restarted.ConsumeRootSwap() {
		t.Fatal("the library came back with its marker and was read as a swap: its records would be cleared")
	}
}

// A library on record whose path comes back as an empty folder (created by hand, by the folder
// picker, or by qBittorrent writing on an unmounted drive's mount point) is held, never swapped on
// its own, until the user adopts it (decisions/290).
func TestVanishedLibraryRecreatedEmptyIsHeld(t *testing.T) {
	b, library, _ := newSwapTest(t)
	if _, err := b.Ensure(library); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	if err := os.RemoveAll(library); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Ensure(library); err != nil {
		t.Fatalf("Ensure after the library vanished: %v", err)
	}
	if b.ConsumeRootSwap() || b.LibraryForeign(library) {
		t.Fatal("a missing library is neither swapped nor foreign: it is missing")
	}
	if err := os.Mkdir(library, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Ensure(library); err != nil {
		t.Fatalf("Ensure once an empty folder is there: %v", err)
	}
	if b.ConsumeRootSwap() {
		t.Error("an empty folder in place of a library on record must be held, not swapped")
	}
	if !b.LibraryForeign(library) {
		t.Error("an empty folder in place of a library on record must read as foreign")
	}
}

// An id file that can't be read counts as on record: the check then stops on a missing library
// rather than create it under an empty mount point (decisions/276).
func TestUnreadableRecordedIdCountsAsOnRecord(t *testing.T) {
	b, _, _ := newSwapTest(t)
	if err := os.Mkdir(b.idPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if !b.LibraryOnRecord() {
		t.Error("an unreadable recorded id must count as on record")
	}
}
