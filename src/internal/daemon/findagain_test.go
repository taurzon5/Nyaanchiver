package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

const findOldHash = "abcdefabcdefabcdefabcdefabcdefabcdefabcd"

func withReplacementStore(t *testing.T) *files.ReplacementStore {
	t.Helper()
	s := files.NewReplacementStore(filepath.Join(t.TempDir(), files.ReplacementsFileName))
	SetReplacementStore(s)
	t.Cleanup(func() { SetReplacementStore(nil) })
	return s
}

func findAgainSetup(t *testing.T, saved ...files.EpisodeStruct) (*orchestrationFM, *torrents.FakeBackend, *animeDetails) {
	t.Helper()
	lib := t.TempDir()
	configs := directConfig(lib)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = lib
	backend.AddCompleted(findOldHash, lib)
	fm := &orchestrationFM{saved: saved, configs: configs}
	anime := airingAnime(42, "Show", time.Now().Add(-30*24*time.Hour), time.Now().Add(-23*24*time.Hour))
	return fm, backend, &animeDetails{mediaList: anime, title: "Show"}
}

func newHashOf(t *testing.T, magnet string) string {
	t.Helper()
	h, err := torrents.InfoHash(magnet)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ToLower(h)
}

// Find again takes a better release for a downloaded episode, and the old torrent stays until the
// new one is organized, then goes with its files (decisions/208).
func TestFindAgainKeepsTheOldReleaseUntilTheNewOneIsInTheLibrary(t *testing.T) {
	store := withReplacementStore(t)
	fm, backend, details := findAgainSetup(t, files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 1, EpisodeHash: findOldHash})
	better := nyaa.TorrentResult{Name: "[Judas] Show - 01 [1080p][HEVC]", MagnetLink: fakeMagnet(7)}
	res, err := applyFindAgain(fm, backend, fm.configs, details, []int{1}, []findPick{{tr: better, episodes: []int{1}}}, findHow{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Episodes) != 1 || res.Episodes[0].Outcome != FindAgainReplaced {
		t.Fatalf("want replaced, got %+v", res.Episodes)
	}
	newHash := newHashOf(t, better.MagnetLink)
	if !strings.EqualFold(fm.saved[0].EpisodeHash, newHash) {
		t.Fatalf("the record must point at the new release, got %s", fm.saved[0].EpisodeHash)
	}
	if _, ok := backend.Get(findOldHash); !ok {
		t.Fatal("the old torrent must stay until the new one is in the library")
	}
	if pending, _ := store.All(); len(pending) != 1 || len(pending[0].Old) != 1 {
		t.Fatalf("want one pending replacement, got %+v", pending)
	}

	completeReplacement(fm, backend, files.NewLibrarian(files.NewOSFileSystem()), newHash)
	if _, ok := backend.Get(findOldHash); ok {
		t.Fatal("once the new release is in the library the old torrent must go")
	}
	if keep, removed := backend.RemovedKeepData[findOldHash]; !removed || keep {
		t.Errorf("the old files go with it: removed=%v keepData=%v", removed, keep)
	}
	if pending, _ := store.All(); len(pending) != 0 {
		t.Errorf("the replacement must be done, got %+v", pending)
	}
}

// The downloaded release is still the best one: nothing is added and nothing replaced.
func TestFindAgainLeavesTheBestReleaseAlone(t *testing.T) {
	withReplacementStore(t)
	same := nyaa.TorrentResult{Name: "[Judas] Show - 01", MagnetLink: "magnet:?xt=urn:btih:" + findOldHash}
	fm, backend, details := findAgainSetup(t, files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 1, EpisodeHash: findOldHash})
	before := len(backend.List())
	res, err := applyFindAgain(fm, backend, fm.configs, details, []int{1}, []findPick{{tr: same, episodes: []int{1}}}, findHow{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Episodes[0].Outcome != FindAgainSame || len(backend.List()) != before {
		t.Fatalf("want same and no new torrent, got %+v with %d torrents", res.Episodes, len(backend.List()))
	}
}

// A new release that fails gives the replaced episodes their old records back.
func TestFindAgainNewReleaseFailingRestoresTheOld(t *testing.T) {
	withReplacementStore(t)
	fm, backend, details := findAgainSetup(t, files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 1, EpisodeHash: findOldHash})
	better := nyaa.TorrentResult{Name: "[Judas] Show - 01", MagnetLink: fakeMagnet(8)}
	if _, err := applyFindAgain(fm, backend, fm.configs, details, []int{1}, []findPick{{tr: better, episodes: []int{1}}}, findHow{}); err != nil {
		t.Fatal(err)
	}
	revertReplacement(fm, backend, newHashOf(t, better.MagnetLink))
	if fm.saved[0].EpisodeHash != findOldHash {
		t.Fatalf("the old record must be back, got %s", fm.saved[0].EpisodeHash)
	}
}

// A pack whose other episodes still use it stays when one of its episodes gets a better release;
// an episode nothing covers is reported as found nothing.
func TestFindAgainKeepsAPackOtherEpisodesStillUse(t *testing.T) {
	withReplacementStore(t)
	fm, backend, details := findAgainSetup(t,
		files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 1, EpisodeHash: findOldHash, IsBatch: true},
		files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 2, EpisodeHash: findOldHash, IsBatch: true},
	)
	better := nyaa.TorrentResult{Name: "[Judas] Show - 01", MagnetLink: fakeMagnet(9)}
	res, err := applyFindAgain(fm, backend, fm.configs, details, []int{1, 2}, []findPick{{tr: better, episodes: []int{1}}}, findHow{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Episodes[0].Outcome != FindAgainReplaced || res.Episodes[1].Outcome != FindAgainNone {
		t.Fatalf("want replaced then none, got %+v", res.Episodes)
	}
	completeReplacement(fm, backend, files.NewLibrarian(files.NewOSFileSystem()), newHashOf(t, better.MagnetLink))
	if _, ok := backend.Get(findOldHash); !ok {
		t.Fatal("the pack still holds episode 2: it must stay")
	}
}

// A released release that find again replaced has no record and no torrent while the new one
// downloads: the orphan sweep must not take its files (decisions/208), and once the new one is in
// the library its files go, handed to Shoko or not.
func TestFindAgainReleasedOldReleaseWaitsAndThenGoes(t *testing.T) {
	store := withReplacementStore(t)
	lib := t.TempDir()
	configs := directConfig(lib)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = lib
	const released = "5000000000000000000000000000000000000005"
	const shokoOwned = "6000000000000000000000000000000000000006"
	releasedFile := placedOnDisk(t, backend, configs, released, 1)
	shokoFile := placedOnDisk(t, backend, configs, shokoOwned, 2)
	backend.AgePlacement(released, 2*orphanPlacementGrace)
	backend.AgePlacement(shokoOwned, 2*orphanPlacementGrace)
	const newHash = "7000000000000000000000000000000000000007"
	if err := store.Add(files.PendingReplacement{NewHash: newHash, AnimeID: 3, Old: []files.EpisodeStruct{
		{AnimeID: 3, EpisodeNumber: 1, EpisodeHash: released, TorrentReleased: true},
		{AnimeID: 3, EpisodeNumber: 2, EpisodeHash: shokoOwned, TorrentReleased: true, HandedToShoko: true},
	}}); err != nil {
		t.Fatal(err)
	}

	pruneOrphanPlacements(backend, nil, time.Now())
	if _, err := os.Stat(releasedFile); err != nil {
		t.Fatalf("the sweep took a replaced release's files while the new one downloads: %v", err)
	}

	fm := &orchestrationFM{configs: configs}
	completeReplacement(fm, backend, files.NewLibrarian(files.NewOSFileSystem()), newHash)
	if _, err := os.Stat(releasedFile); !os.IsNotExist(err) {
		t.Errorf("once the new one is in the library the old files go: %v", err)
	}
	if _, err := os.Stat(shokoFile); !os.IsNotExist(err) {
		t.Errorf("files handed to Shoko go too: %v", err)
	}
	if _, ok := backend.Placement(shokoOwned); ok {
		t.Error("the Shoko release's placement is forgotten, not kept")
	}
}

// A Kept placement's files are the user's (decisions/137): a replaced release out of the client
// with a Kept placement keeps its files and its placement.
func TestFindAgainNeverTouchesAKeptPlacement(t *testing.T) {
	store := withReplacementStore(t)
	lib := t.TempDir()
	configs := directConfig(lib)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = lib
	const kept = "8000000000000000000000000000000000000008"
	keptFile := placedOnDisk(t, backend, configs, kept, 1)
	if err := backend.SetPlacementKept(kept, true); err != nil {
		t.Fatal(err)
	}
	const newHash = "9000000000000000000000000000000000000009"
	if err := store.Add(files.PendingReplacement{NewHash: newHash, AnimeID: 3, Old: []files.EpisodeStruct{{AnimeID: 3, EpisodeNumber: 1, EpisodeHash: kept, TorrentReleased: true}}}); err != nil {
		t.Fatal(err)
	}
	completeReplacement(&orchestrationFM{configs: configs}, backend, files.NewLibrarian(files.NewOSFileSystem()), newHash)
	if _, err := os.Stat(keptFile); err != nil {
		t.Errorf("a Kept placement's file must stay: %v", err)
	}
	if _, ok := backend.Placement(kept); !ok {
		t.Error("a Kept placement must not be forgotten")
	}
}

// Find again twice before the first new release finished: the episode's original release waits on
// the newest one, goes with it, and is the one a failure brings back (207329, 2026-12-01).
func TestFindAgainTwiceCarriesTheOriginalReleaseForward(t *testing.T) {
	store := withReplacementStore(t)
	fm, backend, details := findAgainSetup(t, files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 1, EpisodeHash: findOldHash})
	first := nyaa.TorrentResult{Name: "[Judas] Show - 01", MagnetLink: fakeMagnet(10)}
	second := nyaa.TorrentResult{Name: "[Trix] Show - 01 [AV1]", MagnetLink: fakeMagnet(11)}
	for _, tr := range []nyaa.TorrentResult{first, second} {
		if _, err := applyFindAgain(fm, backend, fm.configs, details, []int{1}, []findPick{{tr: tr, episodes: []int{1}}}, findHow{}); err != nil {
			t.Fatal(err)
		}
	}
	pending, _ := store.All()
	if len(pending) != 1 || pending[0].NewHash != newHashOf(t, second.MagnetLink) || len(pending[0].Old) != 2 || pending[0].Old[0].EpisodeHash != findOldHash {
		t.Fatalf("want one replacement by the newest release holding the original first, got %+v", pending)
	}

	revertReplacement(fm, backend, newHashOf(t, second.MagnetLink))
	if fm.saved[0].EpisodeHash != findOldHash {
		t.Fatalf("a failure brings back the original release, got %s", fm.saved[0].EpisodeHash)
	}
	// The dropped middle release is no record's and no replacement's: it leaves the client.
	if _, ok := backend.Get(newHashOf(t, first.MagnetLink)); ok {
		t.Error("the middle release must leave the client when the newest one fails")
	}
	if _, ok := backend.Get(findOldHash); !ok {
		t.Error("the original release stays: it is the episode again")
	}
}

// Get now takes a waiting episode's best release as the check's own download: not a manual one,
// so the check's deletes still apply to it (decisions/209).
func TestGetNowRecordsTheEpisodeAsTheChecksOwn(t *testing.T) {
	withReplacementStore(t)
	fm, backend, details := findAgainSetup(t)
	best := nyaa.TorrentResult{Name: "[Trix] Show - 01 [1080p AV1]", MagnetLink: fakeMagnet(11)}
	res, err := applyFindAgain(fm, backend, fm.configs, details, []int{1}, []findPick{{tr: best, episodes: []int{1}}}, findHow{automatic: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Episodes) != 1 || res.Episodes[0].Outcome != FindAgainAdded {
		t.Fatalf("want added, got %+v", res.Episodes)
	}
	if len(fm.upserted) != 1 || len(fm.upserted[0]) != 1 {
		t.Fatalf("want one record saved, got %+v", fm.upserted)
	}
	if rec := fm.upserted[0][0]; rec.ManuallyManaged || !strings.EqualFold(rec.EpisodeHash, newHashOf(t, best.MagnetLink)) {
		t.Errorf("want the check's own record on the new torrent, got %+v", rec)
	}
}

// Get now never replaces: an episode a check took between the click and the search is left alone.
func TestGetNowLeavesAnEpisodeWithARecordAlone(t *testing.T) {
	store := withReplacementStore(t)
	fm, backend, details := findAgainSetup(t, files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 1, EpisodeHash: findOldHash})
	before := len(backend.List())
	other := nyaa.TorrentResult{Name: "[Judas] Show - 01", MagnetLink: fakeMagnet(12)}
	res, err := applyFindAgain(fm, backend, fm.configs, details, []int{1}, []findPick{{tr: other, episodes: []int{1}}}, findHow{automatic: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Episodes[0].Outcome != FindAgainSame || len(backend.List()) != before || fm.saved[0].EpisodeHash != findOldHash {
		t.Fatalf("want the episode left alone, got %+v, %d torrents, hash %s", res.Episodes, len(backend.List()), fm.saved[0].EpisodeHash)
	}
	if pending, _ := store.All(); len(pending) != 0 {
		t.Errorf("no replacement may be pending, got %+v", pending)
	}
}

// Get now is refused for an episode the app isn't waiting for: downloaded or blocked.
func TestGetEpisodeNowRefusesAnEpisodeNotWaiting(t *testing.T) {
	fm, backend, _ := findAgainSetup(t, files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 1, EpisodeHash: findOldHash})
	if _, err := GetEpisodeNow(context.Background(), fm, backend, fm.configs, 42, 1); !errors.Is(err, ErrEpisodeNotWaiting) {
		t.Errorf("a downloaded episode: want ErrEpisodeNotWaiting, got %v", err)
	}
	fm.blocked = []files.EpisodeKey{{AnimeID: 42, Episode: 2}}
	if _, err := GetEpisodeNow(context.Background(), fm, backend, fm.configs, 42, 2); !errors.Is(err, ErrEpisodeNotWaiting) {
		t.Errorf("a blocked episode: want ErrEpisodeNotWaiting, got %v", err)
	}
	// An anime the last check didn't follow: its record would be the check's to delete.
	RememberCheckedAnimes(nil)
	if _, err := GetEpisodeNow(context.Background(), fm, backend, fm.configs, 42, 3); !errors.Is(err, ErrEpisodeNotWaiting) {
		t.Errorf("an anime the check doesn't follow: want ErrEpisodeNotWaiting, got %v", err)
	}
	// A watched episode: the check starts after it.
	followed := airingAnime(42, "Show", time.Now().Add(-30*24*time.Hour), time.Now().Add(-23*24*time.Hour))
	followed.Progress = 3
	RememberCheckedAnimes([]anilist.MediaList{followed})
	t.Cleanup(func() { RememberCheckedAnimes(nil) })
	if _, err := GetEpisodeNow(context.Background(), fm, backend, fm.configs, 42, 3); !errors.Is(err, ErrEpisodeNotWaiting) {
		t.Errorf("a watched episode: want ErrEpisodeNotWaiting, got %v", err)
	}
}

// A Download clicked while Get now was adding its torrent keeps its manual record: Get now's
// upsert leaves an episode that gained a record alone (decisions/027).
func TestGetNowDoesNotOverwriteARecordSavedMeanwhile(t *testing.T) {
	withReplacementStore(t)
	inner, backend, details := findAgainSetup(t, files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 1, EpisodeHash: findOldHash, ManuallyManaged: true})
	// The first read (before the torrent is added) doesn't see the record yet; later ones do.
	fm := &laterRecordFM{orchestrationFM: inner}
	best := nyaa.TorrentResult{Name: "[Trix] Show - 01", MagnetLink: fakeMagnet(13)}
	if _, err := applyFindAgain(fm, backend, inner.configs, details, []int{1}, []findPick{{tr: best, episodes: []int{1}}}, findHow{automatic: true}); err != nil {
		t.Fatal(err)
	}
	if !inner.saved[0].ManuallyManaged || inner.saved[0].EpisodeHash != findOldHash {
		t.Errorf("the manual record must survive, got %+v", inner.saved[0])
	}
}

// laterRecordFM hides the saved records from the first read only.
type laterRecordFM struct {
	*orchestrationFM
	reads int
}

func (m *laterRecordFM) LoadSavedEpisodes() ([]files.EpisodeStruct, error) {
	m.reads++
	if m.reads == 1 {
		return nil, nil
	}
	return m.orchestrationFM.LoadSavedEpisodes()
}

// A replaced release handed to Shoko: the app deletes its files, also where Shoko moved them (a
// Shoko file of the same name and size with no location at the placed path), and drops only those
// locations from Shoko's records. Another location of the file the app deleted is a copy and stays;
// so do a file of another size and one a torrent still places (the new release), and Shoko is told
// off the job queue (decisions/208, decisions/152).
func TestFindAgainDeletesAReleaseHandedToShokoAndDropsItsShokoRecords(t *testing.T) {
	store := withReplacementStore(t)
	inLine := runOffQueue
	runOffQueue = func(f func()) { f() }
	t.Cleanup(func() { runOffQueue = inLine })
	lib := t.TempDir()
	configs := directConfig(lib)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = lib
	const inPlace = "8000000000000000000000000000000000000008"
	const movedOld = "a00000000000000000000000000000000000000a"
	const newHash = "9000000000000000000000000000000000000009"
	inPlaceFile := placedOnDisk(t, backend, configs, inPlace, 2)
	movedFrom := placedOnDisk(t, backend, configs, movedOld, 3)
	newFile := placedOnDisk(t, backend, configs, newHash, 2)
	dir := t.TempDir()
	copyOf := filepath.Join(dir, "Copy", "ep02.mkv")
	movedTo := filepath.Join(dir, "Shoko", "ep03.mkv")
	otherSize := filepath.Join(dir, "Other", "ep03.mkv")
	for path, body := range map[string]string{copyOf: "video", movedTo: "video", otherSize: "longer video"} {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}

	old := []files.EpisodeStruct{
		{AnimeID: 3, EpisodeNumber: 2, EpisodeHash: inPlace, TorrentReleased: true, HandedToShoko: true},
		{AnimeID: 3, EpisodeNumber: 3, EpisodeHash: movedOld, TorrentReleased: true, HandedToShoko: true},
	}
	recorded := replacedFiles(backend, old)
	// Shoko moved episode 3 after the replacement began: the placed file is gone from its path.
	if err := os.Remove(movedFrom); err != nil {
		t.Fatal(err)
	}

	type loc struct {
		ID           int    `json:"ID"`
		AbsolutePath string `json:"AbsolutePath"`
	}
	type file struct {
		ID        int   `json:"ID"`
		Size      int64 `json:"Size"`
		Locations []loc `json:"Locations"`
	}
	answers := map[string][]file{
		"ep02.mkv": {
			{ID: 1, Size: 5, Locations: []loc{{ID: 11, AbsolutePath: inPlaceFile}, {ID: 12, AbsolutePath: copyOf}}},
			{ID: 3, Size: 5, Locations: []loc{{ID: 31, AbsolutePath: newFile}}},
		},
		"ep03.mkv": {
			{ID: 5, Size: 5, Locations: []loc{{ID: 51, AbsolutePath: movedTo}}},
			{ID: 2, Size: 12, Locations: []loc{{ID: 21, AbsolutePath: otherSize}}},
		},
	}
	var forgotten []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/File/PathEndsWith":
			_ = json.NewEncoder(w).Encode(answers[r.URL.Query().Get("path")])
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v3/File/Location/"):
			if r.URL.Query().Get("deleteFile") != "false" {
				t.Errorf("Shoko must not delete files itself: %s", r.URL)
			}
			forgotten = append(forgotten, strings.TrimPrefix(r.URL.Path, "/api/v3/File/Location/"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	configs.ShokoURL, configs.ShokoAPIKey = srv.URL, "key"

	if err := store.Add(files.PendingReplacement{NewHash: newHash, AnimeID: 3, Old: old, OldFiles: recorded}); err != nil {
		t.Fatal(err)
	}
	fm := &orchestrationFM{configs: configs, saved: []files.EpisodeStruct{
		{AnimeID: 3, EpisodeNumber: 2, EpisodeHash: newHash}, {AnimeID: 3, EpisodeNumber: 3, EpisodeHash: newHash},
	}}
	completeReplacement(fm, backend, files.NewLibrarian(files.NewOSFileSystem()), newHash)

	for path, want := range map[string]bool{inPlaceFile: false, movedTo: false, copyOf: true, otherSize: true, newFile: true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s: want present=%v, got err %v", path, want, err)
		}
	}
	slices.Sort(forgotten)
	if strings.Join(forgotten, ",") != "11,51" {
		t.Errorf("want only locations 11 and 51 dropped from Shoko, got %v", forgotten)
	}
}

// A chosen pack keeps every episode it covers: a higher-tier single that took one of them first
// gives it back and goes when it has none left, so the episode isn't downloaded twice. An episode
// two chosen packs cover goes to the first; one no pack covers keeps its single (decisions/200).
func TestPacksKeepTheirEpisodes(t *testing.T) {
	packA := findPick{tr: nyaa.TorrentResult{Name: "A 01-06"}, batch: true, info: nyaa.BatchInfo{StartEpisode: 1, EndEpisode: 6}, episodes: []int{1, 2}}
	packB := findPick{tr: nyaa.TorrentResult{Name: "B 05-12"}, batch: true, info: nyaa.BatchInfo{StartEpisode: 5, EndEpisode: 12}, episodes: []int{7}}
	single3 := findPick{tr: nyaa.TorrentResult{Name: "S 03"}, episodes: []int{3}}
	single5 := findPick{tr: nyaa.TorrentResult{Name: "S 05"}, episodes: []int{5}}
	single13 := findPick{tr: nyaa.TorrentResult{Name: "S 13"}, episodes: []int{13}}
	covers := func(p findPick, ep int) bool { return ep >= p.info.StartEpisode && ep <= p.info.EndEpisode }

	got := packsKeepTheirEpisodes([]findPick{single3, packA, single5, packB, single13}, covers)

	var names []string
	for _, p := range got {
		names = append(names, p.tr.Name)
	}
	if !slices.Equal(names, []string{"A 01-06", "B 05-12", "S 13"}) {
		t.Fatalf("picks = %v, want both packs and the single no pack covers", names)
	}
	if !slices.Equal(got[0].episodes, []int{1, 2, 3, 5}) || !slices.Equal(got[1].episodes, []int{7}) || !slices.Equal(got[2].episodes, []int{13}) {
		t.Errorf("episodes = %v / %v / %v", got[0].episodes, got[1].episodes, got[2].episodes)
	}
}

// Over ask_first_above_gb Find again and Get now don't download: the episode's outcome is ask,
// nothing is added or replaced, and a missing episode's release is held in To review at once (the
// stored sweep may not have it yet), once. The release already downloaded stays "same" whatever its
// size (decisions/196).
func TestFindAgainWaitsForTheOKOverTheAskFirstSize(t *testing.T) {
	withReplacementStore(t)
	reviews := withReviewStore(t)
	fm, backend, details := findAgainSetup(t, files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 1, EpisodeHash: findOldHash})
	fm.configs.AskFirst, fm.configs.AskFirstAboveGB = true, 50
	before := len(backend.List())
	big := nyaa.TorrentResult{Name: "[Big] Show - 01-02 [BD remux]", MagnetLink: fakeMagnet(21), Size: 80 << 30}
	for _, how := range []findHow{{}, {automatic: true}} {
		res, err := applyFindAgain(fm, backend, fm.configs, details, []int{2}, []findPick{{tr: big, episodes: []int{2}}}, how)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Episodes) != 1 || res.Episodes[0].Outcome != FindAgainAsk || res.Episodes[0].Name != big.Name {
			t.Fatalf("automatic=%v: want ask, got %+v", how.automatic, res.Episodes)
		}
	}
	if len(backend.List()) != before || len(fm.upserted) != 0 {
		t.Fatalf("nothing may be added: %d torrents, upserts %+v", len(backend.List()), fm.upserted)
	}
	held, err := reviews.List(42)
	if err != nil {
		t.Fatal(err)
	}
	if len(held) != 1 || held[0].Kind != files.HeldKindLarge || held[0].Name != big.Name || !slices.Equal(held[0].Episodes, []int{2}) {
		t.Fatalf("want the big release held once for episode 2, got %+v", held)
	}
	old := nyaa.TorrentResult{Name: "[Old] Show - 01", MagnetLink: "magnet:?xt=urn:btih:" + findOldHash, Size: 80 << 30}
	res, err := applyFindAgain(fm, backend, fm.configs, details, []int{1}, []findPick{{tr: old, episodes: []int{1}}}, findHow{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Episodes[0].Outcome != FindAgainSame {
		t.Errorf("the downloaded release stays same, got %+v", res.Episodes)
	}
	// A replacement over the size waits too, but isn't held: the check would drop the row.
	res, err = applyFindAgain(fm, backend, fm.configs, details, []int{1}, []findPick{{tr: big, episodes: []int{1}}}, findHow{})
	if err != nil {
		t.Fatal(err)
	}
	if held, _ := reviews.List(42); res.Episodes[0].Outcome != FindAgainAsk || len(held) != 1 || !slices.Equal(held[0].Episodes, []int{2}) {
		t.Errorf("a replacement asks without a held row: %+v, held %+v", res.Episodes, held)
	}
}
