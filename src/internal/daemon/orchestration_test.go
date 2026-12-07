package daemon

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/notifications"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// orchestrationFM is a FileManager mock recording upserts/deletes for orchestration tests.
type orchestrationFM struct {
	mockFileManagerForEpisodes
	saved    []files.EpisodeStruct
	upserted [][]files.EpisodeStruct
	deleted  []files.EpisodeKey
	configs  *files.Config
	blocked  []files.EpisodeKey
}

func (m *orchestrationFM) LoadBlockedEpisodes() ([]files.EpisodeKey, error) { return m.blocked, nil }

func (m *orchestrationFM) LoadSavedEpisodes() ([]files.EpisodeStruct, error) { return m.saved, nil }
func (m *orchestrationFM) LoadConfigs() (*files.Config, error)               { return m.configs, nil }
func (m *orchestrationFM) UpsertEpisodes(eps []files.EpisodeStruct) error {
	m.upserted = append(m.upserted, eps)
	// Reflect the write-back so a later LoadSavedEpisodes sees LibraryPaths, as the real
	// FileManager does: matched by EpisodeKey (anime and episode), and what is new appended.
	for _, up := range eps {
		i := slices.IndexFunc(m.saved, func(ep files.EpisodeStruct) bool { return ep.Key() == up.Key() })
		if i < 0 {
			m.saved = append(m.saved, up)
			continue
		}
		m.saved[i] = up
	}
	return nil
}
func (m *orchestrationFM) DeleteEpisodesFromFile(keys []files.EpisodeKey) error {
	m.deleted = append(m.deleted, keys...)
	return nil
}

func makeTorrentDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "episode.mkv"), []byte("video"), 0644); err != nil {
		t.Fatalf("write video: %v", err)
	}
	return dir
}

// Every torrent the app adds is placed; one without a placement (added by hand in qBittorrent, in
// the app's category) has nothing the app could organize: there is no hardlink any more. It is
// dropped, not retried, and its records are left as they are.
func TestOrganizeTorrent_WithoutAPlacementOrganizesNothing(t *testing.T) {
	dataDir := makeTorrentDataDir(t)
	const hash = "0123456789abcdef0123456789abcdef01234567"
	backend := torrents.NewFakeBackend()
	backend.AddCompleted(hash, dataDir)
	fm := &orchestrationFM{
		saved:   []files.EpisodeStruct{{EpisodeHash: hash, AnimeName: "My Anime", EpisodeNumber: 5}},
		configs: &files.Config{CompletedAnimePath: t.TempDir()},
	}
	if ok := organizeTorrent(hash, backend, files.NewLibrarian(files.NewOSFileSystem()), fm, fm.configs, false); !ok {
		t.Fatal("an unplaced torrent must be dropped, not retried")
	}
	if len(fm.upserted) != 0 || len(fm.saved[0].LibraryPaths) != 0 {
		t.Fatalf("nothing may be recorded: upserted=%v saved=%v", fm.upserted, fm.saved)
	}
}

func TestOrganizeTorrent_NotCompletedRetries(t *testing.T) {
	const hash = "0123456789abcdef0123456789abcdef01234567"
	backend := torrents.NewFakeBackend()
	if _, err := backend.Add("magnet:?xt=urn:btih:" + hash); err != nil {
		t.Fatal(err)
	}
	fm := &orchestrationFM{
		saved:   []files.EpisodeStruct{{EpisodeNumber: 1, EpisodeHash: hash}},
		configs: &files.Config{CompletedAnimePath: t.TempDir()},
	}
	if ok := organizeTorrent(hash, backend, files.NewLibrarian(files.NewOSFileSystem()), fm, fm.configs, false); ok {
		t.Error("organizeTorrent should return false (retry) when torrent not completed")
	}
}

func TestOrganizeTorrent_NoMatchingEpisodeRetries(t *testing.T) {
	const hash = "0123456789abcdef0123456789abcdef01234567"
	backend := torrents.NewFakeBackend()
	backend.AddCompleted(hash, t.TempDir())
	fm := &orchestrationFM{saved: nil, configs: &files.Config{CompletedAnimePath: t.TempDir()}}
	if ok := organizeTorrent(hash, backend, files.NewLibrarian(files.NewOSFileSystem()), fm, fm.configs, false); ok {
		t.Error("organizeTorrent should return false (retry) when no saved episode matches")
	}
}

func TestRemoveEpisodesAndLinks_BatchGuard(t *testing.T) {
	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	saved := []files.EpisodeStruct{
		{EpisodeNumber: 1, EpisodeHash: hash, IsBatch: true},
		{EpisodeNumber: 2, EpisodeHash: hash, IsBatch: true},
	}
	lib := files.NewLibrarian(files.NewOSFileSystem())

	// Delete only episode 1 → sibling survives → torrent kept.
	backend := torrents.NewFakeBackend()
	backend.AddCompleted(hash, t.TempDir())
	fm := &orchestrationFM{saved: saved}
	removeEpisodesAndLinks(fm, backend, lib, []files.EpisodeKey{{Episode: 1}}, saved, false, false, nil)
	if _, ok := backend.Get(hash); !ok {
		t.Error("torrent should be kept while a batch sibling survives")
	}

	// Delete both → torrent removed.
	backend2 := torrents.NewFakeBackend()
	backend2.AddCompleted(hash, t.TempDir())
	fm2 := &orchestrationFM{saved: saved}
	removeEpisodesAndLinks(fm2, backend2, lib, []files.EpisodeKey{{Episode: 1}, {Episode: 2}}, saved, false, false, nil)
	if _, ok := backend2.Get(hash); ok {
		t.Error("torrent should be removed when all batch siblings are deleted")
	}
}

// Deleting an episode fires episode_deleted (and Jellyfin rescans); with keepData the library
// does not change, so it does not fire.
func TestRemoveEpisodesAndLinks_FiresEpisodeDeletedWebhook(t *testing.T) {
	saved := []files.EpisodeStruct{{AnimeName: "Frieren", EpisodeNumber: 3}}
	cfg := func(url string) *files.Config {
		return &files.Config{Notifications: files.NotificationsConfig{Webhooks: []files.WebhookPreset{{
			Name: "spy", URL: url, Method: http.MethodPost,
			Body:   `{"anime":"{{anime_name}}","episode":"{{episode}}"}`,
			Events: []string{"episode_deleted"},
		}}}}
	}
	lib := files.NewLibrarian(files.NewOSFileSystem())
	keys := []files.EpisodeKey{{Episode: 3}}

	spy := newWebhookSpy(t)
	fm := &orchestrationFM{saved: saved, configs: cfg(spy.server.URL)}
	if err := removeEpisodesAndLinks(fm, torrents.NewFakeBackend(), lib, keys, saved, false, false, nil); err != nil {
		t.Fatal(err)
	}
	if body := spy.waitForCall(t); body != `{"anime":"Frieren","episode":"3"}` {
		t.Errorf("unexpected webhook body: %s", body)
	}

	spy2 := newWebhookSpy(t)
	fm2 := &orchestrationFM{saved: saved, configs: cfg(spy2.server.URL)}
	if err := removeEpisodesAndLinks(fm2, torrents.NewFakeBackend(), lib, keys, saved, true, false, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := spy2.callCount(); n != 0 {
		t.Errorf("keepData must not fire episode_deleted, got %d calls", n)
	}
}

// Deleting a whole pack is one episode_deleted (one Jellyfin scan) naming only the anime — not one
// webhook per record.
func TestRemoveEpisodesAndLinks_PackFiresOneEpisodeDeletedWebhook(t *testing.T) {
	const hash = "pack"
	saved := []files.EpisodeStruct{
		{AnimeID: 7, AnimeName: "Frieren", EpisodeNumber: 1, EpisodeHash: hash, IsBatch: true},
		{AnimeID: 7, AnimeName: "Frieren", EpisodeNumber: 2, EpisodeHash: hash, IsBatch: true},
		{AnimeID: 7, AnimeName: "Frieren", EpisodeNumber: 3, EpisodeHash: hash, IsBatch: true},
	}
	spy := newWebhookSpy(t)
	fm := &orchestrationFM{saved: saved, configs: &files.Config{Notifications: files.NotificationsConfig{Webhooks: []files.WebhookPreset{{
		Name: "spy", URL: spy.server.URL, Method: http.MethodPost,
		Body: "{{title}}|{{episode}}|{{message}}", Events: []string{"episode_deleted"},
	}}}}}
	keys := []files.EpisodeKey{{AnimeID: 7, Episode: 1}, {AnimeID: 7, Episode: 2}, {AnimeID: 7, Episode: 3}}
	if err := removeEpisodesAndLinks(fm, torrents.NewFakeBackend(), files.NewLibrarian(files.NewOSFileSystem()), keys, saved, false, false, nil); err != nil {
		t.Fatal(err)
	}
	body := spy.waitForCall(t)
	time.Sleep(100 * time.Millisecond)
	if n := spy.callCount(); n != 1 {
		t.Fatalf("want one episode_deleted webhook for the pack, got %d", n)
	}
	if want := "Episodes deleted||Episodes of Frieren were removed from the library"; body != want {
		t.Errorf("body = %q, want %q", body, want)
	}
}

// A pack's records become one pack item per anime and torrent, not one item per record.
func TestEpisodeItems_PackIsOneItemPerAnimeAndTorrent(t *testing.T) {
	records := []files.EpisodeStruct{
		{AnimeID: 7, AnimeName: "Frieren", EpisodeNumber: 3, EpisodeHash: "h"},
		{AnimeID: 7, AnimeName: "Frieren", EpisodeNumber: 1, EpisodeHash: "h"},
		{AnimeID: 7, AnimeName: "Frieren", EpisodeNumber: 5, EpisodeHash: "h"},
		{AnimeID: 9, AnimeName: "Dandadan", EpisodeNumber: 4, EpisodeHash: "h"},
		{AnimeID: 7, AnimeName: "Frieren", EpisodeNumber: 6, EpisodeHash: "other"},
	}
	got := episodeItems(records)
	want := []notifications.Episode{
		{AnimeID: 7, AnimeName: "Frieren", Number: 1, PackSize: 3, TorrentHash: "h"},
		{AnimeID: 9, AnimeName: "Dandadan", Number: 4, PackSize: 1, TorrentHash: "h"},
		{AnimeID: 7, AnimeName: "Frieren", Number: 6, PackSize: 1, TorrentHash: "other"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("episodeItems = %+v, want %+v", got, want)
	}
}

// With batching off, deleting two animes at once is two webhooks, each with its own anime_id —
// not one webhook whose single-value variables come out blank.
func TestRemoveEpisodesAndLinks_TwoAnimesFireTwoWebhooks(t *testing.T) {
	saved := []files.EpisodeStruct{
		{AnimeID: 7, AnimeName: "Frieren", EpisodeNumber: 1, EpisodeHash: strings.Repeat("a", 40)},
		{AnimeID: 9, AnimeName: "Dandadan", EpisodeNumber: 4, EpisodeHash: strings.Repeat("b", 40)},
	}
	spy := newWebhookSpy(t)
	fm := &orchestrationFM{saved: saved, configs: &files.Config{Notifications: files.NotificationsConfig{Webhooks: []files.WebhookPreset{{
		Name: "spy", URL: spy.server.URL, Method: http.MethodPost,
		Body: "{{anime_id}}|{{episode}}", Events: []string{"episode_deleted"},
	}}}}}
	keys := []files.EpisodeKey{{AnimeID: 7, Episode: 1}, {AnimeID: 9, Episode: 4}}
	if err := removeEpisodesAndLinks(fm, torrents.NewFakeBackend(), files.NewLibrarian(files.NewOSFileSystem()), keys, saved, false, false, nil); err != nil {
		t.Fatal(err)
	}
	spy.waitForCall(t)
	spy.waitForCall(t)
	spy.mu.Lock()
	got := slices.Clone(spy.bodies)
	spy.mu.Unlock()
	slices.Sort(got)
	if want := []string{"7|1", "9|4"}; !slices.Equal(got, want) {
		t.Errorf("bodies = %v, want %v", got, want)
	}
}

// --- P5.1: torrent completion event → JobOrganize enqueued AND executed ---

// configWithCompletedWebhook returns a library config plus a webhook subscribed to
// download_completed, echoing the interpolated variables into the request body.
func configWithCompletedWebhook(completedPath, url string) *files.Config {
	return &files.Config{
		CompletedAnimePath:     completedPath,
		RenameFilesForJellyfin: true,
		Notifications: files.NotificationsConfig{
			Webhooks: []files.WebhookPreset{{
				Name:   "spy",
				URL:    url,
				Method: http.MethodPost,
				Body:   `{"anime":"{{anime_name}}","episode":"{{episode}}"}`,
				Events: []string{"download_completed"},
			}},
		},
	}
}

// queuedOrganizeHashes returns the hashes of the JobOrganize jobs currently in the queue.
func queuedOrganizeHashes(t *testing.T, q *JobQueue) []string {
	t.Helper()
	var out []string
	for _, j := range q.jobs {
		if j.Type != JobOrganize {
			continue
		}
		var p OrganizePayload
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			t.Fatalf("unmarshal organize payload: %v", err)
		}
		out = append(out, p.Hash)
	}
	return out
}

// TestTorrentCompletion_EnqueuesAndRunsOrganize wires the *production* completion callback
// (the closure cmd/daemon/main.go installs on the backend) to a real JobQueue and drives a
// completion through the fake backend. Nothing is stubbed between the torrent event and the
// file landing in the library: the queue's own processDueJobs runs the job, the librarian
// creates a real hardlink on disk, LibraryPaths is written back and the webhook fires.
func TestTorrentCompletion_EnqueuesAndRunsOrganize(t *testing.T) {
	completed := t.TempDir()
	const hash = "0123456789abcdef0123456789abcdef01234567"

	spy := newWebhookSpy(t)
	fm := &orchestrationFM{
		saved: []files.EpisodeStruct{
			{EpisodeHash: hash, AnimeName: "My Anime", EpisodeNumber: 5},
		},
		configs: configWithCompletedWebhook(completed, spy.server.URL),
	}

	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = completed
	wantPath := placedOnDisk(t, backend, fm.configs, hash, 5)
	if _, err := backend.Add("magnet:?xt=urn:btih:" + hash); err != nil {
		t.Fatalf("Add: %v", err)
	}

	q := NewJobQueue(fm, filepath.Join(t.TempDir(), "jobs.json"))
	q.SetOrchestration(backend, files.NewLibrarian(files.NewOSFileSystem()))
	// Exactly the wiring from cmd/daemon/main.go.
	backend.SetCallbacks(func(h string) { q.EnqueueOrganize(h) }, nil)

	// The torrent finishes: the backend's poll sees it complete and fires this callback.
	backend.CompleteTorrent(hash, completed)

	queued := queuedOrganizeHashes(t, q)
	if len(queued) != 1 || queued[0] != hash {
		t.Fatalf("completion should have enqueued one JobOrganize for %s, queue has %v", hash, queued)
	}

	// ...and the queue actually executes it.
	q.processDueJobs()

	if len(q.jobs) != 0 {
		t.Errorf("job should be drained after a successful run, %d left", len(q.jobs))
	}
	if len(fm.saved[0].LibraryPaths) != 1 || fm.saved[0].LibraryPaths[0] != wantPath || !fm.saved[0].DirectLibrary {
		t.Errorf("expected LibraryPaths written back to %s, got %+v", wantPath, fm.saved[0])
	}
	body := spy.waitForCall(t)
	if !strings.Contains(body, `"anime":"My Anime"`) || !strings.Contains(body, `"episode":"5"`) {
		t.Errorf("download_completed webhook body = %s", body)
	}
}

// A completion whose episode record is not persisted yet must not be lost: the job stays in
// the queue with an incremented attempt count (bounded retry), it is not silently dropped.
func TestTorrentCompletion_JobRetriesWhenEpisodeNotSavedYet(t *testing.T) {
	dataDir := makeTorrentDataDir(t)
	const hash = "0123456789abcdef0123456789abcdef01234567"

	fm := &orchestrationFM{configs: &files.Config{CompletedAnimePath: t.TempDir()}}
	backend := torrents.NewFakeBackend()
	if _, err := backend.Add("magnet:?xt=urn:btih:" + hash); err != nil {
		t.Fatalf("Add: %v", err)
	}

	q := NewJobQueue(fm, filepath.Join(t.TempDir(), "jobs.json"))
	q.SetOrchestration(backend, files.NewLibrarian(files.NewOSFileSystem()))
	backend.SetCallbacks(func(h string) { q.EnqueueOrganize(h) }, nil)

	backend.CompleteTorrent(hash, dataDir)
	q.processDueJobs()

	if len(q.jobs) != 1 {
		t.Fatalf("job should survive for a retry, queue has %d jobs", len(q.jobs))
	}
	if q.jobs[0].Attempts != 1 {
		t.Errorf("expected attempts=1 after the failed run, got %d", q.jobs[0].Attempts)
	}
	if !q.jobs[0].NextRun.After(q.jobs[0].CreatedAt) {
		t.Error("failed job should have been rescheduled with a backoff")
	}
}

// --- P5.2: deleting an episode frees BOTH links, with real files on disk ---

// makeTorrentDir writes the given file names into a fresh "torrent data dir" under root.
func makeTorrentDir(t *testing.T, root string, names ...string) string {
	t.Helper()
	dir := filepath.Join(root, "torrent")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir torrent dir: %v", err)
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0644); err != nil {
			t.Fatalf("write %s: %v", n, err)
		}
	}
	return dir
}

// linkIntoLibrary hardlinks a torrent's video files into <completed>/<animeName>/, as hardlink mode
// did before it was removed, and returns the created paths: these tests delete records from that
// era, whose LibraryPaths are actual links on disk. A single episode gets the Jellyfin name.
func linkIntoLibrary(t *testing.T, lib files.Librarian, dataDir, completed, animeName string, episodeNumber *int, isBatch bool) []string {
	t.Helper()
	_ = lib
	dest := filepath.Join(completed, animeName)
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	var created []string
	for _, e := range entries {
		if e.IsDir() || !nyaa.IsVideoFile(e.Name()) {
			continue
		}
		name := e.Name()
		if episodeNumber != nil && !isBatch {
			name = fmt.Sprintf("%s - E%02d%s", animeName, *episodeNumber, filepath.Ext(name))
		}
		path := filepath.Join(dest, name)
		if err := os.Link(filepath.Join(dataDir, e.Name()), path); err != nil {
			t.Fatalf("link %s: %v", path, err)
		}
		created = append(created, path)
	}
	return created
}

func assertGone(t *testing.T, path, what string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("%s should be gone (%s), stat error = %v", what, path, err)
	}
}

func assertExists(t *testing.T, path, what string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("%s should still exist (%s): %v", what, path, err)
	}
}

// TestRemoveEpisodesAndLinks_RealHardlinks covers the "free BOTH links" contract with genuine
// hardlinks on disk (t.TempDir() + OSFileSystem), which the mock-only batch-guard test never
// exercised: it never populated LibraryPaths, so the library half was untested.
func TestRemoveEpisodesAndLinks_RealHardlinks(t *testing.T) {
	five := 5
	lib := files.NewLibrarian(files.NewOSFileSystem())

	t.Run("single episode: library link and torrent both go", func(t *testing.T) {
		root := t.TempDir()
		dataDir := makeTorrentDir(t, root, "episode.mkv")
		completed := filepath.Join(root, "library")
		const hash = "0123456789abcdef0123456789abcdef01234567"

		created := linkIntoLibrary(t, lib, dataDir, completed, "My Anime", &five, false)

		saved := []files.EpisodeStruct{
			{EpisodeHash: hash, AnimeName: "My Anime", EpisodeNumber: 5, LibraryPaths: created},
		}
		backend := torrents.NewFakeBackend()
		backend.AddCompleted(hash, dataDir)
		fm := &orchestrationFM{saved: saved}

		if err := removeEpisodesAndLinks(fm, backend, lib, []files.EpisodeKey{{Episode: 5}}, saved, false, false, nil); err != nil {
			t.Fatalf("removeEpisodesAndLinks: %v", err)
		}

		assertGone(t, created[0], "library hardlink")
		if _, ok := backend.Get(hash); ok {
			t.Error("torrent (seeding copy) should have been removed")
		}
		if !containsID(fm.deleted, files.EpisodeKey{Episode: 5}) {
			t.Errorf("episode record should have been deleted, got %v", fm.deleted)
		}
	})

	t.Run("surviving sibling: this episode's link goes, the torrent stays", func(t *testing.T) {
		// Two non-batch episodes sharing one infohash: the batch guard must keep the torrent
		// alive for the survivor while still freeing the deleted episode's library link.
		root := t.TempDir()
		dataDir := makeTorrentDir(t, root, "ep01.mkv", "ep02.mkv")
		completed := filepath.Join(root, "library")
		const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

		created := linkIntoLibrary(t, lib, dataDir, completed, "My Anime", nil, false)
		if len(created) != 2 {
			t.Fatalf("expected 2 library links, got %v", created)
		}

		saved := []files.EpisodeStruct{
			{EpisodeNumber: 1, EpisodeHash: hash, AnimeName: "My Anime", LibraryPaths: created[:1]},
			{EpisodeNumber: 2, EpisodeHash: hash, AnimeName: "My Anime", LibraryPaths: created[1:]},
		}
		backend := torrents.NewFakeBackend()
		backend.AddCompleted(hash, dataDir)
		fm := &orchestrationFM{saved: saved}

		if err := removeEpisodesAndLinks(fm, backend, lib, []files.EpisodeKey{{Episode: 1}}, saved, false, false, nil); err != nil {
			t.Fatalf("removeEpisodesAndLinks: %v", err)
		}

		assertGone(t, created[0], "deleted episode's library hardlink")
		assertExists(t, created[1], "surviving sibling's library hardlink")
		if _, ok := backend.Get(hash); !ok {
			t.Error("torrent must be kept while a sibling still references it")
		}
		// The seeding copies are untouched: only the library name was dropped.
		assertExists(t, filepath.Join(dataDir, "ep01.mkv"), "seeded file of the deleted episode")
		assertExists(t, filepath.Join(dataDir, "ep02.mkv"), "seeded file of the survivor")
	})

	t.Run("batch with a surviving sibling keeps both the torrent and its library files", func(t *testing.T) {
		// Batch library files keep raw release names, which cannot be mapped back to a single
		// episode, so they are only freed when the whole torrent goes (see the contract in
		// removeEpisodesAndLinks). This pins that deliberate asymmetry with real files.
		root := t.TempDir()
		dataDir := makeTorrentDir(t, root, "ep01.mkv", "ep02.mkv")
		completed := filepath.Join(root, "library")
		const hash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

		created := linkIntoLibrary(t, lib, dataDir, completed, "My Anime", nil, true)

		saved := []files.EpisodeStruct{
			{EpisodeNumber: 1, EpisodeHash: hash, AnimeName: "My Anime", IsBatch: true, LibraryPaths: created},
			{EpisodeNumber: 2, EpisodeHash: hash, AnimeName: "My Anime", IsBatch: true, LibraryPaths: created},
		}
		backend := torrents.NewFakeBackend()
		backend.AddCompleted(hash, dataDir)
		fm := &orchestrationFM{saved: saved}

		if err := removeEpisodesAndLinks(fm, backend, lib, []files.EpisodeKey{{Episode: 1}}, saved, false, false, nil); err != nil {
			t.Fatalf("removeEpisodesAndLinks: %v", err)
		}

		if _, ok := backend.Get(hash); !ok {
			t.Error("torrent must be kept while a batch sibling survives")
		}
		for _, p := range created {
			assertExists(t, p, "batch library file with a surviving sibling")
		}
	})

	t.Run("batch fully deleted: every library file and the torrent go", func(t *testing.T) {
		root := t.TempDir()
		dataDir := makeTorrentDir(t, root, "ep01.mkv", "ep02.mkv")
		completed := filepath.Join(root, "library")
		const hash = "cccccccccccccccccccccccccccccccccccccccc"

		created := linkIntoLibrary(t, lib, dataDir, completed, "My Anime", nil, true)

		saved := []files.EpisodeStruct{
			{EpisodeNumber: 1, EpisodeHash: hash, AnimeName: "My Anime", IsBatch: true, LibraryPaths: created},
			{EpisodeNumber: 2, EpisodeHash: hash, AnimeName: "My Anime", IsBatch: true, LibraryPaths: created},
		}
		backend := torrents.NewFakeBackend()
		backend.AddCompleted(hash, dataDir)
		fm := &orchestrationFM{saved: saved}

		if err := removeEpisodesAndLinks(fm, backend, lib, []files.EpisodeKey{{Episode: 1}, {Episode: 2}}, saved, false, false, nil); err != nil {
			t.Fatalf("removeEpisodesAndLinks: %v", err)
		}

		for _, p := range created {
			assertGone(t, p, "batch library file after full deletion")
		}
		if _, ok := backend.Get(hash); ok {
			t.Error("torrent should be removed once no sibling references it")
		}
	})
}

func TestRemoveEpisodesAndLinks_LibraryFolderCleanup(t *testing.T) {
	lib := files.NewLibrarian(files.NewOSFileSystem())
	seedShow := func(t *testing.T, dir string, videos ...string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte("show"), 0644); err != nil {
			t.Fatalf("write tvshow.nfo: %v", err)
		}
		for _, name := range videos {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("video"), 0644); err != nil {
				t.Fatalf("write %s: %v", name, err)
			}
			sidecar := strings.TrimSuffix(name, filepath.Ext(name)) + ".nfo"
			if err := os.WriteFile(filepath.Join(dir, sidecar), []byte("nfo"), 0644); err != nil {
				t.Fatalf("write %s: %v", sidecar, err)
			}
		}
	}

	t.Run("last episode removes video, sidecar and folder", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "library", "Anime")
		seedShow(t, dir, "Anime - E01.mkv")
		video := filepath.Join(dir, "Anime - E01.mkv")

		saved := []files.EpisodeStruct{
			{EpisodeNumber: 1, AnimeName: "Anime", LibraryPaths: []string{video}},
		}
		fm := &orchestrationFM{saved: saved}
		if err := removeEpisodesAndLinks(fm, torrents.NewFakeBackend(), lib, []files.EpisodeKey{{Episode: 1}}, saved, false, false, nil); err != nil {
			t.Fatalf("removeEpisodesAndLinks: %v", err)
		}

		assertGone(t, video, "video")
		assertGone(t, filepath.Join(dir, "Anime - E01.nfo"), "sidecar")
		assertGone(t, dir, "library folder")
	})

	t.Run("one of two leaves sibling video, sidecar, tvshow.nfo and folder", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "library", "Anime")
		seedShow(t, dir, "Anime - E01.mkv", "Anime - E02.mkv")
		v1 := filepath.Join(dir, "Anime - E01.mkv")
		v2 := filepath.Join(dir, "Anime - E02.mkv")

		saved := []files.EpisodeStruct{
			{EpisodeNumber: 1, EpisodeHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AnimeName: "Anime", LibraryPaths: []string{v1}},
			{EpisodeNumber: 2, EpisodeHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", AnimeName: "Anime", LibraryPaths: []string{v2}},
		}
		backend := torrents.NewFakeBackend()
		backend.AddCompleted(saved[0].EpisodeHash, t.TempDir())
		backend.AddCompleted(saved[1].EpisodeHash, t.TempDir())
		fm := &orchestrationFM{saved: saved}

		if err := removeEpisodesAndLinks(fm, backend, lib, []files.EpisodeKey{{Episode: 1}}, saved, false, false, nil); err != nil {
			t.Fatalf("removeEpisodesAndLinks: %v", err)
		}

		assertGone(t, v1, "deleted episode video")
		assertGone(t, filepath.Join(dir, "Anime - E01.nfo"), "deleted episode sidecar")
		assertExists(t, v2, "sibling video")
		assertExists(t, filepath.Join(dir, "Anime - E02.nfo"), "sibling sidecar")
		assertExists(t, filepath.Join(dir, "tvshow.nfo"), "tvshow.nfo")
		assertExists(t, dir, "library folder")
	})

	t.Run("keepData leaves video, sidecar and folder", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "library", "Anime")
		seedShow(t, dir, "Anime - E01.mkv")
		video := filepath.Join(dir, "Anime - E01.mkv")

		saved := []files.EpisodeStruct{
			{EpisodeNumber: 1, AnimeName: "Anime", LibraryPaths: []string{video}},
		}
		fm := &orchestrationFM{saved: saved}
		if err := removeEpisodesAndLinks(fm, torrents.NewFakeBackend(), lib, []files.EpisodeKey{{Episode: 1}}, saved, true, false, nil); err != nil {
			t.Fatalf("removeEpisodesAndLinks: %v", err)
		}

		assertExists(t, video, "video")
		assertExists(t, filepath.Join(dir, "Anime - E01.nfo"), "sidecar")
		assertExists(t, dir, "library folder")
	})
}

func TestReconcileLibrary(t *testing.T) {
	const organized = "1111111111111111111111111111111111111111"
	const pending = "2222222222222222222222222222222222222222"
	const notComplete = "3333333333333333333333333333333333333333"

	downloaded := []torrents.TorrentInfo{
		{Hash: organized, Completed: true},
		{Hash: pending, Completed: true},
		{Hash: notComplete, Completed: false},
	}
	saved := []files.EpisodeStruct{
		{EpisodeNumber: 1, EpisodeHash: organized, LibraryPaths: []string{"/lib/a.mkv"}},
		{EpisodeNumber: 2, EpisodeHash: pending},
		{EpisodeNumber: 3, EpisodeHash: notComplete},
	}

	q := NewJobQueue(&orchestrationFM{}, filepath.Join(t.TempDir(), "jobs.json"))
	reconcileLibrary(downloaded, saved, q, false)

	// Only the pending (completed, no LibraryPaths) torrent should be enqueued.
	if len(q.jobs) != 1 {
		t.Fatalf("expected 1 enqueued job, got %d", len(q.jobs))
	}
	var p OrganizePayload
	if err := json.Unmarshal(q.jobs[0].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.Hash != pending {
		t.Errorf("expected enqueue for %s, got %s", pending, p.Hash)
	}
}

// --- P5.3: startup reconciliation ---

// TestReconcileLibrary_Marker pins down what the startup reconciliation treats as "not yet
// organized". The marker is an EMPTY LibraryPaths on the saved record — deliberately NOT
// "the hardlink is missing on disk", which is what the original design doc asked for. Keying
// off the record means a library file the user deleted on purpose is not silently recreated
// on every pass; keying off the disk would resurrect it forever.
func TestReconcileLibrary_Marker(t *testing.T) {
	newQueue := func(t *testing.T) *JobQueue {
		t.Helper()
		return NewJobQueue(&orchestrationFM{}, filepath.Join(t.TempDir(), "jobs.json"))
	}

	t.Run("seeding torrent without LibraryPaths is enqueued", func(t *testing.T) {
		const hash = "1111111111111111111111111111111111111111"
		q := newQueue(t)
		reconcileLibrary(
			[]torrents.TorrentInfo{{Hash: hash, Completed: true}},
			[]files.EpisodeStruct{{EpisodeNumber: 1, EpisodeHash: hash}},
			q, false,
		)
		got := queuedOrganizeHashes(t, q)
		if len(got) != 1 || got[0] != hash {
			t.Errorf("expected a JobOrganize for the unorganized seeding torrent, got %v", got)
		}
	})

	t.Run("seeding torrent with LibraryPaths is not enqueued even if the file is gone", func(t *testing.T) {
		const hash = "2222222222222222222222222222222222222222"
		// A path that provably does not exist: the marker is the record, not the disk.
		missing := filepath.Join(t.TempDir(), "deleted-by-the-user.mkv")
		assertGone(t, missing, "fixture path")

		q := newQueue(t)
		reconcileLibrary(
			[]torrents.TorrentInfo{{Hash: hash, Completed: true}},
			[]files.EpisodeStruct{{EpisodeNumber: 1, EpisodeHash: hash, LibraryPaths: []string{missing}}},
			q, false,
		)
		if got := queuedOrganizeHashes(t, q); len(got) != 0 {
			t.Errorf("an already-organized record must not be re-enqueued (deleted files stay deleted), got %v", got)
		}
	})

	t.Run("not-completed torrent is never enqueued", func(t *testing.T) {
		const hash = "3333333333333333333333333333333333333333"
		q := newQueue(t)
		reconcileLibrary(
			[]torrents.TorrentInfo{{Hash: hash, Completed: false}},
			[]files.EpisodeStruct{{EpisodeNumber: 1, EpisodeHash: hash}},
			q, false,
		)
		if got := queuedOrganizeHashes(t, q); len(got) != 0 {
			t.Errorf("a torrent that is still downloading must not be organized, got %v", got)
		}
	})

	t.Run("batch is enqueued once when any sibling is unorganized", func(t *testing.T) {
		const hash = "4444444444444444444444444444444444444444"
		q := newQueue(t)
		reconcileLibrary(
			[]torrents.TorrentInfo{{Hash: hash, Completed: true}},
			[]files.EpisodeStruct{
				{EpisodeNumber: 1, EpisodeHash: hash, IsBatch: true, LibraryPaths: []string{"/lib/a.mkv"}},
				{EpisodeNumber: 2, EpisodeHash: hash, IsBatch: true},
			},
			q, false,
		)
		if got := queuedOrganizeHashes(t, q); len(got) != 1 || got[0] != hash {
			t.Errorf("a batch with one unorganized sibling should be enqueued exactly once, got %v", got)
		}
	})

	t.Run("orphan torrent with no saved episode is not enqueued", func(t *testing.T) {
		q := newQueue(t)
		reconcileLibrary(
			[]torrents.TorrentInfo{{Hash: "5555555555555555555555555555555555555555", Completed: true}},
			nil,
			q, false,
		)
		if got := queuedOrganizeHashes(t, q); len(got) != 0 {
			t.Errorf("an orphan torrent has nothing to organize, got %v", got)
		}
	})

	t.Run("repeated passes do not pile up duplicate jobs", func(t *testing.T) {
		const hash = "6666666666666666666666666666666666666666"
		downloaded := []torrents.TorrentInfo{{Hash: hash, Completed: true}}
		saved := []files.EpisodeStruct{{EpisodeNumber: 1, EpisodeHash: hash}}

		q := newQueue(t)
		reconcileLibrary(downloaded, saved, q, false)
		reconcileLibrary(downloaded, saved, q, false)
		reconcileLibrary(downloaded, saved, q, false)

		if got := queuedOrganizeHashes(t, q); len(got) != 1 {
			t.Errorf("reconciliation runs every pass; enqueue must dedupe, got %v", got)
		}
	})
}

// TestClearLibraryPathsAfterRootSwap covers the documented exception to decisions/029: the
// records are cleared when the WHOLE download root was swapped, so the library is rebuilt at
// the configured path instead of staying empty forever with the records claiming otherwise.
func TestClearLibraryPathsAfterRootSwap(t *testing.T) {
	t.Run("organized records are cleared and become reconcilable again", func(t *testing.T) {
		const hash = "7777777777777777777777777777777777777777"
		gone := filepath.Join(t.TempDir(), "moved-away", "Anime", "E01.mkv")
		fm := &orchestrationFM{
			saved: []files.EpisodeStruct{
				{EpisodeNumber: 1, EpisodeHash: hash, LibraryPaths: []string{gone}},
			},
		}

		if cleared := clearLibraryPathsAfterRootSwap(fm, t.TempDir(), nil); cleared != 1 {
			t.Errorf("cleared = %d, want 1: library_missing tells the user how many will be redownloaded", cleared)
		}

		if len(fm.upserted) != 1 {
			t.Fatalf("expected one write-back, got %d", len(fm.upserted))
		}
		if paths := fm.saved[0].LibraryPaths; len(paths) != 0 {
			t.Errorf("LibraryPaths = %v, want empty so reconciliation picks the episode up again", paths)
		}

		q := NewJobQueue(&orchestrationFM{}, filepath.Join(t.TempDir(), "jobs.json"))
		reconcileLibrary([]torrents.TorrentInfo{{Hash: hash, Completed: true}}, fm.saved, q, false)
		if got := queuedOrganizeHashes(t, q); len(got) != 1 || got[0] != hash {
			t.Errorf("a cleared record must be re-enqueued for organizing, got %v", got)
		}
	})

	// The swap is the library's: a record whose files are in another download folder, which
	// didn't move, keeps its paths, or the pass searches it again (decisions/154).
	t.Run("records in another download folder are left alone", func(t *testing.T) {
		library, other := t.TempDir(), t.TempDir()
		inLibrary := filepath.Join(library, "Show", "E01.mkv")
		elsewhere := filepath.Join(other, "Other", "E01.mkv")
		fm := &orchestrationFM{
			saved: []files.EpisodeStruct{
				{AnimeID: 1, EpisodeNumber: 1, EpisodeHash: "1111111111111111111111111111111111111111", LibraryPaths: []string{inLibrary}},
				{AnimeID: 2, EpisodeNumber: 2, EpisodeHash: "2222222222222222222222222222222222222222", LibraryPaths: []string{elsewhere}, TorrentReleased: true},
			},
		}
		configs := directConfig(library)
		configs.DownloadRoots = []files.DownloadRoot{{Name: "library", Path: library}, {Name: "other", Path: other}}

		clearLibraryPathsAfterRootSwap(fm, library, untouchedRoots(configs))

		if paths := fm.saved[0].LibraryPaths; len(paths) != 0 {
			t.Errorf("the library's record kept %v", paths)
		}
		if got := fm.saved[1]; len(got.LibraryPaths) != 1 || !got.TorrentReleased {
			t.Errorf("a record in another download folder was cleared: %+v", got)
		}
	})

	// A download folder may hold the library (validateDownloadRoots only keeps roots apart): the
	// library's records are the swap's all the same.
	t.Run("a download folder holding the library doesn't shield its records", func(t *testing.T) {
		data := t.TempDir()
		library := filepath.Join(data, "anime")
		fm := &orchestrationFM{
			saved: []files.EpisodeStruct{{AnimeID: 1, EpisodeNumber: 1, EpisodeHash: "3333333333333333333333333333333333333333", LibraryPaths: []string{filepath.Join(library, "Show", "E01.mkv")}}},
		}
		configs := directConfig(library)
		configs.DownloadRoots = []files.DownloadRoot{{Name: "data", Path: data}}

		clearLibraryPathsAfterRootSwap(fm, library, untouchedRoots(configs))

		if paths := fm.saved[0].LibraryPaths; len(paths) != 0 {
			t.Errorf("a library record kept %v because a download folder holds the library", paths)
		}
	})

	t.Run("records with nothing organized are left alone", func(t *testing.T) {
		fm := &orchestrationFM{
			saved: []files.EpisodeStruct{{EpisodeNumber: 1, EpisodeHash: "8888888888888888888888888888888888888888"}},
		}

		if cleared := clearLibraryPathsAfterRootSwap(fm, t.TempDir(), nil); cleared != 0 {
			t.Errorf("cleared = %d, want 0", cleared)
		}

		if len(fm.upserted) != 0 {
			t.Errorf("nothing to clear must mean no write to the episodes file, got %v", fm.upserted)
		}
	})
}

// The mock's upsert keys a record by anime and episode and appends what is new, like the real
// FileManager.
func TestOrchestrationFMUpsertMatchesByAnimeAndEpisode(t *testing.T) {
	m := &orchestrationFM{saved: []files.EpisodeStruct{{AnimeID: 1, EpisodeNumber: 1, EpisodeHash: "a"}}}
	if err := m.UpsertEpisodes([]files.EpisodeStruct{{AnimeID: 2, EpisodeNumber: 1, EpisodeHash: "b"}, {AnimeID: 1, EpisodeNumber: 1, EpisodeHash: "c"}}); err != nil {
		t.Fatal(err)
	}
	if len(m.saved) != 2 || m.saved[0].EpisodeHash != "c" || m.saved[1].AnimeID != 2 {
		t.Errorf("after the upsert: %+v; want anime 1's record updated and anime 2's appended", m.saved)
	}
}
