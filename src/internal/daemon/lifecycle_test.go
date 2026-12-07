package daemon

import (
	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"

	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// lifecycleFM is a FileManagerInterface stub for the session-lifecycle / config-gate tests.
// It records whether the pass got past the gate (LoadSavedEpisodes is the first thing the
// pass does after the gate).
type lifecycleFM struct {
	mockFileManagerForEpisodes

	configs *files.Config
	saved   []files.EpisodeStruct

	mu               sync.Mutex
	loadedSaved      bool
	loadedSavedCount int
}

func (m *lifecycleFM) LoadConfigs() (*files.Config, error) { return m.configs, nil }

func (m *lifecycleFM) LoadSavedEpisodes() ([]files.EpisodeStruct, error) {
	m.mu.Lock()
	m.loadedSaved = true
	m.loadedSavedCount++
	m.mu.Unlock()
	return m.saved, nil
}

func (m *lifecycleFM) passRan() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadedSaved
}

// webhookSpy is an httptest server that captures the bodies of the webhooks fired at it.
type webhookSpy struct {
	server *httptest.Server
	mu     sync.Mutex
	bodies []string
	got    chan struct{}
}

func newWebhookSpy(t *testing.T) *webhookSpy {
	t.Helper()
	spy := &webhookSpy{got: make(chan struct{}, 8)}
	spy.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		spy.mu.Lock()
		spy.bodies = append(spy.bodies, string(body))
		spy.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		select {
		case spy.got <- struct{}{}:
		default:
		}
	}))
	t.Cleanup(spy.server.Close)
	return spy
}

// waitForCall waits for one webhook delivery (Notify fires in a goroutine).
func (s *webhookSpy) waitForCall(t *testing.T) string {
	t.Helper()
	select {
	case <-s.got:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the webhook to be fired")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bodies[len(s.bodies)-1]
}

func (s *webhookSpy) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.bodies)
}

// configWithFailedWebhook returns a config with a single webhook subscribed to
// download_failed, echoing the interpolated variables into the request body.
func configWithFailedWebhook(url string) *files.Config {
	return &files.Config{
		Notifications: files.NotificationsConfig{
			Webhooks: []files.WebhookPreset{{
				Name:   "spy",
				URL:    url,
				Method: http.MethodPost,
				Body:   `{"anime":"{{anime_name}}","episode":"{{episode}}","reason":"{{reason}}"}`,
				Events: []string{"download_failed"},
			}},
		},
	}
}

// P3.1 — a torrent stopped with an error must fire download_failed AND leave the session,
// so the next verification pass sees the episode as missing and re-adds the magnet.
func TestHandleTorrentFailure_NotifiesAndRemovesFromSession(t *testing.T) {
	const hash = "0123456789abcdef0123456789abcdef01234567"

	spy := newWebhookSpy(t)
	fm := &lifecycleFM{
		configs: configWithFailedWebhook(spy.server.URL),
		saved: []files.EpisodeStruct{
			{EpisodeHash: hash, AnimeName: "My Anime", EpisodeNumber: 7},
		},
	}

	backend := torrents.NewFakeBackend()
	if _, err := backend.Add("magnet:?xt=urn:btih:" + hash); err != nil {
		t.Fatalf("Add: %v", err)
	}
	// Wire the production callback exactly as cmd/daemon/main.go does.
	backend.SetCallbacks(nil, func(h string, err error) {
		HandleTorrentFailure(h, err, backend, fm)
	})

	backend.FailTorrent(hash, errors.New("no peers left"))

	body := spy.waitForCall(t)
	if !strings.Contains(body, `"anime":"My Anime"`) {
		t.Errorf("webhook body should carry the anime name from the saved record, got %s", body)
	}
	if !strings.Contains(body, `"episode":"7"`) {
		t.Errorf("webhook body should carry the episode number from the saved record, got %s", body)
	}
	if !strings.Contains(body, "no peers left") {
		t.Errorf("webhook body should carry the failure reason, got %s", body)
	}

	if _, ok := backend.Get(hash); ok {
		t.Error("failed torrent must be removed from the session so the loop re-adds it next pass")
	}
	// episodeInTorrents is what the loop uses to decide "already downloaded".
	if episodeInTorrents(hash, buildTorrentsHashSet(backend.List())) {
		t.Error("episodeInTorrents must be false after a failure, otherwise the episode is never retried")
	}
}

// A failure for a hash with no saved episode still fires the webhook (with empty name) and
// still drops the torrent — the orphan must not linger in the session either.
func TestHandleTorrentFailure_NoSavedEpisode(t *testing.T) {
	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	spy := newWebhookSpy(t)
	fm := &lifecycleFM{configs: configWithFailedWebhook(spy.server.URL)}

	backend := torrents.NewFakeBackend()
	if _, err := backend.Add("magnet:?xt=urn:btih:" + hash); err != nil {
		t.Fatalf("Add: %v", err)
	}

	HandleTorrentFailure(hash, errors.New("boom"), backend, fm)

	spy.waitForCall(t)
	if _, ok := backend.Get(hash); ok {
		t.Error("orphan failed torrent should still be removed from the session")
	}
}

// A failure with progress already made keeps the bytes: the next pass's re-add of the same hash
// resumes where it left off, instead of re-downloading a whole pack for a transient error.
func TestHandleTorrentFailure_KeepsPartialData(t *testing.T) {
	const withProgress = "cccccccccccccccccccccccccccccccccccccccc"
	const untouched = "dddddddddddddddddddddddddddddddddddddddd"

	fm := &lifecycleFM{configs: &files.Config{}}
	backend := torrents.NewFakeBackend()
	backend.AddPaused(withProgress, "pack at 90%", 900, 1000, false)
	backend.AddPaused(untouched, "pack with nothing", 0, 1000, false)

	HandleTorrentFailure(withProgress, errors.New("boom"), backend, fm)
	HandleTorrentFailure(untouched, errors.New("boom"), backend, fm)

	if !backend.RemovedKeepData[withProgress] {
		t.Error("a torrent with verified pieces must be removed with keepData=true")
	}
	// Zero pieces: keeping the folder would only leave junk if the retry lands on another infohash.
	if backend.RemovedKeepData[untouched] {
		t.Error("a torrent with no pieces must be removed with keepData=false")
	}
}

// A torrent that errors after it finished (a read error while seeding, say) is not a failed
// download: it stays in qBittorrent, stopped, with its files and every record — an episode's, an
// OP/ED's, a book's. Dropping it lost the OP/ED and book records, and the orphan sweep then deleted
// their files (decisions/247).
func TestHandleTorrentFailure_LeavesAFinishedTorrentAlone(t *testing.T) {
	const (
		episode = "1000000000000000000000000000000000000001"
		oped    = "2000000000000000000000000000000000000002"
		book    = "3000000000000000000000000000000000000003"
	)
	opedStore, _ := withOPEDStores(t)
	if _, err := opedStore.Update(func(st *files.OPEDState) error {
		st.Records = []files.OPEDRecord{{MediaID: 1, Name: "One", Hash: oped}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	downloads := withBookStores(t)
	if err := downloads.Update(func(all map[string]files.BookDownload) error {
		all[book] = files.BookDownload{Hash: book, MediaID: 30013, Name: "One Piece"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	spy := newWebhookSpy(t)
	fm := &lifecycleFM{
		configs: configWithFailedWebhook(spy.server.URL),
		saved:   []files.EpisodeStruct{{AnimeID: 3, AnimeName: "Show", EpisodeNumber: 1, EpisodeHash: episode}},
	}
	backend := torrents.NewFakeBackend()
	for _, h := range []string{episode, oped, book} {
		backend.AddCompleted(h, "/library")
		HandleTorrentFailure(h, errors.New("qBittorrent stopped the torrent with an error: read error"), backend, fm)
		if _, ok := backend.Get(h); !ok {
			t.Errorf("%s: a finished torrent was dropped from qBittorrent", h)
		}
		if _, removed := backend.RemovedKeepData[h]; removed {
			t.Errorf("%s: a finished torrent was removed", h)
		}
	}
	if st, _ := opedStore.Load(); len(st.Records) != 1 {
		t.Errorf("the finished OP/ED torrent lost its record: %+v", st.Records)
	}
	if _, ok := bookDownloadByHash(book); !ok {
		t.Error("the finished book torrent lost its record")
	}
	time.Sleep(50 * time.Millisecond)
	if n := spy.callCount(); n != 0 {
		t.Errorf("download_failed fired %d times for finished torrents", n)
	}
}

// A finished placement whose files qBittorrent can't see (a path map that disagrees with the app)
// stops with missing files while the app sees them: qBittorrent no longer calls it complete, and
// the placement's Completed is what says it finished. Dropped, its re-add rechecked to nothing and
// the next drop deleted the intact library file (decisions/247).
func TestHandleTorrentFailure_LeavesAFinishedPlacementAlone(t *testing.T) {
	lib := t.TempDir()
	configs := directConfig(lib)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = lib
	path := placedOnDisk(t, backend, configs, directHash, 1)
	if err := backend.FinalizePlacement(directHash); err != nil {
		t.Fatal(err)
	}
	backend.AddPaused(directHash, "missing files", 0, 0, false)

	HandleTorrentFailure(directHash, torrents.ErrPlacedFileMissing, backend, &lifecycleFM{configs: &files.Config{}})

	if _, ok := backend.Get(directHash); !ok {
		t.Error("the finished torrent was dropped")
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the library file is gone: %v", err)
	}
}

// A re-add of a hash that once finished keeps its placement, Completed included (decisions/136).
// While qBittorrent fetches it again it is trying, not finished: a stall there is dropped like any
// stall (decisions/094), and the files on disk stay for the next re-add.
func TestHandleTorrentFailure_DropsAStalledReAddOfAFinishedHash(t *testing.T) {
	lib := t.TempDir()
	configs := directConfig(lib)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = lib
	path := placedOnDisk(t, backend, configs, directHash, 1)
	if err := backend.FinalizePlacement(directHash); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.Add(directMagnet); err != nil { // downloading again, at zero peers
		t.Fatal(err)
	}

	HandleTorrentFailure(directHash, errors.New("stalled: no peers for 1h0m"), backend, &lifecycleFM{configs: &files.Config{}})

	if keep, removed := backend.RemovedKeepData[directHash]; !removed || !keep {
		t.Errorf("removed = %v, keepData = %v; want the stalled re-add dropped with its data kept", removed, keep)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the library file is gone: %v", err)
	}
}

// A partial download a failure kept is re-added, and the magnet waits for its metadata with zero
// pieces. If that stalls too, the drop keeps the files: before the metadata, zero pieces means
// qBittorrent can't tell, not that nothing is on disk (decisions/024).
func TestHandleTorrentFailure_KeepsAPartialDownloadThroughASecondStall(t *testing.T) {
	lib := t.TempDir()
	configs := directConfig(lib)
	backend := torrents.NewFakeBackend()
	backend.LibraryRoot = lib
	path := placedOnDisk(t, backend, configs, directHash, 1)
	// The re-added magnet, still fetching its metadata: no piece count yet.
	backend.AddPaused(directHash, "re-added", 0, 0, false)

	HandleTorrentFailure(directHash, errors.New("stalled: no peers for 1h0m"), backend, &lifecycleFM{configs: &files.Config{}})

	if keep, removed := backend.RemovedKeepData[directHash]; !removed || !keep {
		t.Errorf("removed = %v, keepData = %v; want a removal that keeps the data", removed, keep)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the partial download kept by the first drop is gone: %v", err)
	}
	if _, ok := backend.Placement(directHash); !ok {
		t.Error("the placement went with it; a re-add couldn't resume")
	}
}

// Without a webhook subscribed to download_failed nothing is fired, but the torrent is
// still dropped from the session (the retry path must not depend on notifications).
func TestHandleTorrentFailure_NoWebhookStillRemoves(t *testing.T) {
	const hash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	spy := newWebhookSpy(t)
	fm := &lifecycleFM{configs: &files.Config{}} // no webhooks at all

	backend := torrents.NewFakeBackend()
	if _, err := backend.Add("magnet:?xt=urn:btih:" + hash); err != nil {
		t.Fatalf("Add: %v", err)
	}

	HandleTorrentFailure(hash, errors.New("boom"), backend, fm)

	if _, ok := backend.Get(hash); ok {
		t.Error("failed torrent should be removed even with no webhook configured")
	}
	if spy.callCount() != 0 {
		t.Error("no webhook is configured; nothing should have been fired")
	}
}

// mockEmptyAniList makes searchAnilist succeed with an empty media list, so a pass that gets
// past the gate completes without touching the network.
func mockEmptyAniList(t *testing.T) {
	t.Helper()
	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(`{"data":{"Page":{"mediaList":[]}}}`)),
			Header:     make(http.Header),
		}, nil
	})
	t.Cleanup(restore)
}

// P3.3 — valid (same-volume) paths keep the pass running.
func TestAnimeVerification_ValidPathsRunPass(t *testing.T) {
	mockEmptyAniList(t)

	base := t.TempDir()
	fm := &lifecycleFM{configs: &files.Config{
		AnilistUsernames:   []string{"tester"},
		CompletedAnimePath: base + "/library",
		CheckInterval:      10,
	}}
	state := NewState()
	librarian := files.NewLibrarian(files.NewOSFileSystem())

	AnimeVerification(context.Background(), fm, state, nil, torrents.NewFakeBackend(), librarian)

	if err := state.GetLastCheckError(); err != nil {
		t.Fatalf("expected no LastCheckError for same-volume paths, got %v", err)
	}
	if !fm.passRan() {
		t.Error("verification should have run the pass with valid paths")
	}
	// The probe must not leave its scratch files behind in the library.
	if _, err := os.Stat(fm.configs.CompletedAnimePath + "/.aad_link_probe"); err == nil {
		t.Error("probe file leaked into the completed anime path")
	}
}

// The probe gate sits after the emptiness gate: an incomplete config still reports the
// "missing required configuration" error, not a probe error.
func TestAnimeVerification_IncompleteConfigStillReportsMissingConfig(t *testing.T) {
	fm := &lifecycleFM{configs: &files.Config{AnilistUsernames: []string{"tester"}}}
	state := NewState()

	AnimeVerification(context.Background(), fm, state, nil, torrents.NewFakeBackend(), files.NewLibrarian(files.NewOSFileSystem()))

	// Asserted by CAUSE, not by the message text: the message is what the user reads and is
	// free to change, while the code is what the frontend switches on (see passerror.go).
	if err := state.GetLastCheckError(); err == nil {
		t.Fatal("expected the missing-configuration error, got nil")
	}
	if got := state.GetLastCheckErrorCode(); got != PassErrSetup {
		t.Fatalf("pass error code = %q, want %q", got, PassErrSetup)
	}
	if fm.passRan() {
		t.Error("verification must not run the pass with an incomplete config")
	}
}
