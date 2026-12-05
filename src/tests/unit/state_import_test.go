package unit

import (
	"encoding/json"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/browser"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	appenv "github.com/taurzon5/Nyaanchiver/src/internal/env"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/notifications"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/shoko"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// The JSON state of an install from before state.db, one file per store (decisions/218).
var oldStateFiles = map[string]string{
	"downloaded_episodes": `{"anime_id":21,"episode_hash":"h1","episode_name":"One Piece - 1100","episode_number":1100,"download_date":"2026-01-01T00:00:00Z"}
{"anime_id":21,"episode_hash":"h2","episode_name":"One Piece - 1101","episode_number":1101,"download_date":"2026-01-02T00:00:00Z"}
`,
	"blocked_episodes":       `[{"anime_id":21,"episode":1099}]`,
	"anime_settings":         `{"21":{"progress":1099},"154587":{"progress":3}}`,
	"standalone_animes":      `[154587,21]`,
	"anilist_cache":          `{"opaque":"to files"}`,
	"releases.json":          `{"h1":{"name":"[G] One Piece - 1100","origin":"search","added_at":"2026-01-01T00:00:00Z","release":{}}}`,
	"reviews.json":           `{"held":[{"id":"r1","anime_id":21,"anime_name":"One Piece","name":"[X] One Piece - 1102","title":"One Piece","magnet":"magnet:?","episodes":[1102],"held_at":"2026-01-03T00:00:00Z"}],"rejected":[]}`,
	"queues.json":            `[{"id":"default","name":"Default"},{"id":"airing","name":"Airing","animes":[21]}]`,
	"lists.json":             `[{"id":"mine","name":"Mine"},{"id":"theirs","name":"Theirs"}]`,
	"filters.json":           `[{"id":"dual","name":"Dual"}]`,
	"search_queue.json":      `{"entries":[{"media_id":154587,"name":"Frieren","joined_at":"2026-01-01T00:00:00Z","reason":"new","episodes":[1]}],"known":[21,154587],"used":2}`,
	"op_ed.json":             `{"records":[{"media_id":21,"name":"One Piece","hash":"oped","release":"[G] One Piece NCOP","files":["NCOP1.mkv"],"added_at":"2026-01-01T00:00:00Z"}]}`,
	"replacements.json":      `[{"new_hash":"n1","anime_id":21,"old":[{"anime_id":21,"episode_number":1100,"episode_hash":"h0","episode_name":"old","download_date":"2025-12-01T00:00:00Z"}],"created_at":"2026-01-01T00:00:00Z"}]`,
	"found_files.json":       `[{"id":"f1","path":"/elsewhere/a.mkv","size":10,"state":"waiting","found_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}]`,
	"placements.json":        `{"h1":{"hash":"h1","series_dir":"One Piece","kind":"episode","season":1},"h2":{"hash":"h2","series_dir":"One Piece","kind":"episode","season":1,"kept":true}}`,
	"shoko.json":             `{"url":"http://shoko:8111","series":{"7":{"id":7,"anidb":69,"name":"One Piece"}},"owned":{}}`,
	"notification_state":     `{"seeded":true,"season_complete":[130003]}`,
	"sweeps/1796000000.json": `{"read_at":"2026-11-29T00:00:00Z","newest":{"1_2":100},"requests":1,"rows":[{"id":100,"name":"[G] One Piece - 1101","magnet":"magnet:?a"}]}`,
	"sweeps/1796086400.json": `{"read_at":"2026-11-30T00:00:00Z","newest":{"1_2":101},"requests":1,"rows":[{"id":101,"name":"[G] One Piece - 1102","magnet":"magnet:?b"}]}`,
	"nyaa-files/123.json":    `[{"name":"One Piece - 1100.mkv","size_bytes":1000}]`,
	"nyaa-files/123.torrent": `d4:infoe`,
	"browser/gathered.json":  `{"releases":[{"id":"nyaa-1","name":"[G] One Piece - 1100","starred":true,"last_seen":"2026-01-01T00:00:00Z"}],"pages":[{"url":"https://nyaa.si/?q=one+piece","title":"Nyaa","seen":"2026-01-01T00:00:00Z","links":[],"releases":1}]}`,
	"pending_jobs.json":      `[{"id":"1","type":"organize","payload":{"hash":"h2"},"attempts":1,"max_retries":20,"next_run":"2026-01-01T00:00:00Z","created_at":"2026-01-01T00:00:00Z"}]`,
	"config.json":            `{"completed_anime_path":"/library"}`,
}

func writeOldState(t *testing.T, dir string) {
	t.Helper()
	for name, content := range oldStateFiles {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// openStores builds every store over dir the way main.go does and reads each once, which runs the
// imports.
type openedStores struct {
	fm           *files.FileManager
	releases     *files.ReleaseStore
	reviews      *files.ReviewStore
	queues       *files.QueueStore
	lists        *files.ListStore
	filters      *files.FilterStore
	searchQueue  *files.SearchQueueStore
	oped         *files.OPEDStore
	replacements *files.ReplacementStore
	found        *files.FoundStore
	sweeps       *files.SweepStore
	shoko        *shoko.Store
	gathered     *browser.Store
	placements   []torrents.Placement
}

func openStores(t *testing.T, dir string) openedStores {
	t.Helper()
	path := func(name string) string { return filepath.Join(dir, name) }
	o := openedStores{
		fm: files.NewManager(files.NewOSFileSystem(), path("config.json"), path("downloaded_episodes"),
			path("blocked_episodes"), path("anime_settings"), path("standalone_animes")),
		releases:     files.NewReleaseStore(path("releases.json")),
		reviews:      files.NewReviewStore(path("reviews.json"), nil),
		queues:       files.NewQueueStore(path(files.QueuesFileName)),
		lists:        files.NewListStore(path(files.ListsFileName)),
		filters:      files.NewFilterStore(path(files.FiltersFileName)),
		searchQueue:  files.NewSearchQueueStore(path(files.SearchQueueFileName)),
		oped:         files.NewOPEDStore(path(files.OPEDFileName)),
		replacements: files.NewReplacementStore(path(files.ReplacementsFileName)),
		found:        files.NewFoundStore(path(files.FoundFilesFileName)),
		sweeps:       files.NewSweepStore(path(files.SweepsDirName)),
		shoko:        shoko.NewStore(dir),
		gathered:     browser.NewStore(dir, func() int { return 0 }),
	}
	o.placements = torrents.NewQBitBackend(dir, func() (torrents.QBitSettings, error) {
		return torrents.QBitSettings{}, fmt.Errorf("not used")
	}).Placements()
	jobs := daemon.NewJobQueue(o.fm, path("pending_jobs.json"))
	jobs.Start() // reads the saved jobs, which runs their import
	jobs.Stop()
	notifications.OpenState(path(notifications.StateFileName))
	t.Cleanup(notifications.ResetState)
	nyaa.SetFileListCacheDir(path(nyaa.FileListCacheFolder))
	t.Cleanup(func() { nyaa.SetFileListCacheDir("") })
	nyaa.CachedTorrentFileList(1) // runs the file lists' import
	mustRead := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	_, err := o.fm.LoadSavedEpisodes()
	mustRead("episodes", err)
	_, err = o.fm.LoadBlockedEpisodes()
	mustRead("blocked", err)
	_, err = o.fm.LoadAllAnimeSettings()
	mustRead("anime settings", err)
	_, err = o.fm.LoadStandaloneAnimes()
	mustRead("standalone", err)
	_, err = o.fm.LoadAnilistCache()
	mustRead("anilist cache", err)
	_, err = o.releases.All()
	mustRead("releases", err)
	_, err = o.reviews.List(0)
	mustRead("reviews", err)
	_, err = o.queues.All()
	mustRead("queues", err)
	_, err = o.lists.All()
	mustRead("lists", err)
	_, err = o.filters.All()
	mustRead("filters", err)
	_, err = o.searchQueue.Load()
	mustRead("search queue", err)
	_, err = o.oped.Load()
	mustRead("op_ed", err)
	_, err = o.replacements.All()
	mustRead("replacements", err)
	_, err = o.found.All()
	mustRead("found files", err)
	_, _, err = o.sweeps.All()
	mustRead("sweeps", err)
	return o
}

// An install's JSON state reads back the same through the stores once imported into state.db, and
// each imported file is kept beside it as <name>.migrated.
func TestStateImport_EndToEndFromJSONFiles(t *testing.T) {
	dir := t.TempDir()
	writeOldState(t, dir)
	o := openStores(t, dir)

	eps, _ := o.fm.LoadSavedEpisodes()
	if len(eps) != 2 || eps[0].EpisodeNumber != 1100 || eps[1].EpisodeHash != "h2" {
		t.Errorf("episodes = %+v", eps)
	}
	if blocked, _ := o.fm.LoadBlockedEpisodes(); len(blocked) != 1 || blocked[0] != (files.EpisodeKey{AnimeID: 21, Episode: 1099}) {
		t.Errorf("blocked = %+v", blocked)
	}
	if settings, _ := o.fm.LoadAllAnimeSettings(); len(settings) != 2 || settings[21].Progress != 1099 {
		t.Errorf("anime settings = %+v", settings)
	}
	if ids, _ := o.fm.LoadStandaloneAnimes(); fmt.Sprint(ids) != "[154587 21]" {
		t.Errorf("standalone = %v", ids)
	}
	if cache, _ := o.fm.LoadAnilistCache(); string(cache) != `{"opaque":"to files"}` {
		t.Errorf("anilist cache = %s", cache)
	}
	if all, _ := o.releases.All(); len(all) != 1 || all["h1"].Name != "[G] One Piece - 1100" {
		t.Errorf("releases = %+v", all)
	}
	if held, _ := o.reviews.List(0); len(held) != 1 || held[0].ID != "r1" {
		t.Errorf("reviews = %+v", held)
	}
	if qs, _ := o.queues.All(); len(qs) != 2 || qs[1].ID != "airing" || fmt.Sprint(qs[1].Animes) != "[21]" {
		t.Errorf("queues = %+v", qs)
	}
	if ls, _ := o.lists.All(); len(ls) != 2 || ls[0].ID != "mine" || ls[1].ID != "theirs" {
		t.Errorf("lists = %+v", ls)
	}
	if fs, _ := o.filters.All(); len(fs) != 1 || fs[0].Name != "Dual" {
		t.Errorf("filters = %+v", fs)
	}
	if sq, _ := o.searchQueue.Load(); len(sq.Entries) != 1 || sq.Used != 2 || fmt.Sprint(sq.Known) != "[21 154587]" {
		t.Errorf("search queue = %+v", sq)
	}
	if st, _ := o.oped.Load(); len(st.Records) != 1 || st.Records[0].Hash != "oped" {
		t.Errorf("op_ed = %+v", st)
	}
	if rs, _ := o.replacements.All(); len(rs) != 1 || rs[0].NewHash != "n1" || len(rs[0].Old) != 1 {
		t.Errorf("replacements = %+v", rs)
	}
	if ff, _ := o.found.All(); len(ff) != 1 || ff[0].State != files.FoundWaiting {
		t.Errorf("found files = %+v", ff)
	}
	if rows, readAt, _ := o.sweeps.All(); len(rows) != 2 || rows[1].ID != 101 || !readAt.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("sweeps = %+v, %v", rows, readAt)
	}
	if list, ok := nyaa.CachedTorrentFileList(123); !ok || len(list) != 1 || list[0].SizeBytes != 1000 {
		t.Errorf("file list 123 = %+v, %v", list, ok)
	}
	if series := o.shoko.SeriesList(); len(series) != 1 || series[0].Name != "One Piece" {
		t.Errorf("shoko series = %+v", series)
	}
	if r, ok := o.gathered.Get("nyaa-1"); !ok || !r.Starred {
		t.Errorf("gathered release = %+v, %v", r, ok)
	}
	if p, ok := o.gathered.Page("https://nyaa.si/?q=one+piece"); !ok || p.Releases != 1 {
		t.Errorf("gathered page = %+v, %v", p, ok)
	}
	sort.Slice(o.placements, func(i, j int) bool { return o.placements[i].Hash < o.placements[j].Hash })
	if len(o.placements) != 2 || o.placements[0].SeriesDir != "One Piece" || !o.placements[1].Kept {
		t.Errorf("placements = %+v", o.placements)
	}
	var seeded bool
	var complete []int
	notifications.UpdateState(func(s *notifications.AlertState) bool {
		seeded, complete = s.Seeded, s.SeasonComplete
		return false
	})
	if !seeded || fmt.Sprint(complete) != "[130003]" {
		t.Errorf("notification state = %v %v", seeded, complete)
	}
	db, _, _ := state.Existing(dir)
	if jobs, _, err := db.Rows("pending_jobs"); err != nil || len(jobs) != 1 || !strings.Contains(string(jobs[0].Body), `"hash":"h2"`) {
		t.Errorf("pending jobs = %+v, %v", jobs, err)
	}

	for name := range oldStateFiles {
		p := filepath.Join(dir, filepath.FromSlash(name))
		_, plainErr := os.Stat(p)
		_, backupErr := os.Stat(p + state.MigratedSuffix)
		staysAFile := name == "config.json" || strings.HasSuffix(name, ".torrent")
		switch {
		case staysAFile && (plainErr != nil || backupErr == nil):
			t.Errorf("%s must stay a file, untouched", name)
		case !staysAFile && (plainErr == nil || backupErr != nil):
			t.Errorf("%s: want only %s%s, got plain=%v backup=%v", name, name, state.MigratedSuffix, plainErr == nil, backupErr == nil)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "browser", state.FileName)); !os.IsNotExist(err) {
		t.Errorf("the gathered list opened a second database in browser/: %v", err)
	}

	// A second start reads the same from the database alone.
	again := files.NewReleaseStore(filepath.Join(dir, "releases.json"))
	if all, err := again.All(); err != nil || len(all) != 1 {
		t.Errorf("releases after a restart = %+v, %v", all, err)
	}
}

// The import against a copy of a real data folder, with the counts per table: a measuring
// instrument, not a regression test. Point NYAANCHIVER_IMPORT_DIR at a COPY (the import renames the files).
//
//	NYAANCHIVER_IMPORT_DIR=/tmp/copy go test ./src/tests/unit/ -run TestStateImport_RealDataFolder -v
func TestStateImport_RealDataFolder(t *testing.T) {
	dir := appenv.Get("IMPORT_DIR")
	if dir == "" {
		t.Skip("NYAANCHIVER_IMPORT_DIR not set")
	}
	before := countOldRecords(t, dir)
	openStores(t, dir)
	db, ok, err := state.Existing(dir)
	if err != nil || !ok {
		t.Fatalf("no state.db after the import: %v", err)
	}
	var tables []string
	for table := range before {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	t.Logf("%-22s %8s %8s", "table", "json", "rows")
	for _, table := range tables {
		rows, _, err := db.Rows(table)
		if err != nil {
			t.Errorf("%s: %v", table, err)
			continue
		}
		t.Logf("%-22s %8d %8d", table, before[table], len(rows))
		if before[table] != len(rows) {
			t.Errorf("%s: %d records in the JSON, %d rows", table, before[table], len(rows))
		}
	}
}

// countOldRecords counts the records of each old state file, by the table it imports into.
func countOldRecords(t *testing.T, dir string) map[string]int {
	t.Helper()
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return nil
		}
		return data
	}
	count := map[string]int{}
	listOrMap := func(table, name string) {
		data := read(name)
		if data == nil {
			return
		}
		var list []json.RawMessage
		var m map[string]json.RawMessage
		switch {
		case json.Unmarshal(data, &list) == nil:
			count[table] = len(list)
		case json.Unmarshal(data, &m) == nil:
			count[table] = len(m)
		default:
			t.Errorf("%s does not parse", name)
		}
	}
	doc := func(table, name string) {
		if read(name) != nil {
			count[table] = 1
		}
	}
	if data := read("downloaded_episodes"); data != nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.TrimSpace(line) != "" {
				count["downloaded_episodes"]++
			}
		}
	}
	for _, name := range []string{"blocked_episodes", "anime_settings", "standalone_animes", "releases.json",
		"queues.json", "lists.json", "filters.json", "replacements.json", "found_files.json", "placements.json", "pending_jobs.json"} {
		listOrMap(state.TableName(name), name)
	}
	for _, name := range []string{"anilist_cache", "reviews.json", "search_queue.json", "op_ed.json", "shoko.json", "notification_state"} {
		doc(state.TableName(name), name)
	}
	if data := read("browser/gathered.json"); data != nil {
		var f struct {
			Releases []json.RawMessage `json:"releases"`
			Pages    []json.RawMessage `json:"pages"`
		}
		if json.Unmarshal(data, &f) == nil {
			count["gathered"] = len(f.Releases) + len(f.Pages)
		}
	}
	for folder, table := range map[string]string{"sweeps": "sweeps", "nyaa-files": "nyaa_files"} {
		entries, _ := os.ReadDir(filepath.Join(dir, folder))
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".json") {
				count[table]++
			}
		}
	}
	return count
}
