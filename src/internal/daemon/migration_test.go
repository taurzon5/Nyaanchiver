package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// animeIDMigrationFM holds episodes and settings in memory so the test can see what the
// migration rewrote.
type animeIDMigrationFM struct {
	mockFileManagerForEpisodes
	configs  *files.Config
	episodes []files.EpisodeStruct
	settings map[int]files.AnimeSettings
	// saveConfigErr fails every SaveConfigs, as a full disk or a read-only config.json would.
	saveConfigErr error
}

func (m *animeIDMigrationFM) LoadConfigs() (*files.Config, error) {
	loaded := *m.configs
	return &loaded, nil
}
func (m *animeIDMigrationFM) SaveConfigs(c *files.Config) error {
	if m.saveConfigErr != nil {
		return m.saveConfigErr
	}
	m.configs = c
	return nil
}
func (m *animeIDMigrationFM) LoadSavedEpisodes() ([]files.EpisodeStruct, error) {
	return m.episodes, nil
}
func (m *animeIDMigrationFM) RekeyAnimeIDs(mediaByEntry map[int]int) (int, error) {
	moved := 0
	for i, ep := range m.episodes {
		if id, ok := mediaByEntry[ep.AnimeID]; ok && id != ep.AnimeID {
			m.episodes[i].AnimeID = id
			moved++
		}
	}
	for entryID, s := range m.settings {
		if mediaID, ok := mediaByEntry[entryID]; ok && mediaID != entryID {
			m.settings[mediaID] = s
		}
	}
	m.mediaIDsMarked = true
	return moved, nil
}
func (m *animeIDMigrationFM) DropMigrationCopies(mediaByEntry map[int]int) (int, error) {
	var dropped int
	m.episodes, dropped = dropCopies(m.episodes, mediaByEntry)
	m.mediaIDsMarked = true
	return dropped, nil
}
func (m *animeIDMigrationFM) LoadAllAnimeSettings() (map[int]files.AnimeSettings, error) {
	return m.settings, nil
}
func (m *animeIDMigrationFM) SaveAnimeSettings(id int, s files.AnimeSettings) error {
	if m.settings == nil {
		m.settings = map[int]files.AnimeSettings{}
	}
	m.settings[id] = s
	return nil
}

// mockEntryToMedia answers the entry->media query with the given map. A missing entry
// becomes 404, which is what AniList returns for an entry the user deleted.
func mockEntryToMedia(t *testing.T, byEntry map[int]int) func() {
	t.Helper()
	return anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		var payload struct {
			Variables struct {
				MediaListId int `json:"mediaListId"`
			} `json:"variables"`
		}
		body, _ := io.ReadAll(req.Body)
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("unexpected body: %s", body)
		}
		mediaID, ok := byEntry[payload.Variables.MediaListId]
		if !ok {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("Not Found"))}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(fmt.Sprintf(`{"data":{"MediaList":{"media":{"id":%d}}}}`, mediaID))),
		}, nil
	})
}

func TestMigrateAnimeIDsToMedia_RewritesEpisodesAndSettings(t *testing.T) {
	migrateAnimeIDsThrottle = 0
	defer mockEntryToMedia(t, map[int]int{488911345: 194829, 583631757: 194829})()

	fm := &animeIDMigrationFM{
		configs: &files.Config{},
		episodes: []files.EpisodeStruct{
			{EpisodeNumber: 1, AnimeID: 583631757},
			{EpisodeNumber: 2, AnimeID: 488911345},
		},
		settings: map[int]files.AnimeSettings{583631757: {Progress: 42}},
	}

	if err := MigrateAnimeIDsToMedia(fm); err != nil {
		t.Fatalf("migration failed: %v", err)
	}

	// Both entries point to the SAME media: that is exactly the case that used to duplicate the anime.
	for _, ep := range fm.episodes {
		if ep.AnimeID != 194829 {
			t.Errorf("episode %d should have the media id, got %d", ep.EpisodeNumber, ep.AnimeID)
		}
	}
	if fm.settings[194829].Progress != 42 {
		t.Errorf("settings should have been copied to the media id, got %+v", fm.settings)
	}
	if !fm.configs.AnimeIDsAreMediaIDs {
		t.Error("the migration should mark completion in the config")
	}
}

// Idempotency: with the flag set there must be neither query nor rewrite — running again
// would treat MEDIA ids as entry ids and scramble everything.
func TestMigrateAnimeIDsToMedia_SkipsWhenAlreadyMigrated(t *testing.T) {
	called := false
	defer anilist.MockAniListDo(func(_ *http.Request) (*http.Response, error) {
		called = true
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})()

	fm := &animeIDMigrationFM{
		configs:  &files.Config{AnimeIDsAreMediaIDs: true},
		episodes: []files.EpisodeStruct{{EpisodeNumber: 1, AnimeID: 194829}},
	}

	if err := MigrateAnimeIDsToMedia(fm); err != nil {
		t.Fatalf("migration failed: %v", err)
	}
	if called {
		t.Error("must not query AniList when the migration is already done")
	}
}

// A mid-run network failure must not leave half converted: nothing is written and the flag
// stays off, so the next pass restarts from scratch.
func TestMigrateAnimeIDsToMedia_FailureWritesNothing(t *testing.T) {
	migrateAnimeIDsThrottle = 0
	defer anilist.MockAniListDo(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusTooManyRequests, Body: io.NopCloser(strings.NewReader("rate limited"))}, nil
	})()

	fm := &animeIDMigrationFM{
		configs:  &files.Config{},
		episodes: []files.EpisodeStruct{{EpisodeNumber: 1, AnimeID: 583631757}},
	}

	if err := MigrateAnimeIDsToMedia(fm); err == nil {
		t.Fatal("want an error when AniList fails")
	}
	if fm.episodes[0].AnimeID != 583631757 {
		t.Errorf("nothing should have been rewritten, got %d", fm.episodes[0].AnimeID)
	}
	if fm.configs.AnimeIDsAreMediaIDs || fm.mediaIDsMarked {
		t.Error("the completion flag must not be set after a failure")
	}
}

// An entry deleted from AniList (404) does not stall the migration: the record keeps the old
// id and the rest converts normally.
func TestMigrateAnimeIDsToMedia_UnresolvedEntryDoesNotBlock(t *testing.T) {
	migrateAnimeIDsThrottle = 0
	defer mockEntryToMedia(t, map[int]int{111: 500})()

	fm := &animeIDMigrationFM{
		configs: &files.Config{},
		episodes: []files.EpisodeStruct{
			{EpisodeNumber: 1, AnimeID: 111},
			{EpisodeNumber: 2, AnimeID: 222}, // no longer exists
		},
	}

	if err := MigrateAnimeIDsToMedia(fm); err != nil {
		t.Fatalf("migration failed: %v", err)
	}
	if fm.episodes[0].AnimeID != 500 {
		t.Errorf("a resolvable entry should become 500, got %d", fm.episodes[0].AnimeID)
	}
	if fm.episodes[1].AnimeID != 222 {
		t.Errorf("an unmatched entry must stay as it was, got %d", fm.episodes[1].AnimeID)
	}
	if !fm.configs.AnimeIDsAreMediaIDs {
		t.Error("the migration should complete even with unresolved entries")
	}
}

// The real episode store keys a record by (anime, episode), so the new id is a new key: the
// migration moves each record to it and leaves no copy under the entry id. Leaving one meant two
// records per episode, and the first pass deleted the old one with its library file while the new
// one still said the episode was in the library (decisions/043).
func TestMigrateAnimeIDsToMedia_MovesRecordsWithoutLeavingTheOldOnes(t *testing.T) {
	migrateAnimeIDsThrottle = 0
	defer mockEntryToMedia(t, map[int]int{488911345: 194829, 583631757: 194829})()

	fm := tempFileManager(t)
	old := []files.EpisodeStruct{
		{AnimeID: 583631757, EpisodeNumber: 1, EpisodeHash: oldHash, LibraryPaths: []string{"/lib/Show/Show - 01.mkv"}},
		{AnimeID: 488911345, EpisodeNumber: 2, EpisodeHash: newHash, LibraryPaths: []string{"/lib/Show/Show - 02.mkv"}},
		{AnimeID: 777, EpisodeNumber: 1, EpisodeHash: oldHash}, // gone from AniList: keeps its id
	}
	if err := fm.SaveEpisodesToFile(old); err != nil {
		t.Fatal(err)
	}

	if err := MigrateAnimeIDsToMedia(fm); err != nil {
		t.Fatalf("migration failed: %v", err)
	}

	saved, err := fm.LoadSavedEpisodes()
	if err != nil {
		t.Fatal(err)
	}
	got := map[files.EpisodeKey]files.EpisodeStruct{}
	for _, ep := range saved {
		got[ep.Key()] = ep
	}
	if len(saved) != 3 || len(got) != 3 {
		t.Fatalf("records after the migration = %+v; want 3, one per episode", saved)
	}
	for _, k := range []files.EpisodeKey{{AnimeID: 194829, Episode: 1}, {AnimeID: 194829, Episode: 2}, {AnimeID: 777, Episode: 1}} {
		if _, ok := got[k]; !ok {
			t.Errorf("no record for %+v in %+v", k, saved)
		}
	}
	if ep := got[files.EpisodeKey{AnimeID: 194829, Episode: 1}]; ep.EpisodeHash != oldHash || len(ep.LibraryPaths) != 1 {
		t.Errorf("the moved record lost its fields: %+v", ep)
	}
	if cfg, _ := fm.LoadConfigs(); !cfg.AnimeIDsAreMediaIDs {
		t.Error("the migration should mark completion in the config")
	}
}

// countAniListCalls is mockEntryToMedia that also counts the queries.
func countAniListCalls(t *testing.T, byEntry map[int]int) (*int, func()) {
	t.Helper()
	calls := 0
	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		calls++
		var payload struct {
			Variables struct {
				MediaListId int `json:"mediaListId"`
			} `json:"variables"`
		}
		body, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(body, &payload)
		mediaID, ok := byEntry[payload.Variables.MediaListId]
		if !ok {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("Not Found"))}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(fmt.Sprintf(`{"data":{"MediaList":{"media":{"id":%d}}}}`, mediaID))),
		}, nil
	})
	return &calls, restore
}

// AniList answers an entry query for ANY entry id, a stranger's included: media id 194829 asked as
// an entry is some other user's list entry, of another anime. A migration run twice over moved
// records sends them there.
var strangersEntries = map[int]int{488911345: 194829, 194829: 5}

// The records move with the mark that they moved, in one save; config.json is a separate file. A
// save of config.json that fails after the move no longer leaves the next run reading the media ids
// as entry ids (decisions/263).
func TestMigrateAnimeIDsToMedia_ConfigSaveFailureLeavesTheMoveMarked(t *testing.T) {
	migrateAnimeIDsThrottle = 0
	calls, restore := countAniListCalls(t, strangersEntries)
	defer restore()

	fm := &animeIDMigrationFM{
		configs:       &files.Config{},
		episodes:      []files.EpisodeStruct{{EpisodeNumber: 1, AnimeID: 488911345}},
		saveConfigErr: errors.New("disk full"),
	}
	if err := MigrateAnimeIDsToMedia(fm); err != nil {
		t.Fatalf("the records moved; a config.json that can't be saved must not fail the migration: %v", err)
	}
	first := *calls
	if err := MigrateAnimeIDsToMedia(fm); err != nil {
		t.Fatal(err)
	}
	if fm.episodes[0].AnimeID != 194829 {
		t.Errorf("the second run moved the record to %d; want it left at media 194829", fm.episodes[0].AnimeID)
	}
	if *calls != first {
		t.Errorf("the second run asked AniList %d more times; the mark says the migration is done", *calls-first)
	}
}

// A config.json started fresh (the recovery page, decisions/261) or edited by hand loses
// anime_ids_are_media_ids; the mark in state.db still says the records are media ids. Nothing is
// asked or moved, and the config field is set again for a version that reads only it.
func TestMigrateAnimeIDsToMedia_FreshConfigDoesNotMigrateAgain(t *testing.T) {
	migrateAnimeIDsThrottle = 0
	calls, restore := countAniListCalls(t, strangersEntries)
	defer restore()

	fm := &animeIDMigrationFM{
		configs:  &files.Config{},
		episodes: []files.EpisodeStruct{{EpisodeNumber: 1, AnimeID: 194829}},
	}
	fm.mediaIDsMarked = true
	if err := MigrateAnimeIDsToMedia(fm); err != nil {
		t.Fatal(err)
	}
	if fm.episodes[0].AnimeID != 194829 || *calls != 0 {
		t.Errorf("record at %d after %d AniList calls; want it left alone with no call", fm.episodes[0].AnimeID, *calls)
	}
	if !fm.configs.AnimeIDsAreMediaIDs {
		t.Error("config.json's anime_ids_are_media_ids should be set again")
	}
}

// The migration of the versions before 2026-12-07 copied each record to the media id and left the
// entry-id one beside it, which a pass deletes as off the lists with its library file, the copy's
// file too. The repair drops only a provable copy: alike in every field but the id, and AniList
// says the id is a list entry of the other. No file is touched, and it runs once (decisions/264).
func TestRepairMigrationCopies_DropsOnlyTheProvenEntryCopy(t *testing.T) {
	migrateAnimeIDsThrottle = 0
	const entry, media = 583631757, 194829
	calls, restore := countAniListCalls(t, map[int]int{entry: media, 300: 9})
	defer restore()

	library := t.TempDir()
	file := filepath.Join(library, "Show - 01.mkv")
	if err := os.WriteFile(file, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	// One date for all: the load stamps a record saved without one with its own time.Now().
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	copied := files.EpisodeStruct{AnimeID: entry, EpisodeNumber: 1, EpisodeHash: oldHash, AnimeName: "Show", LibraryPaths: []string{file}, DownloadDate: at}
	moved := copied
	moved.AnimeID = media
	differs := files.EpisodeStruct{AnimeID: entry, EpisodeNumber: 2, EpisodeHash: newHash, AnimeName: "Show", LibraryPaths: []string{"/lib/Show - 02.mkv"}, DownloadDate: at}
	differsCopy := differs
	differsCopy.AnimeID = media
	differsCopy.LibraryPaths = nil
	unprovenA := files.EpisodeStruct{AnimeID: 100, EpisodeNumber: 1, EpisodeHash: newHash, AnimeName: "Other", DownloadDate: at}
	unprovenB := unprovenA
	unprovenB.AnimeID = 300 // AniList says entry 300 is media 9, not 100
	lone := files.EpisodeStruct{AnimeID: 777, EpisodeNumber: 1, EpisodeHash: oldHash, DownloadDate: at}

	fm := tempFileManager(t)
	if err := fm.SaveEpisodesToFile([]files.EpisodeStruct{copied, moved, differs, differsCopy, unprovenA, unprovenB, lone}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := fm.LoadConfigs()
	cfg.AnimeIDsAreMediaIDs = true // migrated by an older version: no mark in state.db
	if err := fm.SaveConfigs(cfg); err != nil {
		t.Fatal(err)
	}

	if err := MigrateAnimeIDsToMedia(fm); err != nil {
		t.Fatalf("repair failed: %v", err)
	}
	saved, _ := fm.LoadSavedEpisodes()
	got := map[files.EpisodeKey]bool{}
	for _, ep := range saved {
		got[ep.Key()] = true
	}
	if got[copied.Key()] {
		t.Error("the entry-id copy of episode 1 is still there")
	}
	for _, kept := range []files.EpisodeStruct{moved, differs, differsCopy, unprovenA, unprovenB, lone} {
		if !got[kept.Key()] {
			t.Errorf("record %+v was dropped; only a proven, alike copy may go", kept.Key())
		}
	}
	if len(saved) != 6 {
		t.Errorf("%d records after the repair, want 6", len(saved))
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the library file is gone: %v", err)
	}
	if marked, _ := fm.AnimeIDsAreMediaIDs(); !marked {
		t.Error("the repair should mark the records")
	}

	before := *calls
	if err := MigrateAnimeIDsToMedia(fm); err != nil {
		t.Fatal(err)
	}
	if *calls != before {
		t.Errorf("the repair ran again: %d more AniList calls", *calls-before)
	}
}

// AniList failing during the repair writes nothing, marks nothing, and fails the migration, so the
// pass waits instead of deleting through a copy.
func TestRepairMigrationCopies_AniListFailureWritesNothing(t *testing.T) {
	migrateAnimeIDsThrottle = 0
	defer anilist.MockAniListDo(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusTooManyRequests, Body: io.NopCloser(strings.NewReader("rate limited"))}, nil
	})()

	copied := files.EpisodeStruct{AnimeID: 583631757, EpisodeNumber: 1, EpisodeHash: oldHash}
	moved := copied
	moved.AnimeID = 194829
	fm := &animeIDMigrationFM{
		configs:  &files.Config{AnimeIDsAreMediaIDs: true},
		episodes: []files.EpisodeStruct{copied, moved},
	}
	if err := MigrateAnimeIDsToMedia(fm); err == nil {
		t.Fatal("want an error while AniList fails")
	}
	if len(fm.episodes) != 2 || fm.mediaIDsMarked {
		t.Errorf("records %d, marked %v; want both kept and no mark", len(fm.episodes), fm.mediaIDsMarked)
	}
}

// With no alike pair on disk, the repair asks AniList nothing and only marks.
func TestRepairMigrationCopies_NothingToRepairAsksNothing(t *testing.T) {
	calls, restore := countAniListCalls(t, map[int]int{})
	defer restore()
	fm := &animeIDMigrationFM{
		configs:  &files.Config{AnimeIDsAreMediaIDs: true},
		episodes: []files.EpisodeStruct{{AnimeID: 194829, EpisodeNumber: 1, EpisodeHash: oldHash}},
	}
	if err := MigrateAnimeIDsToMedia(fm); err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || !fm.mediaIDsMarked || len(fm.episodes) != 1 {
		t.Errorf("calls %d, marked %v, records %d; want none, marked, 1", *calls, fm.mediaIDsMarked, len(fm.episodes))
	}
}
