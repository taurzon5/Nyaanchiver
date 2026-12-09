package api

import (
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"net/http"
)

func handleDaemonStop(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed")
			return
		}

		// The loop, not the status, as Start does: a manual check with the loop stopped reads
		// "checking", there is no loop to stop, and the check is not stopped either (decisions/274).
		if !server.loopStarted() {
			message := "Daemon is already stopped"
			if server.State.GetStatus() == daemon.StatusChecking {
				message = "The loop is already stopped; the running check finishes on its own"
			}
			JSONError(w, http.StatusBadRequest, "ALREADY_STOPPED", message)
			return
		}

		server.StopDaemonLoop()

		logger.Logger.Info().Msg("Daemon stop requested via API")

		JSONSuccess(w, http.StatusOK, map[string]string{
			"message": "Daemon stopped",
		})
	}
}
