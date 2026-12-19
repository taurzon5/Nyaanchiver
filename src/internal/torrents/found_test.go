package torrents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanFiles_FoundKeepsTheFilesOnDiskAndSkipsTheRest(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "my rips", Kind: PlacementPack, Existing: map[string]string{
		"[Group] Show (01-02)/Show - 01.mkv": "my rips/one.mkv",
		// A client laying the files out without the top folder still finds it.
		"[Group] Show (01-02)/Show - 02.mkv": "my rips/sub/two.mkv",
	}}
	files := plan(t, req, "[Group] Show (01-02)/Show - 01.mkv", "Show - 02.mkv", "[Group] Show (01-02)/NCOP.mkv")
	if files[0].Path != "my rips/one.mkv" || files[0].Skipped {
		t.Errorf("first file: %+v", files[0])
	}
	if files[1].Path != filepath.FromSlash("my rips/sub/two.mkv") || files[1].Skipped {
		t.Errorf("second file: %+v", files[1])
	}
	if !files[2].Skipped {
		t.Errorf("a file not on disk must be skipped: %+v", files[2])
	}
}

func TestRemovePlacedFiles_KeepsFoundFilesWhileTheSettingIsOn(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "rips", "one.mkv")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := Placement{
		PlacementRequest: PlacementRequest{Hash: testHash, SeriesDir: "rips", Kind: PlacementPack, Existing: map[string]string{"T/one.mkv": "rips/one.mkv"}},
		Files:            []PlacedFile{{Torrent: "T/one.mkv", Path: "rips/one.mkv"}},
	}
	restore := SetKeepFoundFiles(true)
	defer restore()
	if err := RemovePlacedFiles(p.Resolve(root)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("a found file was deleted with keep_found_files on: %v", err)
	}
	SetKeepFoundFiles(false)
	if err := RemovePlacedFiles(p.Resolve(root)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("with keep_found_files off the app manages the files: %v", err)
	}
}

func TestFakeRemove_KeepsFoundFiles(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "rips", "one.mkv")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	restore := SetKeepFoundFiles(true)
	defer restore()
	f := NewFakeBackend()
	if err := f.SetPlacement(PlacementRequest{Hash: testHash, SeriesDir: "rips", RootPath: root, Kind: PlacementPack,
		Existing: map[string]string{"T/one.mkv": "rips/one.mkv"}}); err != nil {
		t.Fatal(err)
	}
	placed, err := f.PlaceFiles(testHash, []string{"T/one.mkv"})
	if err != nil {
		t.Fatal(err)
	}
	if !placed.Completed {
		t.Error("a found placement is complete from the start")
	}
	if err := f.Remove(testHash, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the file went with the torrent: %v", err)
	}
	if _, ok := f.Placement(testHash); ok {
		t.Error("the placement should be forgotten")
	}
}

// A torrent adopted from disk is added from its .torrent file (no swarm needed for its file list),
// renamed onto the files where they are, started and rechecked (decisions/289); the file not on disk is never
// downloaded, and the placement is complete from the start (decisions/215).
func TestQBit_FoundTorrentIsAddedOverTheFilesOnDisk(t *testing.T) {
	q := newQBitTest(t)
	b := q.backend
	elsewhere := t.TempDir()
	disk := filepath.Join(elsewhere, "my rips", "renamed 01.mkv")
	if err := os.MkdirAll(filepath.Dir(disk), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(disk, []byte("episode one"), 0o644); err != nil {
		t.Fatal(err)
	}
	data := MakeMetafile("Pack", 4, []MetafileEntry{{Path: "Show - 01.mkv", Data: []byte("episode one")}, {Path: "Show - 02.mkv", Data: []byte("episode two")}})
	meta, err := ParseMetainfo(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SetPlacement(PlacementRequest{Hash: meta.InfoHash, SeriesDir: "my rips", RootPath: elsewhere, Kind: PlacementPack,
		Existing: map[string]string{"Pack/Show - 01.mkv": "my rips/renamed 01.mkv"}}); err != nil {
		t.Fatal(err)
	}
	n := len(q.fake.callLog())
	if _, err := b.AddMetafile(data); err != nil {
		t.Fatal(err)
	}
	b.poll()
	calls := strings.Join(q.callsSince(n), "\n")
	for _, want := range []string{
		"upload " + meta.InfoHash,
		"add " + meta.InfoHash + " savepath=" + elsewhere,
		"rename " + meta.InfoHash + " Pack/Show - 01.mkv -> my rips/renamed 01.mkv",
		"filePrio " + meta.InfoHash + " ids=1 priority=0",
		"start " + meta.InfoHash,
		"recheck " + meta.InfoHash,
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("calls lack %q:\n%s", want, calls)
		}
	}
	p, _ := b.Placement(meta.InfoHash)
	if !p.Completed || p.Files[0].Skipped || !p.Files[1].Skipped {
		t.Errorf("placement = %+v", p)
	}
	if _, err := b.AddMetafile(data); err == nil {
		t.Error("adding the same torrent from its file again must be refused")
	}
}
