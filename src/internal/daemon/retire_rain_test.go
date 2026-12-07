package daemon

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

func rainRecords() []files.EpisodeStruct {
	return []files.EpisodeStruct{
		{AnimeID: 1, EpisodeNumber: 1, EpisodeHash: "aaaa", LibraryPaths: []string{"/lib/Show/Show - 01.mkv"}},
		{AnimeID: 1, EpisodeNumber: 2, EpisodeHash: "bbbb"}, // rain had not finished it
		{AnimeID: 1, EpisodeNumber: 3, EpisodeHash: "cccc", LibraryPaths: []string{"/lib/Show/Show - 03.mkv"}, TorrentReleased: true},
		{AnimeID: 1, EpisodeNumber: 4}, // no torrent (in Shoko, say): not rain's
	}
}

func writeRainSession(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, rainSessionFile), []byte("bbolt"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The first start without rain (decisions/021): an organized episode keeps its record, released;
// an unfinished one is dropped so qBittorrent fetches it; the session is renamed so it runs once.
func TestRetireRain_ReleasesOrganizedAndDropsUnfinished(t *testing.T) {
	for _, legacy := range []string{"", "builtin"} {
		dir := writeRainSession(t)
		fm := &mockFileManagerForEpisodes{savedEpisodes: rainRecords()}
		if err := RetireRain(fm, dir, legacy); err != nil {
			t.Fatalf("%q: %v", legacy, err)
		}
		if !fm.savedEpisodes[0].TorrentReleased || !slices.Equal(fm.savedEpisodes[0].LibraryPaths, []string{"/lib/Show/Show - 01.mkv"}) {
			t.Errorf("%q: organized record = %+v, want released with its files", legacy, fm.savedEpisodes[0])
		}
		if !slices.Equal(fm.deletedEpisodeKeys, []files.EpisodeKey{{AnimeID: 1, Episode: 2}}) {
			t.Errorf("%q: dropped = %v, want only the unfinished episode 2", legacy, fm.deletedEpisodeKeys)
		}
		if fm.savedEpisodes[3].TorrentReleased {
			t.Errorf("%q: a record with no torrent was marked released", legacy)
		}
		if _, err := os.Stat(filepath.Join(dir, rainSessionFile)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%q: session.db still there: %v", legacy, err)
		}
		if _, err := os.Stat(filepath.Join(dir, rainRetiredFile)); err != nil {
			t.Errorf("%q: the retired session is missing: %v", legacy, err)
		}

		// Once: the next start finds no session and touches nothing, whatever qBittorrent added since.
		fm.savedEpisodes = append(fm.savedEpisodes, files.EpisodeStruct{AnimeID: 1, EpisodeNumber: 2, EpisodeHash: "dddd"})
		fm.deletedEpisodeKeys = nil
		if err := RetireRain(fm, dir, legacy); err != nil || len(fm.deletedEpisodeKeys) != 0 {
			t.Errorf("%q: second run: err %v, dropped %v", legacy, err, fm.deletedEpisodeKeys)
		}
	}
}

// An install that had switched to qBittorrent: its records are qBittorrent's, only rain's session
// is retired.
func TestRetireRain_AnInstallAlreadyOnQBittorrentKeepsItsRecords(t *testing.T) {
	dir := writeRainSession(t)
	fm := &mockFileManagerForEpisodes{savedEpisodes: rainRecords()}
	if err := RetireRain(fm, dir, "qbittorrent"); err != nil {
		t.Fatal(err)
	}
	if fm.savedEpisodes[0].TorrentReleased || len(fm.deletedEpisodeKeys) != 0 {
		t.Fatalf("records changed: %+v, dropped %v", fm.savedEpisodes[0], fm.deletedEpisodeKeys)
	}
	if _, err := os.Stat(filepath.Join(dir, rainRetiredFile)); err != nil {
		t.Fatalf("the session was not retired: %v", err)
	}
}

// No session: a new install, or one retired already. Nothing happens.
func TestRetireRain_NoSessionDoesNothing(t *testing.T) {
	fm := &mockFileManagerForEpisodes{savedEpisodes: rainRecords()}
	if err := RetireRain(fm, t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	if fm.savedEpisodes[0].TorrentReleased || len(fm.deletedEpisodeKeys) != 0 {
		t.Fatal("records changed without a rain session")
	}
}

// A failure at boot leaves the session and is retried by the pass, which refuses to run until it
// works.
func TestRetireRain_AFailureIsRetriedByThePass(t *testing.T) {
	dir := writeRainSession(t)
	fm := &mockFileManagerForEpisodes{savedEpisodes: rainRecords(), upsertErr: errors.New("disk full")}
	if err := RetireRain(fm, dir, ""); err == nil {
		t.Fatal("want the upsert error")
	}
	if _, err := os.Stat(filepath.Join(dir, rainSessionFile)); err != nil {
		t.Fatal("a failed retirement must keep the session for the retry")
	}
	if err := retryRainRetirement(nil); err == nil {
		t.Fatal("the retry must fail while the disk does")
	}
	fm.upsertErr = nil
	if err := retryRainRetirement(nil); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if err := retryRainRetirement(nil); err != nil {
		t.Fatalf("nothing left to retry: %v", err)
	}
	if !fm.savedEpisodes[0].TorrentReleased {
		t.Fatal("the retry did not release the organized record")
	}
}

// An unfinished download's placement is kept, so its files are never swept: a re-add of the same
// torrent resumes into them (decisions/137).
func TestRetireRain_KeepsTheFilesOfUnfinishedDownloads(t *testing.T) {
	dir := writeRainSession(t)
	placements := `{"bbbb":{"hash":"bbbb","series_dir":"Show","kind":"episode","season":1},"aaaa":{"hash":"aaaa","series_dir":"Show","kind":"episode","season":1,"completed":true}}`
	if err := os.WriteFile(filepath.Join(dir, "placements.json"), []byte(placements), 0o644); err != nil {
		t.Fatal(err)
	}
	fm := &mockFileManagerForEpisodes{savedEpisodes: rainRecords()}
	if err := RetireRain(fm, dir, ""); err != nil {
		t.Fatal(err)
	}
	rows, err := state.ForFile(filepath.Join(dir, "placements.json"), state.Map, nil).Rows()
	if err != nil {
		t.Fatal(err)
	}
	got, err := state.DecodeMap[string, struct {
		Kept bool `json:"kept"`
	}](rows, state.ParseStringKey)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got["bbbb"].Kept || got["aaaa"].Kept {
		t.Fatalf("placements = %+v; want only the unfinished bbbb kept", got)
	}
}

// Retried by the pass, the retirement runs while the torrent backend holds the placements: the Kept
// marks go through it. Written to the table by a second store, the backend never saw them, and the
// same pass's orphan sweep deleted the files the retirement promised to keep (decisions/021).
func TestRetireRain_ARetryKeepsTheFilesThroughTheRunningBackend(t *testing.T) {
	dir := writeRainSession(t)
	fm := &mockFileManagerForEpisodes{savedEpisodes: rainRecords(), upsertErr: errors.New("disk full")}
	if err := RetireRain(fm, dir, ""); err == nil {
		t.Fatal("want the upsert error")
	}
	// The backend opens after the boot, holding the unfinished download's placement.
	lib := t.TempDir()
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = lib
	if err := backend.SetPlacement(torrents.PlacementRequest{Hash: "bbbb", SeriesDir: "Show", Kind: torrents.PlacementEpisode, Season: 1}); err != nil {
		t.Fatal(err)
	}
	fm.upsertErr = nil
	if err := retryRainRetirement(backend); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if p, _ := backend.Placement("bbbb"); !p.Kept {
		t.Fatal("the retry marked the placement Kept where the running backend doesn't read it")
	}
}

// Hardlink mode's seeding copy of a library file goes (the library keeps the data); a file the
// library doesn't hold stays.
func TestRemoveLinkedSeedingCopies(t *testing.T) {
	lib := t.TempDir()
	seed := filepath.Join(lib, ".torrents", "abc", "Pack")
	if err := os.MkdirAll(seed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(lib, "Show"), 0o755); err != nil {
		t.Fatal(err)
	}
	copy01, extra := filepath.Join(seed, "01.mkv"), filepath.Join(seed, "NCOP.mkv")
	for _, p := range []string{copy01, extra} {
		if err := os.WriteFile(p, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	linked := filepath.Join(lib, "Show", "Show - 01.mkv")
	if err := os.Link(copy01, linked); err != nil {
		t.Skipf("no hardlinks here: %v", err)
	}
	removeLinkedSeedingCopies(lib, []files.EpisodeStruct{{LibraryPaths: []string{linked}}})
	if _, err := os.Stat(copy01); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the linked seeding copy is still there: %v", err)
	}
	if data, err := os.ReadFile(linked); err != nil || string(data) != "data" {
		t.Errorf("the library file lost its data: %q, %v", data, err)
	}
	if _, err := os.Stat(extra); err != nil {
		t.Errorf("a file the library doesn't hold was removed: %v", err)
	}
}
