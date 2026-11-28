package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigDownloadPath(t *testing.T) {
	t.Run("derives the download directory from the library", func(t *testing.T) {
		c := &Config{CompletedAnimePath: filepath.Join("/mnt", "hd", "animes")}
		want := filepath.Join("/mnt", "hd", "animes", ".torrents")
		if got := c.DownloadPath(); got != want {
			t.Errorf("DownloadPath() = %q, want %q", got, want)
		}
	})

	// Critical guard: without it filepath.Join would return the relative path
	// ".torrents" and the library would resolve against the process
	// working directory. With "", QBitBackend.Ensure returns
	// ErrSessionNotReady, which is the current behavior for incomplete config.
	t.Run("empty library returns empty string", func(t *testing.T) {
		c := &Config{CompletedAnimePath: ""}
		if got := c.DownloadPath(); got != "" {
			t.Errorf("DownloadPath() = %q, want empty string", got)
		}
	})
}

// Download Full Megapacks starts on, and Shoko sees the app's paths as they are
// (decisions/149, decisions/152).
func TestShokoPackAndPathMapDefaults(t *testing.T) {
	c := DefaultConfig()
	if !c.ShokoFullPacks {
		t.Error("shoko_full_packs should default to on")
	}
	if c.ShokoPathMap == nil || len(c.ShokoPathMap) != 0 {
		t.Errorf("shoko_path_map should default to an empty list, got %#v", c.ShokoPathMap)
	}
	if got := c.ShokoPath("/mnt/anime/Show"); got != "/mnt/anime/Show" {
		t.Errorf("no map leaves the path as it is, got %q", got)
	}
}

// shoko_path_map translates through the longest matching prefix, both ways, and a folder is
// Shoko's when the path is it or lies inside it, whatever the separator (decisions/152).
func TestShokoPathMap(t *testing.T) {
	c := DefaultConfig()
	c.ShokoPathMap = []ShokoPathMapping{
		{App: "/mnt/media", Shoko: "/data"},
		{App: "/mnt/media/anime/", Shoko: "/import"},
		{App: "/mnt/win", Shoko: `D:\Anime`},
	}
	for app, want := range map[string]string{
		"/mnt/media/anime/Show": "/import/Show", // the longer prefix wins
		"/mnt/media/anime":      "/import",
		"/mnt/media/movies":     "/data/movies",
		"/mnt/mediax":           "/mnt/mediax", // a prefix of the name, not a folder
		"/srv/other":            "/srv/other",
		"/mnt/win/Show":         `D:\Anime/Show`,
	} {
		if got := c.ShokoPath(app); got != want {
			t.Errorf("ShokoPath(%q) = %q, want %q", app, got, want)
		}
	}
	if got := c.AppPathFromShoko("/import/"); got != "/mnt/media/anime" {
		t.Errorf("AppPathFromShoko(/import/) = %q", got)
	}
	if got := c.AppPathFromShoko(`D:\Anime\Show`); got != `/mnt/win\Show` {
		t.Errorf("AppPathFromShoko(windows) = %q", got)
	}
	for _, tc := range []struct {
		path, folder string
		want         bool
	}{
		{"/import", "/import/", true},
		{"/import/Show", "/import", true},
		{"/importer", "/import", false},
		{"/", "/import", false},
		{"", "/import", false},
		{"/import", "", false},
		{`D:\Anime/Show`, `D:\Anime\`, true},
	} {
		if got := UnderFolder(tc.path, tc.folder); got != tc.want {
			t.Errorf("UnderFolder(%q, %q) = %v, want %v", tc.path, tc.folder, got, tc.want)
		}
	}
}

// A config.json from before recent_shelf_days reads it as 3: LoadConfigs unmarshals over
// DefaultConfig().
func TestRecentShelfDaysDefaultsToThree(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"check_interval": 10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := newTestManagerIn(t, dir).LoadConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if c.RecentShelfDays != 3 {
		t.Errorf("recent_shelf_days %d, want 3", c.RecentShelfDays)
	}
}

// TestRetryLimitZeroBecomesOne: an older version saved episode_retry_limit 0, which tried no magnet
// at all and is refused now; left on disk it would make every later save fail. It loads as 1 and is
// written back (decisions/090).
func TestRetryLimitZeroBecomesOne(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"check_interval": 10, "episode_retry_limit": 0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := newTestManagerIn(t, dir).LoadConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if c.EpisodeRetryLimit != 1 {
		t.Errorf("EpisodeRetryLimit = %d, want 1", c.EpisodeRetryLimit)
	}
	saved, _ := os.ReadFile(path)
	if !strings.Contains(string(saved), `"episode_retry_limit": 1`) {
		t.Errorf("the 1 was not written back: %s", saved)
	}
}

// An empty library_mode in config.json means direct, the default (decisions/159), and so does the
// hardlink mode of the built-in client, which is gone.
func TestEmptyLibraryModeLoadsAsDirect(t *testing.T) {
	for _, tc := range []struct{ json, want string }{
		{`{"check_interval": 10}`, LibraryModeDirect},
		{`{"check_interval": 10, "library_mode": ""}`, LibraryModeDirect},
		// Hardlink mode needed the built-in client, which is gone.
		{`{"check_interval": 10, "library_mode": "hardlink"}`, LibraryModeDirect},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(tc.json), 0o644); err != nil {
			t.Fatal(err)
		}
		c, err := newTestManagerIn(t, dir).LoadConfigs()
		if err != nil {
			t.Fatal(err)
		}
		if c.LibraryMode != tc.want {
			t.Errorf("%s: LibraryMode = %q, want %q", tc.json, c.LibraryMode, tc.want)
		}
	}
}

// LegacyTorrentClient reads the key a config from before rain was dropped still carries, for
// daemon.RetireRain: "" when the file or the key is missing.
func TestLegacyTorrentClient(t *testing.T) {
	for _, tc := range []struct{ json, want string }{
		{`{"torrent_client": "qbittorrent"}`, "qbittorrent"},
		{`{"torrent_client": "builtin", "check_interval": 10}`, "builtin"},
		{`{"check_interval": 10}`, ""},
		{`not json`, ""},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(tc.json), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := newTestManagerIn(t, dir).LegacyTorrentClient(); got != tc.want {
			t.Errorf("%s: LegacyTorrentClient = %q, want %q", tc.json, got, tc.want)
		}
	}
	if got := newTestManagerIn(t, t.TempDir()).LegacyTorrentClient(); got != "" {
		t.Errorf("no config.json: LegacyTorrentClient = %q, want \"\"", got)
	}
}

// A hardlink install had the usual deletions and the episode limit: it loads as direct with
// auto_delete_downloads on, so it keeps both, and the migration is saved.
func TestHardlinkConfigLoadsAsDirectWithAutoDelete(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"check_interval": 10, "library_mode": "hardlink", "auto_delete_downloads": false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := newTestManagerIn(t, dir).LoadConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if !c.IsDirectMode() || !c.AutoDeleteDownloads || c.LiftsEpisodeLimit() {
		t.Fatalf("mode %q, auto delete %v: want direct with auto delete on", c.LibraryMode, c.AutoDeleteDownloads)
	}
	saved, _ := os.ReadFile(path)
	if !strings.Contains(string(saved), `"auto_delete_downloads": true`) {
		t.Errorf("the migration was not saved: %s", saved)
	}
	// An empty or missing mode was already direct: auto delete is left as it is.
	if err := os.WriteFile(path, []byte(`{"check_interval": 10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, _ := newTestManagerIn(t, dir).LoadConfigs(); c.AutoDeleteDownloads {
		t.Error("a config without library_mode turned auto delete on")
	}
}
