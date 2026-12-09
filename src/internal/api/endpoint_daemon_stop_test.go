package api

import (
	"encoding/json"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHandleDaemonStop(t *testing.T) {
	state := daemon.NewState()
	mockFM := &mockFileManager{configs: &files.Config{CheckInterval: 10}}
	server := &Server{
		State:       state,
		FileManager: mockFM,
		StartLoopFunc: func(p daemon.StartLoopPayload) *daemon.LoopControl {
			p.State.SetStatus(daemon.StatusRunning)
			return &daemon.LoopControl{UpdateInterval: func(time.Duration) {}, Cancel: func() {}}
		},
	}

	handler := handleDaemonStop(server)

	// The started loop is what Stop stops, whatever the status says.
	t.Run("POST stops the started loop", func(t *testing.T) {
		if err := server.StartDaemonLoop(); err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodPost, "/api/v1/daemon/stop", nil)
		w := httptest.NewRecorder()

		handler(w, req)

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
		if server.loopStarted() || state.GetStatus() != daemon.StatusStopped {
			t.Errorf("after Stop: loop started %v, status %q; want no loop and stopped", server.loopStarted(), state.GetStatus())
		}
	})

	t.Run("POST returns 400 when already stopped", func(t *testing.T) {
		state.SetStatus(daemon.StatusStopped)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/daemon/stop", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("Expected status code %d, got %d", http.StatusBadRequest, w.Code)
		}

		var response SuccessResponse
		if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
			t.Fatalf("Failed to decode response: %v", err)
		}

		if response.Success {
			t.Error("Expected success=false")
		}

		if response.Error == nil || response.Error.Code != "ALREADY_STOPPED" {
			t.Errorf("Expected error code 'ALREADY_STOPPED', got %v", response.Error)
		}
	})

	t.Run("Non-POST method returns 405", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/daemon/stop", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("Expected status code %d, got %d", http.StatusMethodNotAllowed, w.Code)
		}
	})
}
