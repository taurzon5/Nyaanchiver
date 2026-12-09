package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/taurzon5/Nyaanchiver/src/internal/diagnostics"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

type LogsResponse struct {
	Lines []string `json:"lines"`
}

func handleLogs(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed")
			return
		}

		// Get number of lines from query parameter (default: 1000, max: 10000)
		lines := 1000
		if linesParam := r.URL.Query().Get("lines"); linesParam != "" {
			var err error
			lines, err = parseInt(linesParam)
			if err != nil || lines < 1 {
				JSONError(w, http.StatusBadRequest, "INVALID_PARAMETER", "Invalid lines parameter")
				return
			}
			if lines > 10000 {
				lines = 10000
			}
		}

		logFilePath, ok := daemonLogPath(w)
		if !ok {
			return
		}

		// One of the older, rotated files (or daemon.log by name): the log viewer's file picker.
		if name := r.URL.Query().Get("file"); name != "" {
			resultLines, err := diagnostics.TailDaemonLogFile(filepath.Dir(logFilePath), name, lines)
			switch {
			case errors.Is(err, diagnostics.ErrUnknownLogFile):
				JSONError(w, http.StatusNotFound, "LOG_FILE_NOT_FOUND", "No log file named "+strconv.Quote(name))
			case err != nil:
				JSONError(w, http.StatusInternalServerError, "LOG_FILE_READ_ERROR", "Failed to read the log file")
			default:
				JSONSuccess(w, http.StatusOK, LogsResponse{Lines: resultLines})
			}
			return
		}

		// Read log file
		file, err := os.Open(logFilePath)
		if err != nil {
			JSONError(w, http.StatusInternalServerError, "LOG_FILE_READ_ERROR", "Failed to read log file")
			return
		}
		defer file.Close()

		resultLines, _, err := logger.TailLines(file, lines)
		if err != nil {
			JSONError(w, http.StatusInternalServerError, "LOG_FILE_SCAN_ERROR", "Failed to scan log file")
			return
		}

		response := LogsResponse{
			Lines: resultLines,
		}

		JSONSuccess(w, http.StatusOK, response)
	}
}

// handleLogFiles lists the daemon's log files for the log viewer: daemon.log, then the rotated
// ones, newest first.
func handleLogFiles(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed")
			return
		}
		logFilePath, ok := daemonLogPath(w)
		if !ok {
			return
		}
		files := diagnostics.DaemonLogFiles(filepath.Dir(logFilePath))
		if files == nil {
			files = []diagnostics.LogFile{}
		}
		JSONSuccess(w, http.StatusOK, files)
	}
}

// daemonLogPath is daemon.log's path: the logger's, else where it would be. false: answered 500.
func daemonLogPath(w http.ResponseWriter) (string, bool) {
	if path := logger.GetLogFilePath(); path != "" {
		return path, true
	}
	path, err := logger.GetExpectedLogFilePath()
	if err != nil {
		JSONError(w, http.StatusInternalServerError, "LOG_FILE_NOT_FOUND", "Log file path not available")
		return "", false
	}
	return path, true
}

// Helper function to parse integer from string
func parseInt(s string) (int, error) {
	return strconv.Atoi(s)
}
