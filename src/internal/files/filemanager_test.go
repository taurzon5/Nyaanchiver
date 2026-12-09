package files

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func newTestManagerIn(t *testing.T, dir string) *FileManager {
	t.Helper()
	return NewManager(
		NewOSFileSystem(),
		filepath.Join(dir, "config.json"),
		filepath.Join(dir, "episodes"),
		filepath.Join(dir, "blocked"),
		filepath.Join(dir, "settings"),
		filepath.Join(dir, "standalone"),
	)
}

func newTestManager(t *testing.T) *FileManager {
	t.Helper()
	return newTestManagerIn(t, t.TempDir())
}

// The old blocked_episodes was an array of AniList node ids. Those ids no longer exist
// anywhere, so the legacy file has to be discarded — and not become an error, which would
// stall LoadBlockedEpisodes (and with it the verification pass) forever.
func TestLoadBlockedEpisodes_DiscardsLegacyIntList(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "blocked"), []byte("[416348,416349]"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	m := newTestManagerIn(t, dir)

	blocked, err := m.LoadBlockedEpisodes()
	if err != nil {
		t.Fatalf("legacy file must not become an error: %v", err)
	}
	if len(blocked) != 0 {
		t.Fatalf("want empty list, got %v", blocked)
	}

	// And the file works again in the new format.
	key := EpisodeKey{AnimeID: 21, Episode: 1123}
	if err := m.BlockEpisode(key); err != nil {
		t.Fatalf("BlockEpisode: %v", err)
	}
	blocked, err = m.LoadBlockedEpisodes()
	if err != nil || len(blocked) != 1 || blocked[0] != key {
		t.Fatalf("want [%v], got %v (err=%v)", key, blocked, err)
	}
}

func TestDeleteEmptyFolders(t *testing.T) {
	assertGone := func(t *testing.T, path, what string) {
		t.Helper()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s should have been deleted (%s): %v", what, path, err)
		}
	}
	assertKept := func(t *testing.T, path, what string) {
		t.Helper()
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s should have been kept (%s): %v", what, path, err)
		}
	}

	t.Run("deletes an empty library folder", func(t *testing.T) {
		completed := t.TempDir()
		empty := filepath.Join(completed, "Empty Anime")
		if err := os.MkdirAll(empty, 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}

		if err := newTestManager(t).DeleteEmptyFolders(completed); err != nil {
			t.Fatalf("DeleteEmptyFolders: %v", err)
		}

		assertGone(t, empty, "empty folder")
	})

	t.Run("deletes a folder that only has nfo files", func(t *testing.T) {
		completed := t.TempDir()
		dir := filepath.Join(completed, "Prisma Illya")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte("show"), 0644); err != nil {
			t.Fatalf("write tvshow.nfo: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "Anime - E01.nfo"), []byte("ep"), 0644); err != nil {
			t.Fatalf("write episode nfo: %v", err)
		}

		if err := newTestManager(t).DeleteEmptyFolders(completed); err != nil {
			t.Fatalf("DeleteEmptyFolders: %v", err)
		}

		assertGone(t, dir, "nfo-only folder")
	})

	// Jellyfin extracts chapter XML into a hidden .chapters/ dir. File managers hide it,
	// so the folder looks nfo-only; the sweep used to keep it because any subdirectory
	// was enough to bail out (homelab leftovers: FX Fighter Kurumi-chan and three more).
	t.Run("deletes a folder that only has nfo files and a .chapters dir", func(t *testing.T) {
		completed := t.TempDir()
		dir := filepath.Join(completed, "FX Fighter Kurumi-chan")
		chapters := filepath.Join(dir, ".chapters")
		if err := os.MkdirAll(chapters, 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte("show"), 0644); err != nil {
			t.Fatalf("write tvshow.nfo: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "FX Fighter Kurumi-chan - E01.nfo"), []byte("ep"), 0644); err != nil {
			t.Fatalf("write episode nfo: %v", err)
		}
		if err := os.WriteFile(filepath.Join(chapters, "FX Fighter Kurumi-chan - E01_chapters.xml"), []byte("<Chapters/>"), 0644); err != nil {
			t.Fatalf("write chapters xml: %v", err)
		}

		if err := newTestManager(t).DeleteEmptyFolders(completed); err != nil {
			t.Fatalf("DeleteEmptyFolders: %v", err)
		}

		assertGone(t, dir, "nfo+.chapters leftover folder")
	})

	t.Run("keeps a folder that has a video", func(t *testing.T) {
		completed := t.TempDir()
		dir := filepath.Join(completed, "Anime")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte("show"), 0644); err != nil {
			t.Fatalf("write nfo: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "video.mkv"), []byte("video"), 0644); err != nil {
			t.Fatalf("write video: %v", err)
		}

		if err := newTestManager(t).DeleteEmptyFolders(completed); err != nil {
			t.Fatalf("DeleteEmptyFolders: %v", err)
		}

		assertKept(t, dir, "folder with video")
		assertKept(t, filepath.Join(dir, "video.mkv"), "video")
	})

	t.Run("keeps a folder that has a non-chapters subdirectory", func(t *testing.T) {
		completed := t.TempDir()
		dir := filepath.Join(completed, "Anime")
		extras := filepath.Join(dir, "extras")
		if err := os.MkdirAll(extras, 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte("show"), 0644); err != nil {
			t.Fatalf("write nfo: %v", err)
		}

		if err := newTestManager(t).DeleteEmptyFolders(completed); err != nil {
			t.Fatalf("DeleteEmptyFolders: %v", err)
		}

		assertKept(t, dir, "folder with extras subdirectory")
		assertKept(t, extras, "extras subdirectory")
	})

	t.Run("keeps a folder that has a poster", func(t *testing.T) {
		completed := t.TempDir()
		dir := filepath.Join(completed, "Anime")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte("show"), 0644); err != nil {
			t.Fatalf("write nfo: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "poster.jpg"), []byte("art"), 0644); err != nil {
			t.Fatalf("write poster: %v", err)
		}

		if err := newTestManager(t).DeleteEmptyFolders(completed); err != nil {
			t.Fatalf("DeleteEmptyFolders: %v", err)
		}

		assertKept(t, dir, "folder with poster")
		assertKept(t, filepath.Join(dir, "poster.jpg"), "poster")
	})

	// The download directory holds the root marker and hardlink mode's seeding copies: the library
	// scan never goes in.
	t.Run("never enters the download directory", func(t *testing.T) {
		completed := t.TempDir()
		torrentDir := filepath.Join(completed, ".torrents", "abc123")
		if err := os.MkdirAll(torrentDir, 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}

		if err := newTestManager(t).DeleteEmptyFolders(completed); err != nil {
			t.Fatalf("DeleteEmptyFolders: %v", err)
		}

		assertKept(t, torrentDir, "empty torrent directory")
	})

	t.Run("rejects empty path", func(t *testing.T) {
		if err := newTestManager(t).DeleteEmptyFolders(""); err == nil {
			t.Error("want error for empty path, got nil")
		}
	})
}

// Regression: releasing several episodes at once from the UI fires a POST /release per
// episode in parallel, and each one does load -> mutate -> write the episodes file.
// Without a lock that loses updates and can even corrupt the file (two WriteFile
// truncating the same path at the same time), leaving LoadSavedEpisodes failing
// forever and taking /api/v1/animes down with 500.
func TestEpisodesFileConcurrency(t *testing.T) {
	seed := func(t *testing.T, m *FileManager, n int) {
		t.Helper()
		episodes := make([]EpisodeStruct, 0, n)
		for i := 0; i < n; i++ {
			episodes = append(episodes, EpisodeStruct{
				EpisodeNumber:   1 + i,
				EpisodeHash:     fmt.Sprintf("hash%04d", i),
				EpisodeName:     fmt.Sprintf("Very Long Anime Name To Fill The File - Episode %d", i),
				AnimeID:         488911345,
				AnimeName:       "Katainaka no Ossan, Kensei ni Naru II",
				DownloadDate:    time.Now(),
				ManuallyManaged: true,
			})
		}
		if err := m.SaveEpisodesToFile(episodes); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	t.Run("concurrent releases neither lose updates nor corrupt the file", func(t *testing.T) {
		const n = 30
		m := newTestManager(t)
		seed(t, m, n)

		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(ep int) {
				defer wg.Done()
				if err := m.UnmanageEpisode(EpisodeKey{AnimeID: 488911345, Episode: ep}); err != nil {
					t.Errorf("UnmanageEpisode(%d): %v", ep, err)
				}
			}(1 + i)
		}
		wg.Wait()

		got, err := m.LoadSavedEpisodes()
		if err != nil {
			t.Fatalf("episodes file corrupted: %v", err)
		}
		if len(got) != n {
			t.Fatalf("want %d saved episodes, got %d", n, len(got))
		}
		for _, ep := range got {
			if ep.ManuallyManaged {
				t.Errorf("episode %d is still manually managed: update lost", ep.EpisodeNumber)
			}
		}
	})

	// The daemon organizes torrents (UpsertEpisodes) while the UI polls
	// /api/v1/animes (LoadSavedEpisodes). A reader must never see the file
	// half-written.
	t.Run("concurrent read with write never sees a truncated file", func(t *testing.T) {
		const n = 40
		m := newTestManager(t)
		seed(t, m, n)

		done := make(chan struct{})
		var wg sync.WaitGroup

		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(done)
			for i := 0; i < 50; i++ {
				if err := m.UpsertEpisodes([]EpisodeStruct{{
					AnimeID:       488911345,
					EpisodeNumber: 1,
					EpisodeHash:   "hash0000",
					EpisodeName:   fmt.Sprintf("rewrite %d", i),
					DownloadDate:  time.Now(),
				}}); err != nil {
					t.Errorf("UpsertEpisodes: %v", err)
					return
				}
			}
		}()

		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				eps, err := m.LoadSavedEpisodes()
				if err != nil {
					t.Errorf("read got a corrupted file: %v", err)
					return
				}
				if len(eps) != n {
					t.Errorf("read got an incomplete file: want %d episodes, got %d", n, len(eps))
					return
				}
			}
		}()

		wg.Wait()
	})

	t.Run("concurrent block and unblock do not corrupt the file", func(t *testing.T) {
		const n = 30
		m := newTestManager(t)

		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(ep int) {
				defer wg.Done()
				if err := m.BlockEpisode(EpisodeKey{AnimeID: 488911345, Episode: ep}); err != nil {
					t.Errorf("BlockEpisode(%d): %v", ep, err)
				}
			}(1 + i)
		}
		wg.Wait()

		blocked, err := m.LoadBlockedEpisodes()
		if err != nil {
			t.Fatalf("blocked file corrupted: %v", err)
		}
		if len(blocked) != n {
			t.Fatalf("want %d blocked episodes, got %d: update lost", n, len(blocked))
		}
	})
}

// config.json holds the qBittorrent password and API keys: a save leaves it readable by the
// daemon's user only, even over a leftover temp file from a crash (decisions/234).
func TestSaveConfigs_FileIsPrivate(t *testing.T) {
	dir := t.TempDir()
	m := newTestManagerIn(t, dir)
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path+".tmp", []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.SaveConfigs(DefaultConfig()); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("config.json mode %o, want 600", perm)
	}
}

// Changes to one anime's settings made at once all stay: each reads and writes under the lock, so
// none saves over another's.
func TestUpdateAnimeSettings_ConcurrentChangesAllStay(t *testing.T) {
	m := newTestManager(t)
	const n = 20
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.UpdateAnimeSettings(7, func(s *AnimeSettings) bool {
				return s.AddAlias(fmt.Sprintf("alias %d", i), true, time.Now())
			}); err != nil {
				t.Errorf("update %d: %v", i, err)
			}
		}()
	}
	wg.Wait()

	s, err := m.LoadAnimeSettings(7)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Aliases) != n {
		t.Errorf("want %d aliases, got %d: a change was undone", n, len(s.Aliases))
	}
}

// A change that reports nothing changed writes nothing (decisions/225).
func TestUpdateAnimeSettings_NoChangeWritesNothing(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.UpdateAnimeSettings(7, func(*AnimeSettings) bool { return false }); err != nil {
		t.Fatal(err)
	}
	all, err := m.LoadAllAnimeSettings()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := all[7]; ok {
		t.Errorf("an unchanged anime got a settings row: %+v", all)
	}
}

// blacklistNamed gives the anime settings that a rekey has to carry: a blacklisting under name.
func blacklistNamed(t *testing.T, m *FileManager, animeID int, name string) {
	t.Helper()
	if _, err := m.UpdateAnimeSettings(animeID, func(s *AnimeSettings) bool {
		s.Blacklisted = &Blacklisting{Name: name}
		return true
	}); err != nil {
		t.Fatal(err)
	}
}

// The anime-id migration's move, its settings copy and its mark are one save: a fresh manager reads
// the mark and the copied settings (decisions/263).
func TestRekeyAnimeIDsMarksTheMediaIDs(t *testing.T) {
	dir := t.TempDir()
	m := newTestManagerIn(t, dir)
	if marked, err := m.AnimeIDsAreMediaIDs(); err != nil || marked {
		t.Fatalf("a new install is marked = %v, %v; want false", marked, err)
	}
	if err := m.SaveEpisodesToFile([]EpisodeStruct{{AnimeID: 488911345, EpisodeNumber: 1, EpisodeHash: "h", DownloadDate: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	blacklistNamed(t, m, 488911345, "Show")
	if moved, err := m.RekeyAnimeIDs(map[int]int{488911345: 194829}); err != nil || moved != 1 {
		t.Fatalf("RekeyAnimeIDs = %d, %v", moved, err)
	}
	again := newTestManagerIn(t, dir)
	if marked, err := again.AnimeIDsAreMediaIDs(); err != nil || !marked {
		t.Errorf("after the move, marked = %v, %v; want true", marked, err)
	}
	if s, err := again.LoadAnimeSettings(194829); err != nil || s == nil || s.Blacklisted == nil {
		t.Errorf("the entry's settings under the media id = %+v, %v; want them copied", s, err)
	}

	// An id that is an entry and a media id: each media id gets its own entry's settings as they
	// were loaded, never a copy made in the same save.
	for id, name := range map[int]string{100: "hundred", 200: "two hundred"} {
		blacklistNamed(t, m, id, name)
	}
	if _, err := m.RekeyAnimeIDs(map[int]int{100: 200, 200: 300}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int]string{200: "hundred", 300: "two hundred"} {
		if s, _ := m.LoadAnimeSettings(id); s == nil || s.Blacklisted == nil || s.Blacklisted.Name != want {
			t.Errorf("settings of %d = %+v; want %q's", id, s, want)
		}
	}
}

// Only an entry-id record whose copy under the media id is alike goes; in a chain (a media id that
// is itself an entry of the map) nothing does, and no copy is ever the last one dropped
// (decisions/264).
func TestDropMigrationCopiesDropsOnlyAlikeCopies(t *testing.T) {
	m := newTestManager(t)
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	rec := func(anime, ep int, hash string) EpisodeStruct {
		return EpisodeStruct{AnimeID: anime, EpisodeNumber: ep, EpisodeHash: hash, DownloadDate: at, LibraryPaths: []string{fmt.Sprintf("/lib/%d-%d.mkv", ep, len(hash))}}
	}
	differ := rec(20, 2, "h2")
	differ.LibraryPaths = nil
	all := []EpisodeStruct{
		rec(10, 1, "h1"), rec(20, 1, "h1"), // 10 is an entry of 20: alike, 10 goes
		rec(10, 2, "h2"), differ, // not alike: both stay
		rec(30, 1, "h3"), rec(40, 1, "h3"), rec(50, 1, "h3"), // 30 → 40 → 50, a chain: all stay
	}
	if err := m.SaveEpisodesToFile(all); err != nil {
		t.Fatal(err)
	}
	dropped, err := m.DropMigrationCopies(map[int]int{10: 20, 30: 40, 40: 50})
	if err != nil {
		t.Fatal(err)
	}
	saved, _ := m.LoadSavedEpisodes()
	left := map[EpisodeKey]bool{}
	for _, ep := range saved {
		left[ep.Key()] = true
	}
	if dropped != 1 || left[EpisodeKey{AnimeID: 10, Episode: 1}] || len(saved) != len(all)-1 {
		t.Errorf("dropped %d, left %v; want only 10/1 gone", dropped, left)
	}
	if marked, _ := m.AnimeIDsAreMediaIDs(); !marked {
		t.Error("dropping the copies should mark the media ids")
	}
}
