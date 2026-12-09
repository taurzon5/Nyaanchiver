package api

import (
	"encoding/json"
	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// waitForChecks blocks until every manual-check goroutine started through handleCheck has
// returned. It is declared here, not in server.go, because only the tests need it: the
// endpoint's whole contract is that it answers before the verification finishes.
//
// Every test that POSTs to /check must call this before returning. See Server.checks.
func (s *Server) waitForChecks() { s.checks.Wait() }

func TestHandleCheck(t *testing.T) {
	// handleCheck runs a REAL AnimeVerification in the background: without these two guards it
	// resolves "testuser" against the live AniList API and lets files.Librarian probe (and
	// create) the configured paths on the developer's actual disk.
	defer anilist.MockAniListDo(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"data":{"Page":{"mediaList":[]}}}`)),
		}, nil
	})()

	tmp := t.TempDir()
	state := daemon.NewState()
	state.SetStatus(daemon.StatusStopped)
	mockFM := &mockFileManager{configs: &files.Config{
		AnilistUsernames:      []string{"testuser"},
		CompletedAnimePath:    filepath.Join(tmp, "completed"),
		CheckInterval:         10,
		MaxEpisodesPerAnime:   12,
		EpisodeRetryLimit:     5,
		DownloadStatuses:      []string{"CURRENT"},
		DownloadMediaStatuses: []string{"RELEASING"},
	}}
	server := &Server{
		State:       state,
		FileManager: mockFM,
		Torrents:    torrents.NewFakeBackend(),
		Librarian:   files.NewLibrarian(files.NewOSFileSystem()),
	}

	handler := handleCheck(server)

	t.Run("POST triggers check", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/check", nil)
		w := httptest.NewRecorder()

		handler(w, req)
		// The response is asserted while the verification is still in flight — that is the
		// point of the endpoint. Waiting is deferred so the goroutine cannot outlive the
		// test even when an assertion below calls t.Fatal.
		defer server.waitForChecks()

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}

		var response SuccessResponse
		if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
			t.Fatalf("Failed to decode response: %v", err)
		}

		if !response.Success {
			t.Error("Expected success=true")
		}

		data, ok := response.Data.(map[string]interface{})
		if !ok {
			t.Fatal("Expected data to be an object")
		}

		if message, ok := data["message"].(string); !ok || message != "Verification started" {
			t.Errorf("Expected message 'Verification started', got %v", data["message"])
		}
	})

	t.Run("Non-POST method returns 405", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/check", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("Expected status code %d, got %d", http.StatusMethodNotAllowed, w.Code)
		}
	})

	// A rejected request must not have started anything in the background.
	server.waitForChecks()
}

// Stop pressed during a manual check: the check must not write "running" back over the stopped
// loop, or Start answers "already running" and no check runs until a restart.
func TestManualCheck_StopDuringTheCheckLeavesTheDaemonStartable(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	restoreAniList := anilist.MockAniListDo(func(_ *http.Request) (*http.Response, error) {
		once.Do(func() { close(entered) })
		<-release
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"data":{"Page":{"mediaList":[]}}}`)),
		}, nil
	})
	defer restoreAniList()

	tmp := t.TempDir()
	state := daemon.NewState()
	server := &Server{
		State: state,
		FileManager: &mockFileManager{configs: &files.Config{
			AnilistUsernames:      []string{"testuser"},
			CompletedAnimePath:    filepath.Join(tmp, "completed"),
			CheckInterval:         10,
			DownloadStatuses:      []string{"CURRENT"},
			DownloadMediaStatuses: []string{"RELEASING"},
		}},
		Torrents:  torrents.NewFakeBackend(),
		Librarian: files.NewLibrarian(files.NewOSFileSystem()),
		StartLoopFunc: func(p daemon.StartLoopPayload) *daemon.LoopControl {
			p.State.SetStatus(daemon.StatusRunning)
			return &daemon.LoopControl{UpdateInterval: func(time.Duration) {}, Cancel: func() {}}
		},
	}
	if err := server.StartDaemonLoop(); err != nil {
		t.Fatal(err)
	}

	server.startCheck()
	<-entered
	server.StopDaemonLoop()
	close(release)
	server.waitForChecks()

	if got := state.GetStatus(); got != daemon.StatusStopped {
		t.Fatalf("status after the check = %q, want stopped: the loop was stopped during the check", got)
	}
	w := httptest.NewRecorder()
	handleDaemonStart(server)(w, httptest.NewRequest(http.MethodPost, "/api/v1/daemon/start", nil))
	if w.Code != http.StatusOK {
		t.Errorf("Start after the check = %d %s, want 200", w.Code, w.Body.String())
	}
}

// Start pressed during a manual check with the loop stopped starts the loop instead of answering
// "already running": the status says checking, but nothing would run the checks after this one.
func TestManualCheck_StartDuringTheCheckStartsTheStoppedLoop(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	restoreAniList := anilist.MockAniListDo(func(_ *http.Request) (*http.Response, error) {
		once.Do(func() { close(entered) })
		<-release
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"data":{"Page":{"mediaList":[]}}}`)),
		}, nil
	})
	defer restoreAniList()

	tmp := t.TempDir()
	state := daemon.NewState()
	state.SetStatus(daemon.StatusStopped)
	loopsStarted := 0
	server := &Server{
		State: state,
		FileManager: &mockFileManager{configs: &files.Config{
			AnilistUsernames:      []string{"testuser"},
			CompletedAnimePath:    filepath.Join(tmp, "completed"),
			CheckInterval:         10,
			DownloadStatuses:      []string{"CURRENT"},
			DownloadMediaStatuses: []string{"RELEASING"},
		}},
		Torrents:  torrents.NewFakeBackend(),
		Librarian: files.NewLibrarian(files.NewOSFileSystem()),
		StartLoopFunc: func(p daemon.StartLoopPayload) *daemon.LoopControl {
			loopsStarted++
			return &daemon.LoopControl{UpdateInterval: func(time.Duration) {}, Cancel: func() {}}
		},
	}

	server.startCheck()
	<-entered
	w := httptest.NewRecorder()
	handleDaemonStart(server)(w, httptest.NewRequest(http.MethodPost, "/api/v1/daemon/start", nil))
	close(release)
	server.waitForChecks()

	if w.Code != http.StatusOK || loopsStarted != 1 {
		t.Fatalf("Start during the check = %d %s, %d loops started; want 200 and the loop started", w.Code, w.Body.String(), loopsStarted)
	}
	if got := state.GetStatus(); got != daemon.StatusRunning {
		t.Errorf("status after the check = %q, want running: the loop was started during the check", got)
	}
	w = httptest.NewRecorder()
	handleDaemonStart(server)(w, httptest.NewRequest(http.MethodPost, "/api/v1/daemon/start", nil))
	if w.Code != http.StatusBadRequest || loopsStarted != 1 {
		t.Errorf("a second Start = %d, %d loops started; want 400 ALREADY_RUNNING and no second loop", w.Code, loopsStarted)
	}
}

// Stop pressed during a manual check with the loop stopped answers that the loop is already
// stopped and the check finishes on its own, instead of "Daemon stopped": nothing stops the check.
func TestManualCheck_StopDuringTheCheckWithTheLoopStoppedSaysSo(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	restoreAniList := anilist.MockAniListDo(func(_ *http.Request) (*http.Response, error) {
		once.Do(func() { close(entered) })
		<-release
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"data":{"Page":{"mediaList":[]}}}`)),
		}, nil
	})
	defer restoreAniList()

	tmp := t.TempDir()
	state := daemon.NewState()
	state.SetStatus(daemon.StatusStopped)
	server := &Server{
		State: state,
		FileManager: &mockFileManager{configs: &files.Config{
			AnilistUsernames:      []string{"testuser"},
			CompletedAnimePath:    filepath.Join(tmp, "completed"),
			CheckInterval:         10,
			DownloadStatuses:      []string{"CURRENT"},
			DownloadMediaStatuses: []string{"RELEASING"},
		}},
		Torrents:  torrents.NewFakeBackend(),
		Librarian: files.NewLibrarian(files.NewOSFileSystem()),
	}

	server.startCheck()
	<-entered
	w := httptest.NewRecorder()
	handleDaemonStop(server)(w, httptest.NewRequest(http.MethodPost, "/api/v1/daemon/stop", nil))
	close(release)
	server.waitForChecks()

	var response SuccessResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode the answer: %v", err)
	}
	if w.Code != http.StatusBadRequest || response.Error == nil || response.Error.Code != "ALREADY_STOPPED" {
		t.Fatalf("Stop during the check = %d %+v, want 400 ALREADY_STOPPED", w.Code, response)
	}
	if !strings.Contains(response.Error.Message, "check finishes on its own") {
		t.Errorf("message = %q, want it to say the running check finishes on its own", response.Error.Message)
	}
	if got := state.GetStatus(); got != daemon.StatusStopped {
		t.Errorf("status after the check = %q, want stopped", got)
	}
}
