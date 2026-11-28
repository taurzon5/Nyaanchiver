package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// The season marker MUST survive: each season is its own AniList entry, with its own
// id and cover. Stripping the marker dumped Season 1/2/3 into the same folder and Jellyfin
// matched everything to season 1 (decisions/045).
func TestSanitizeNameKeepsSeasonMarker(t *testing.T) {
	cases := map[string]string{
		"Anime/Name:Test":                                       "AnimeNameTest",
		"My Anime Season 2":                                     "My Anime Season 2",
		"Show 2nd Season":                                       "Show 2nd Season",
		"Mushoku Tensei: Jobless Reincarnation":                 "Mushoku Tensei Jobless Reincarnation",
		"Mushoku Tensei: Jobless Reincarnation Season 3":        "Mushoku Tensei Jobless Reincarnation Season 3",
		"Mushoku Tensei: Jobless Reincarnation Cour 2":          "Mushoku Tensei Jobless Reincarnation Cour 2",
		"Mushoku Tensei: Jobless Reincarnation Season 2 Part 2": "Mushoku Tensei Jobless Reincarnation Season 2 Part 2",
	}
	seen := make(map[string]string)
	for in, want := range cases {
		got := sanitizeName(in)
		if got != want {
			t.Errorf("sanitizeName(%q) = %q, want %q", in, got, want)
		}
		if other, dup := seen[got]; dup {
			t.Errorf("%q and %q land in the same folder %q", other, in, got)
		}
		seen[got] = in
	}
}

func TestBackfillShowNFOs(t *testing.T) {
	tmp := t.TempDir()
	existing := filepath.Join(tmp, "completed", "My Anime")
	writeFile(t, filepath.Join(existing, "My Anime - E01.mkv"), "video-bytes")
	gone := filepath.Join(tmp, "completed", "Deleted Anime")

	lib := NewLibrarian(NewOSFileSystem())
	lib.BackfillShowNFOs([]EpisodeStruct{
		{AnimeID: 194829, AnimeName: "My Anime", LibraryPaths: []string{filepath.Join(existing, "My Anime - E01.mkv")}},
		// Second episode of the same anime: must not duplicate work or fail.
		{AnimeID: 194829, AnimeName: "My Anime", LibraryPaths: []string{filepath.Join(existing, "My Anime - E02.mkv")}},
		// Folder that vanished from disk.
		{AnimeID: 111, AnimeName: "Deleted Anime", LibraryPaths: []string{filepath.Join(gone, "ep.mkv")}},
		// No id and no paths: ignored.
		{AnimeID: 0, AnimeName: "No ID", LibraryPaths: []string{filepath.Join(existing, "x.mkv")}},
		{AnimeID: 222, AnimeName: "Not Organized"},
	})

	data, err := os.ReadFile(filepath.Join(existing, "tvshow.nfo"))
	if err != nil {
		t.Fatalf("tvshow.nfo was not created by the backfill: %v", err)
	}
	if !strings.Contains(string(data), ">194829<") {
		t.Errorf("nfo with the wrong id:\n%s", data)
	}
	if _, err := os.Stat(gone); err == nil {
		t.Error("backfill created the folder of an anime that is no longer on disk")
	}
}

func TestRemoveFromLibrary(t *testing.T) {
	lib := NewLibrarian(NewOSFileSystem())
	assertMissing := func(t *testing.T, path, what string) {
		t.Helper()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s should be gone (%s): %v", what, path, err)
		}
	}
	assertPresent := func(t *testing.T, path, what string) {
		t.Helper()
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s should still exist (%s): %v", what, path, err)
		}
	}

	t.Run("video and sibling nfo both go", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "lib")
		video := filepath.Join(dir, "Anime - E05.mkv")
		nfo := filepath.Join(dir, "Anime - E05.nfo")
		writeFile(t, video, "video")
		writeFile(t, nfo, "nfo")

		if err := lib.RemoveFromLibrary(video); err != nil {
			t.Fatalf("RemoveFromLibrary: %v", err)
		}
		assertMissing(t, video, "video")
		assertMissing(t, nfo, "sidecar nfo")
	})

	t.Run("video only is not an error", func(t *testing.T) {
		video := filepath.Join(t.TempDir(), "lib", "a.mkv")
		writeFile(t, video, "x")

		if err := lib.RemoveFromLibrary(video); err != nil {
			t.Fatalf("RemoveFromLibrary: %v", err)
		}
		assertMissing(t, video, "video")
	})

	t.Run("nfo only when video already missing", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "lib")
		video := filepath.Join(dir, "Anime - E05.mkv")
		nfo := filepath.Join(dir, "Anime - E05.nfo")
		writeFile(t, nfo, "nfo")

		if err := lib.RemoveFromLibrary(video); err != nil {
			t.Fatalf("RemoveFromLibrary on missing video: %v", err)
		}
		assertMissing(t, nfo, "sidecar nfo")
	})

	t.Run("path that is itself an nfo does not hunt a further sidecar", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "lib")
		nfo := filepath.Join(dir, "foo.nfo")
		// A sibling "foo" with no extension must not be treated as a sidecar target.
		other := filepath.Join(dir, "foo")
		writeFile(t, nfo, "nfo")
		writeFile(t, other, "keep")

		if err := lib.RemoveFromLibrary(nfo); err != nil {
			t.Fatalf("RemoveFromLibrary: %v", err)
		}
		assertMissing(t, nfo, "nfo")
		assertPresent(t, other, "non-nfo sibling")
	})

	t.Run("empty path is a no-op", func(t *testing.T) {
		if err := lib.RemoveFromLibrary(""); err != nil {
			t.Errorf("RemoveFromLibrary(\"\") should be nil, got %v", err)
		}
	})
}

func TestRemoveFolderIfNoVideo(t *testing.T) {
	lib := NewLibrarian(NewOSFileSystem())
	assertMissing := func(t *testing.T, path, what string) {
		t.Helper()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s should be gone (%s): %v", what, path, err)
		}
	}
	assertPresent := func(t *testing.T, path, what string) {
		t.Helper()
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s should still exist (%s): %v", what, path, err)
		}
	}

	t.Run("nfo-only folder is wiped", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "Anime")
		writeFile(t, filepath.Join(dir, "tvshow.nfo"), "show")
		writeFile(t, filepath.Join(dir, "Anime - E01.nfo"), "ep")

		if err := lib.RemoveFolderIfNoVideo(dir); err != nil {
			t.Fatalf("RemoveFolderIfNoVideo: %v", err)
		}
		assertMissing(t, dir, "library folder")
	})

	t.Run("folder with a video is left untouched", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "Anime")
		video := filepath.Join(dir, "Anime - E01.mkv")
		nfo := filepath.Join(dir, "tvshow.nfo")
		writeFile(t, video, "video")
		writeFile(t, nfo, "show")

		if err := lib.RemoveFolderIfNoVideo(dir); err != nil {
			t.Fatalf("RemoveFolderIfNoVideo: %v", err)
		}
		assertPresent(t, dir, "library folder")
		assertPresent(t, video, "video")
		assertPresent(t, nfo, "tvshow.nfo")
	})

	// A hardlink-mode entry folder can be the same folder as a direct-mode series folder of the
	// same title, with an episode still downloading as .part in Season NN/. It must survive.
	t.Run("folder with a direct-mode download in progress is left untouched", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "Anime")
		partial := filepath.Join(dir, "Season 01", "Anime - S01E02.mkv.part")
		writeFile(t, partial, "half")
		writeFile(t, filepath.Join(dir, "tvshow.nfo"), "show")

		if err := lib.RemoveFolderIfNoVideo(dir); err != nil {
			t.Fatalf("RemoveFolderIfNoVideo: %v", err)
		}
		assertPresent(t, partial, "the .part file qBittorrent is writing")
	})

	t.Run("a .part that is not a video does not keep the folder", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "Anime")
		writeFile(t, filepath.Join(dir, "subs.ass.part"), "x")

		if err := lib.RemoveFolderIfNoVideo(dir); err != nil {
			t.Fatalf("RemoveFolderIfNoVideo: %v", err)
		}
		assertMissing(t, dir, "library folder")
	})

	t.Run("poster-only folder is wiped", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "Anime")
		writeFile(t, filepath.Join(dir, "poster.jpg"), "art")

		if err := lib.RemoveFolderIfNoVideo(dir); err != nil {
			t.Fatalf("RemoveFolderIfNoVideo: %v", err)
		}
		assertMissing(t, dir, "library folder")
	})

	t.Run("missing directory is not an error", func(t *testing.T) {
		if err := lib.RemoveFolderIfNoVideo(filepath.Join(t.TempDir(), "gone")); err != nil {
			t.Errorf("missing directory should be nil, got %v", err)
		}
	})

	t.Run("empty path is a no-op", func(t *testing.T) {
		if err := lib.RemoveFolderIfNoVideo(""); err != nil {
			t.Errorf("RemoveFolderIfNoVideo(\"\") should be nil, got %v", err)
		}
	})
}
