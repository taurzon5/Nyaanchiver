package api

import (
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"net/http"
)

func handleDaemonStart(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed")
			return
		}

		// The loop, not the status: a manual check with the loop stopped reads "checking", and nothing
		// would run the checks after it (decisions/274).
		if server.loopStarted() {
			JSONError(w, http.StatusBadRequest, "ALREADY_RUNNING", "Daemon is already running")
			return
		}

		if err := server.StartDaemonLoop(); err != nil {
			logger.Logger.Error().Err(err).Msg("Failed to start daemon loop")
			JSONInternalError(w, err)
			return
		}

		JSONSuccess(w, http.StatusOK, map[string]string{
			"message": "Daemon started",
		})
	}
}
