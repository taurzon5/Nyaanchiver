package api

import (
	"bytes"
	"github.com/taurzon5/Nyaanchiver/src/internal/diagnostics"
	"net/http"
	"strconv"
	"time"
)

// handleDiagnostics builds the bug report bundle the report screen previews and downloads. Nothing
// is sent anywhere: the user attaches the file by hand (decisions/102).
func handleDiagnostics(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed")
			return
		}
		if server.DataDir == "" {
			JSONError(w, http.StatusInternalServerError, "DATA_DIR_UNKNOWN", "Data directory not available")
			return
		}

		q := r.URL.Query()
		report := diagnostics.Build(server.DataDir, diagnostics.Options{
			// Titles stay in unless explicitly turned off: the checkbox is checked by default.
			Titles:  q.Get("titles") != "false",
			Error:   q.Get("error"),
			Context: q.Get("context"),
			AnimeID: q.Get("anime"),
		})
		JSONSuccess(w, http.StatusOK, report)
	}
}

// handleDiagnosticsCrash marks the pending crash as handled (reported, downloaded or dismissed):
// it moves to the crashes/ history. Idempotent — a second tab may have handled it already.
func handleDiagnosticsCrash(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only DELETE method is allowed")
			return
		}
		if server.DataDir != "" {
			if err := diagnostics.ArchivePendingCrash(server.DataDir); err != nil {
				JSONInternalError(w, err)
				return
			}
		}
		JSONSuccess(w, http.StatusOK, nil)
	}
}

// handleLogsExport sends the log export as a zip download (decisions/222): every log, redacted, to
// hand over when looking for a bug. ?titles=false hides anime titles (and leaves the free-text logs
// out); ?since=24h keeps only what was logged in that time. Like the report it reads files only.
func handleLogsExport(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed")
			return
		}
		if server.DataDir == "" {
			JSONError(w, http.StatusInternalServerError, "DATA_DIR_UNKNOWN", "Data directory not available")
			return
		}
		q := r.URL.Query()
		opts := diagnostics.ExportOptions{Titles: q.Get("titles") != "false", Journal: true}
		if s := q.Get("since"); s != "" {
			since, err := diagnostics.ParseSince(s)
			if err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_PARAMETER", err.Error())
				return
			}
			opts.Since = since
		}
		// Built in memory first: a failure halfway can still answer as an error, not a broken zip.
		var buf bytes.Buffer
		if err := diagnostics.ExportLogs(server.DataDir, opts, &buf); err != nil {
			JSONInternalError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+diagnostics.ExportFileName(time.Now())+`"`)
		w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(buf.Bytes())
	}
}
