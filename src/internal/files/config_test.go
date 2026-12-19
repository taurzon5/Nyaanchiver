package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
		"/mnt/win/Show":         `D:\Anime\Show`, // Shoko's separators (decisions/248)
	} {
		if got := c.ShokoPath(app); got != want {
			t.Errorf("ShokoPath(%q) = %q, want %q", app, got, want)
		}
	}
	if got := c.AppPathFromShoko("/import/"); got != "/mnt/media/anime" {
		t.Errorf("AppPathFromShoko(/import/) = %q", got)
	}
	if got := c.AppPathFromShoko(`D:\Anime\Show`); got != "/mnt/win/Show" {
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

// A hardlink install had the usual deletions and the episode limit: with library_mode gone it loads
// with auto_delete_downloads on, so it keeps both, and the migration is saved (decisions/159).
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
	if !c.AutoDeleteDownloads || c.LiftsEpisodeLimit() {
		t.Fatalf("auto delete %v: want it on, the limit kept", c.AutoDeleteDownloads)
	}
	saved, _ := os.ReadFile(path)
	if !strings.Contains(string(saved), `"auto_delete_downloads": true`) || strings.Contains(string(saved), "library_mode") {
		t.Errorf("the migration was not saved, or the key stayed: %s", saved)
	}
	// A missing or "direct" mode was already direct: auto delete is left as it is.
	if err := os.WriteFile(path, []byte(`{"check_interval": 10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, _ := newTestManagerIn(t, dir).LoadConfigs(); c.AutoDeleteDownloads {
		t.Error("a config without library_mode turned auto delete on")
	}
}

// A config.json saved before the audio-language criterion loads with it first in each family and is
// saved once; a family saved with "languages" keeps its order, the criterion unticked included
// (decisions/233).
func TestLoadConfigsAddsTheLanguageCriterionOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	old := `{"check_interval": 10, "priorities": {"bd": {"criteria_order": ["health", "size"]}, "web": {"criteria_order": ["fansub"], "languages": ["dual", "en", "ja"]}}}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := newTestManagerIn(t, dir).LoadConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Priorities.BD.CriteriaOrder; len(got) != 3 || got[0] != "language" {
		t.Errorf("bd criteria = %v, want language first", got)
	}
	if got := c.Priorities.Web.CriteriaOrder; len(got) != 1 || got[0] != "fansub" {
		t.Errorf("web criteria = %v, want it as saved", got)
	}
	saved, _ := os.ReadFile(path)
	if strings.Count(string(saved), `"languages"`) != 3 {
		t.Errorf("the upgrade was not saved: %s", saved)
	}
}

// An rc.4 config with book_scan_unmatched off meant "only AniList's matches": with AniList matching
// a setting of its own, off by default, it turns on, once; one with unmatched on, or one that has
// the new key, is left as it is (decisions/294).
func TestLoadConfigsKeepsAniListOnlyScans(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want bool
	}{
		"rc.4, AniList matches only": {`{"book_daily_scan": true, "book_scan_unmatched": false}`, true},
		"rc.4, everything":           {`{"book_daily_scan": true, "book_scan_unmatched": true}`, false},
		"no scan settings":           {`{"check_interval": 10}`, false},
		"new key off":                {`{"book_scan_unmatched": false, "book_scan_anilist": false}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.json")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
			c, err := newTestManagerIn(t, dir).LoadConfigs()
			if err != nil {
				t.Fatal(err)
			}
			if c.BookScanAniList != tc.want {
				t.Errorf("book_scan_anilist = %v, want %v", c.BookScanAniList, tc.want)
			}
			if saved, _ := os.ReadFile(path); tc.want && !strings.Contains(string(saved), `"book_scan_anilist": true`) {
				t.Errorf("the migration was not saved: %s", saved)
			}
		})
	}
}

// A config.json that doesn't parse is the user's settings, a trailing comma away from working: the
// load refuses with the file and the place, and never writes the defaults over it (decisions/254).
func TestUnreadableConfigIsRefusedAndKept(t *testing.T) {
	for name, body := range map[string]string{
		"trailing comma": "{\n  \"check_interval\": 10,\n  \"qbittorrent_password\": \"secret\",\n}\n",
		"wrong type":     "{\n  \"check_interval\": \"ten\"\n}\n",
		"empty":          "  \n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.json")
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := newTestManagerIn(t, dir).LoadConfigs()
			if err == nil {
				t.Fatal("an unreadable config.json loaded")
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("the error doesn't name the file: %v", err)
			}
			if saved, _ := os.ReadFile(path); string(saved) != body {
				t.Errorf("config.json was rewritten:\n%s", saved)
			}
			if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
				t.Errorf("a temp file was left: %v", err)
			}
		})
	}
}

// A config.json deleted while the daemon runs is not a first run: the defaults would name the
// default library, read as a swapped library on the next connection (decisions/034). The settings
// the daemon last read come back, on disk and in the load (decisions/262).
func TestConfigDeletedWhileRunningIsWrittenBackFromMemory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	library := filepath.Join(dir, "my-library")
	body := `{"completed_anime_path": "` + library + `", "anilist_usernames": ["someone"], "check_interval": 25}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newTestManagerIn(t, dir)
	if _, err := m.LoadConfigs(); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	c, err := m.LoadConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if c.CompletedAnimePath != library || c.CheckInterval != 25 || len(c.AnilistUsernames) != 1 {
		t.Errorf("loaded %q, every %d min, accounts %v; want the settings the daemon ran on",
			c.CompletedAnimePath, c.CheckInterval, c.AnilistUsernames)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("config.json was not written back: %v", err)
	}
	if string(saved) != body {
		t.Errorf("config.json written back as:\n%s\nwant the file the daemon read:\n%s", saved, body)
	}
}

// The same after a save: what comes back is the last thing written, not the defaults.
func TestConfigDeletedAfterASaveComesBackAsSaved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	m := newTestManagerIn(t, dir)
	c, err := m.LoadConfigs() // the first run: the defaults
	if err != nil {
		t.Fatal(err)
	}
	c.CompletedAnimePath = filepath.Join(dir, "chosen")
	if err := m.SaveConfigs(c); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	got, err := m.LoadConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if got.CompletedAnimePath != c.CompletedAnimePath {
		t.Errorf("library after the file vanished = %q, want the saved %q", got.CompletedAnimePath, c.CompletedAnimePath)
	}
}

// A config.json that can't be written back is an error for every reader, never the defaults.
func TestConfigDeletedAndFolderGoneIsAnError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"check_interval": 25}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newTestManagerIn(t, dir)
	if _, err := m.LoadConfigs(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if c, err := m.LoadConfigs(); err == nil {
		t.Fatalf("loaded %+v from a config.json that is gone and can't be written back", c.CheckInterval)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the data folder was created again: %v", err)
	}
}

// The place of a syntax or type error is given as line and column, for an editor.
func TestUnreadableConfigNamesTheLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	body := "{\n  \"check_interval\": 10,\n  \"min_seeders\": 3,\n}\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := newTestManagerIn(t, dir).LoadConfigs()
	if err == nil || !strings.Contains(err.Error(), "line 4, column 1") {
		t.Errorf("want the closing brace's line 4, column 1, got %v", err)
	}
	body = "{\n  \"check_interval\": \"ten\"\n}\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = newTestManagerIn(t, dir).LoadConfigs()
	if err == nil || !strings.Contains(err.Error(), "line 2,") {
		t.Errorf("want the value's line 2, got %v", err)
	}
}

// The --debug-anime run reads the real data folder beside a daemon that may be of another version:
// LoadConfigs writes nothing there, neither the defaults of a missing file nor a migration, and a
// save is refused (decisions/218, decisions/254).
func TestReadOnlyRunNeverWritesConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	m := newTestManagerIn(t, dir)
	m.readOnly = true
	if _, err := m.LoadConfigs(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a missing config.json was created: %v", err)
	}

	old := `{"check_interval": 10, "episode_retry_limit": 0, "anilist_username": "someone", "torrent_client": "qbittorrent", "priorities": {"bd": {"criteria_order": ["health"]}}}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := m.LoadConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if c.EpisodeRetryLimit != 1 || len(c.AnilistUsernames) != 1 || c.Priorities.BD.CriteriaOrder[0] != "language" {
		t.Errorf("the migrations should still apply in memory: retry %d, accounts %v, bd %v",
			c.EpisodeRetryLimit, c.AnilistUsernames, c.Priorities.BD.CriteriaOrder)
	}
	if err := m.SaveConfigs(c); err == nil {
		t.Error("a save in the read-only run succeeded")
	}
	if saved, _ := os.ReadFile(path); string(saved) != old {
		t.Errorf("config.json was rewritten:\n%s", saved)
	}
}
