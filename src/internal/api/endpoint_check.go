package api

import (
	"context"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"net/http"
)

func handleCheck(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed")
			return
		}

		server.startCheck()

		logger.Logger.Info().Msg("Manual check triggered via API")

		JSONSuccess(w, http.StatusOK, map[string]string{
			"message": "Verification started",
		})
	}
}

// startCheck runs a verification pass in the background, as POST /check does.
func (server *Server) startCheck() {
	// Execute verification in separate goroutine
	server.checks.Add(1)
	go func() {
		defer server.checks.Done()

		// A check already running when this one began sets the status when it ends.
		otherCheckRunning := server.State.GetStatus() == daemon.StatusChecking

		// Set status to checking before starting verification
		server.State.SetStatus(daemon.StatusChecking)

		ctx := context.Background()
		daemon.AnimeVerification(ctx, server.FileManager, server.State, server.JobQueue, server.Torrents, server.Librarian)
		daemon.BookVerification(ctx, server.FileManager, server.Torrents)

		if otherCheckRunning {
			return
		}
		// The loop as it is now, not the status the check began with: a Stop during the check left
		// no loop, and writing "running" back made Start answer "already running" with nothing to
		// run the checks until a restart.
		server.State.SetStatus(server.idleStatus())
	}()
}

// idleStatus is the status with no check running: running while the loop is started, stopped
// otherwise.
func (server *Server) idleStatus() daemon.Status {
	if server.loopStarted() {
		return daemon.StatusRunning
	}
	return daemon.StatusStopped
}

// loopStarted is whether the verification loop runs, whatever the status says while a check runs.
func (server *Server) loopStarted() bool {
	server.mu.Lock()
	defer server.mu.Unlock()
	return server.currentLoopControl != nil
}
