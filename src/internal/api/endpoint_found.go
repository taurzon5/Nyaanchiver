package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// Found files (decisions/215): video files already on disk, in any folder the user scans, matched
// to the Nyaa torrent each came from and adopted there: recorded and seeded, never moved. The
// matching runs on the search queue's worker; these endpoints list it and fix it by hand.

// FoundFilesResponse is GET /api/v1/found-files.
type FoundFilesResponse struct {
	Files []files.FoundFile      `json:"files"`
	Scan  daemon.FoundScanStatus `json:"scan"`
}

// FoundScanRequest is the body of POST /api/v1/found-files/scan.
type FoundScanRequest struct {
	Folder string `json:"folder"`
}

// FoundAnimeRequest is the body of POST /api/v1/found-files/{id}/anime.
type FoundAnimeRequest struct {
	AnimeID int `json:"anime_id"`
	// SameFolder gives the anime to every file of the folder that isn't adopted too.
	SameFolder bool `json:"same_folder"`
}

// FoundTorrentRequest is the body of POST /api/v1/found-files/{id}/torrent: a Nyaa id or a
// /view/<id> address.
type FoundTorrentRequest struct {
	Nyaa string `json:"nyaa"`
}

func foundStoreOr503(w http.ResponseWriter) *files.FoundStore {
	s := daemon.FoundFiles()
	if s == nil {
		JSONError(w, http.StatusServiceUnavailable, "FOUND_FILES_UNAVAILABLE", "The found files store is not available")
	}
	return s
}

// writeFoundError answers a found-files action's error.
func writeFoundError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, files.ErrFoundFileNotFound):
		JSONError(w, http.StatusNotFound, "FOUND_FILE_NOT_FOUND", "No found file with that id")
	case errors.Is(err, daemon.ErrFoundAnimeUnknown):
		JSONError(w, http.StatusNotFound, "ANIME_NOT_FOUND", err.Error())
	case errors.Is(err, daemon.ErrFoundScanRunning):
		JSONError(w, http.StatusConflict, "SCAN_RUNNING", err.Error())
	case errors.Is(err, daemon.ErrFoundUnavailable):
		JSONError(w, http.StatusServiceUnavailable, "FOUND_FILES_UNAVAILABLE", err.Error())
	default:
		JSONError(w, http.StatusBadRequest, "FOUND_FILE_ACTION_FAILED", err.Error())
	}
}

func handleFoundFiles(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET is allowed")
			return
		}
		s := foundStoreOr503(w)
		if s == nil {
			return
		}
		list, err := s.All()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		if list == nil {
			list = []files.FoundFile{}
		}
		JSONSuccess(w, http.StatusOK, FoundFilesResponse{Files: list, Scan: daemon.FoundScanState()})
	}
}

// handleFoundScan starts a scan of a folder; it runs in the background (GET shows its state).
func handleFoundScan(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if foundStoreOr503(w) == nil {
			return
		}
		var req FoundScanRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Folder) == "" {
			JSONError(w, http.StatusBadRequest, "INVALID_REQUEST", "A folder is required")
			return
		}
		if err := daemon.StartFoundScan(server.FileManager, server.Torrents, server.State.Shoko(), strings.TrimSpace(req.Folder)); err != nil {
			writeFoundError(w, err)
			return
		}
		JSONSuccess(w, http.StatusAccepted, daemon.FoundScanState())
	}
}

func handleFoundAnime(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if foundStoreOr503(w) == nil {
			return
		}
		var req FoundAnimeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AnimeID <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_ID", "A positive anime_id is required")
			return
		}
		f, err := daemon.SetFoundAnime(r.PathValue("id"), req.AnimeID, req.SameFolder)
		if err != nil {
			writeFoundError(w, err)
			return
		}
		JSONSuccess(w, http.StatusOK, f)
	}
}

// parseNyaaRef reads a Nyaa id or a /view/<id> address.
func parseNyaaRef(s string) int {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return n
	}
	return nyaa.ParseNyaaID(s)
}

func handleFoundTorrent(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if foundStoreOr503(w) == nil {
			return
		}
		var req FoundTorrentRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			JSONError(w, http.StatusBadRequest, "INVALID_REQUEST", "Invalid body")
			return
		}
		id := parseNyaaRef(req.Nyaa)
		if id <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_NYAA_ID", "Give a Nyaa id or a nyaa.si/view/<id> address")
			return
		}
		f, err := daemon.SetFoundTorrent(r.PathValue("id"), id)
		if err != nil {
			writeFoundError(w, err)
			return
		}
		JSONSuccess(w, http.StatusOK, f)
	}
}

func handleFoundRetry(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if foundStoreOr503(w) == nil {
			return
		}
		f, err := daemon.RetryFound(r.PathValue("id"))
		if err != nil {
			writeFoundError(w, err)
			return
		}
		JSONSuccess(w, http.StatusOK, f)
	}
}

// handleFoundForget drops an entry from the list. The file on disk is never touched, and an adopted
// one stays adopted (its torrent and records are the app's like any other).
func handleFoundForget(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only DELETE is allowed")
			return
		}
		s := foundStoreOr503(w)
		if s == nil {
			return
		}
		if err := s.Forget(r.PathValue("id")); err != nil {
			writeFoundError(w, err)
			return
		}
		JSONSuccess(w, http.StatusOK, map[string]bool{"forgotten": true})
	}
}
