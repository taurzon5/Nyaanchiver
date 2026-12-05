package daemon

import (
	"slices"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// Handed to Shoko, the files are Shoko's: the torrent leaves Kept, with its files (decisions/152).
func TestPruneOPED_KeepsTheFilesHandedToShoko(t *testing.T) {
	store, _ := withOPEDStores(t)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = t.TempDir()
	backend.AddCompleted("op1", "/d")
	if err := backend.SetPlacement(torrents.PlacementRequest{Hash: "op1", SeriesDir: "S", Kind: torrents.PlacementExtras}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = []files.OPEDRecord{{MediaID: 1, Hash: "op1", FollowsEpisodes: true, HandedToShoko: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pruneOPED(backend, nil)
	if keep, asked := backend.RemovedKeepData["op1"]; !asked || !keep {
		t.Fatal("a torrent handed to Shoko must leave with its files")
	}
	if p, ok := backend.Placement("op1"); !ok || !p.Kept {
		t.Fatal("its placement must be Kept")
	}
}

// Organize in one of Shoko's folders records the hand-off.
func TestOrganizeOPED_RecordsTheHandOffToShoko(t *testing.T) {
	store, _ := withOPEDStores(t)
	backend := torrents.NewFakeBackend()
	backend.AddCompleted("op1", "/d")
	rec := files.OPEDRecord{MediaID: 1, Hash: "op1"}
	if _, err := store.Update(func(st *files.OPEDState) error { st.Records = []files.OPEDRecord{rec}; return nil }); err != nil {
		t.Fatal(err)
	}
	if !organizeOPED("op1", backend, &files.Config{}, rec, true) {
		t.Fatal("organize must be done")
	}
	if st, _ := store.Load(); !st.Records[0].HandedToShoko || st.Records[0].Released {
		t.Fatalf("record %+v", st.Records[0])
	}
}

// The button's add is a hand download: it doesn't follow the anime's episodes (decisions/121).
func TestSearchOPED_TheButtonsAddIsTheUsers(t *testing.T) {
	store, _ := withOPEDStores(t)
	opedNyaa(t, []nyaa.TorrentResult{opedRelease(1, "[Grp] Show NCOP", "10")}, map[int][]nyaa.TorrentFile{1: {{Name: "Show/NCOP.mkv"}}})
	backend := torrents.NewFakeBackend()
	fm := &mockFileManagerForEpisodes{savedEpisodes: []files.EpisodeStruct{{AnimeID: 7, EpisodeNumber: 1, EpisodeHash: "aa"}}}
	result, err := searchOPED(fm, backend, opedConfig(t), opedAnime(7, "Show"), true)
	if err != nil || !result.Found {
		t.Fatalf("result %+v err %v", result, err)
	}
	if st, _ := store.Load(); st.Records[0].FollowsEpisodes {
		t.Fatal("a hand add must not follow the episodes")
	}
	if len(backend.PrioritizeCalls()) != 1 {
		t.Fatal("the button's torrent starts now")
	}
}

// A root swap took the released OP/ED files in the library with it: the anime is due again, and the
// placement is forgotten, never swept. One on another download root, or Kept, stays.
func TestForgetReleasedOPED(t *testing.T) {
	store, _ := withOPEDStores(t)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = t.TempDir()
	for _, req := range []torrents.PlacementRequest{
		{Hash: "a", SeriesDir: "A", Kind: torrents.PlacementExtras},
		{Hash: "c", SeriesDir: "C", Kind: torrents.PlacementExtras, RootPath: t.TempDir(), RootName: "hdd"},
		{Hash: "d", SeriesDir: "D", Kind: torrents.PlacementExtras},
	} {
		if err := backend.SetPlacement(req); err != nil {
			t.Fatal(err)
		}
	}
	if err := backend.SetPlacementKept("d", true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = []files.OPEDRecord{
			{MediaID: 1, Hash: "a", Released: true}, {MediaID: 2, Hash: "b"},
			{MediaID: 3, Hash: "c", Released: true}, {MediaID: 4, Hash: "d", Released: true},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	forgetReleasedOPED(backend)
	st, _ := store.Load()
	var left []int
	for _, r := range st.Records {
		left = append(left, r.MediaID)
	}
	if !slices.Equal(left, []int{2, 3, 4}) {
		t.Fatalf("records left %v, want 2 3 4", left)
	}
	if _, ok := backend.Placement("a"); ok {
		t.Fatal("the library placement must be forgotten")
	}
}

// A handed-off OP/ED the user removed with keep_data keeps its Kept placement (decisions/137).
func TestRemoveOPEDTorrent_NeverForgetsAKeptPlacement(t *testing.T) {
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = t.TempDir()
	if err := backend.SetPlacement(torrents.PlacementRequest{Hash: "k", SeriesDir: "K", Kind: torrents.PlacementExtras}); err != nil {
		t.Fatal(err)
	}
	if err := backend.SetPlacementKept("k", true); err != nil {
		t.Fatal(err)
	}
	if err := removeOPEDTorrent(backend, files.OPEDRecord{Hash: "k", HandedToShoko: true, Released: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.Placement("k"); !ok {
		t.Fatal("a Kept placement must never be forgotten")
	}
}
