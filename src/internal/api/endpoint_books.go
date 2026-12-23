package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// The books endpoints (the books spec, build step 3): followed titles, AniList MANGA media, kept
// apart from the anime ones (decisions/229). CLI `books …`.

// BookSearchResult is one title of a books search: the AniList media and whether it is followed.
type BookSearchResult struct {
	anilist.BookMedia
	Kind string `json:"kind"`
	// Source is the site that has it: "anilist" or "kitsu" (its id is then the app's own).
	Source   string `json:"source"`
	Followed bool   `json:"followed"`
	// FollowedID is the id it is followed under, which can be another source's.
	FollowedID int `json:"followed_id,omitempty"`
}

// handleBooks is /books: GET lists the followed titles and whether books are on; POST follows a title
// by hand (201): {media_id}, an id the search shows (AniList's or a Kitsu title's), or {name, kind} for
// any series (decisions/296). 409 ALREADY_FOLLOWED, 404 NOT_FOUND for an id no title has, 400
// VALIDATION_ERROR for a name with no letter or an unknown kind.
func handleBooks(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			configs, err := server.FileManager.LoadConfigs()
			if err != nil {
				JSONInternalError(w, err)
				return
			}
			status, err := daemon.ListBooks(configs)
			if err != nil {
				writeBookError(w, err)
				return
			}
			JSONSuccess(w, http.StatusOK, status)
		case http.MethodPost:
			var body struct {
				MediaID int    `json:"media_id"`
				Name    string `json:"name"`
				Kind    string `json:"kind"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.MediaID < 0 || (body.MediaID > 0) == (body.Name != "") {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", "The body must be {\"media_id\": <id>} or {\"name\": \"<title>\", \"kind\": \"manga\"|\"light_novel\"}")
				return
			}
			follow := func() (daemon.BookView, error) { return daemon.FollowBook(body.MediaID) }
			if body.Name != "" {
				follow = func() (daemon.BookView, error) { return daemon.FollowBookByName(body.Name, body.Kind) }
			}
			view, err := follow()
			if err != nil {
				writeBookError(w, err)
				return
			}
			logger.Logger.Info().Int("media_id", view.MediaID).Str("title", view.Name).Msg("Book title added by hand")
			JSONSuccess(w, http.StatusCreated, view)
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST methods are allowed")
		}
	}
}

// handleBookSearch is GET /books/search?q=: the manga, one-shots and light novels matching the term on
// AniList and Kitsu, each once. A term shorter than minSearchTermLength returns an empty list without
// asking either; it fails only when neither can be read.
func handleBookSearch(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed")
			return
		}
		term := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(term) < minSearchTermLength {
			JSONSuccess(w, http.StatusOK, []BookSearchResult{})
			return
		}
		results, err := daemon.SearchBookTitles(term)
		if err != nil {
			logger.Logger.Error().Err(err).Str("term", term).Msg("Book search failed")
			JSONInternalError(w, err)
			return
		}
		out := make([]BookSearchResult, 0, len(results))
		for _, f := range results {
			out = append(out, BookSearchResult{BookMedia: f.Media, Kind: f.Media.Kind(), Source: f.Source, Followed: f.Followed != 0, FollowedID: f.Followed})
		}
		JSONSuccess(w, http.StatusOK, out)
	}
}

// handleBookDaily is GET /books/daily: whether the daily scan is on (books_enabled and
// book_daily_scan) and the last scan, each release it judged with its verdict.
func handleBookDaily(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed")
			return
		}
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		view, err := daemon.GetBookScan(configs)
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		JSONSuccess(w, http.StatusOK, view)
	}
}

// handleBookPastScan is /books/past-scan (decisions/292): GET is the running or last past scan
// since the daemon started; POST starts one with the body's optional query, pages, min_seeders and
// max_gb (202, the request with its defaults). 409 PAST_SCAN_RUNNING, BOOKS_OFF, NO_BOOKS_FOLDER;
// 400 VALIDATION_ERROR.
func handleBookPastScan(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			JSONSuccess(w, http.StatusOK, daemon.GetPastScan())
		case http.MethodPost:
			var req daemon.PastScanRequest
			if r.ContentLength != 0 {
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid request body")
					return
				}
			}
			configs, err := server.FileManager.LoadConfigs()
			if err != nil {
				JSONInternalError(w, err)
				return
			}
			started, err := daemon.StartPastScan(configs, server.Torrents, req)
			switch {
			case errors.Is(err, daemon.ErrPastScanRunning):
				JSONError(w, http.StatusConflict, "PAST_SCAN_RUNNING", err.Error())
			case errors.Is(err, daemon.ErrPastScanRequest):
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			case err != nil:
				writeBookError(w, err)
			default:
				JSONSuccess(w, http.StatusAccepted, started)
			}
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST methods are allowed")
		}
	}
}

// handleBookPastScanStop is POST /books/past-scan/stop: stops the running past scan after the
// release it is on. {stopped: false} when none runs.
func handleBookPastScanStop(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed")
			return
		}
		JSONSuccess(w, http.StatusOK, map[string]bool{"stopped": daemon.StopPastScan()})
	}
}

// handleBook is /books/{id}: GET is the followed title, DELETE stops following a title added by
// hand (its downloaded volumes stay). 404 NOT_FOLLOWED for a title not followed.
func handleBook(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := bookID(w, r)
		if !ok {
			return
		}
		switch r.Method {
		case http.MethodGet:
			view, err := daemon.GetBook(server.Torrents, id)
			if err != nil {
				writeBookError(w, err)
				return
			}
			JSONSuccess(w, http.StatusOK, view)
		case http.MethodDelete:
			if err := daemon.UnfollowBook(id); err != nil {
				writeBookError(w, err)
				return
			}
			logger.Logger.Info().Int("media_id", id).Msg("Book title removed")
			JSONSuccess(w, http.StatusOK, map[string]string{"message": "Title removed"})
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and DELETE methods are allowed")
		}
	}
}

// handleBookSettings is /books/{id}/settings: GET is the title (its settings with it), PUT changes
// them, a field left out unchanged: {"auto_download": "on"|"off"|"default", "root": "<books
// folder>"|""}. 400 NOT_A_BOOKS_FOLDER for a root that is no books folder.
func handleBookSettings(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := bookID(w, r)
		if !ok {
			return
		}
		switch r.Method {
		case http.MethodGet:
			view, err := daemon.GetBook(server.Torrents, id)
			if err != nil {
				writeBookError(w, err)
				return
			}
			JSONSuccess(w, http.StatusOK, view)
		case http.MethodPut:
			var body daemon.BookSettings
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", "Invalid JSON body")
				return
			}
			configs, err := server.FileManager.LoadConfigs()
			if err != nil {
				JSONInternalError(w, err)
				return
			}
			view, err := daemon.SetBookSettings(configs, id, body)
			if err != nil {
				writeBookError(w, err)
				return
			}
			JSONSuccess(w, http.StatusOK, view)
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and PUT methods are allowed")
		}
	}
}

func bookID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		JSONError(w, http.StatusBadRequest, "INVALID_ID", "Invalid title id")
		return 0, false
	}
	return id, true
}

// handleBookCandidates is GET /books/{id}/candidates?q=: the title's releases on Nyaa's Literature
// (English-translated), biggest first, each with what its name says; q searches that instead of the
// title's names. CLI `books candidates`.
func handleBookCandidates(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed")
			return
		}
		id, ok := bookID(w, r)
		if !ok {
			return
		}
		out, err := daemon.BookCandidates(id, r.URL.Query().Get("q"))
		if err != nil {
			writeBookError(w, err)
			return
		}
		JSONSuccess(w, http.StatusOK, out)
	}
}

// handleBookCandidateFiles is GET /books/{id}/candidates/{nyaaId}: the release's files, each with its
// kind, format and volumes, and whether a download takes it by default. CLI `books candidate`.
func handleBookCandidateFiles(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed")
			return
		}
		if _, ok := bookID(w, r); !ok {
			return
		}
		nyaaID, err := strconv.Atoi(r.PathValue("nyaaId"))
		if err != nil || nyaaID <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_ID", "Invalid Nyaa id")
			return
		}
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		out, err := daemon.GetBookCandidateFiles(configs, nyaaID)
		if err != nil {
			writeBookError(w, err)
			return
		}
		JSONSuccess(w, http.StatusOK, out)
	}
}

// handleBookDownload is POST /books/{id}/download {nyaa_id, magnet?, name?, size_bytes?,
// skip_files?}: adds the release into the title's books folder (201, its record). A title not
// followed is followed by hand. 409 NO_BOOKS_FOLDER, ALREADY_TAKEN; 400 NOT_A_BOOK_RELEASE; 404
// NO_CANDIDATE when neither a recent search nor the body gives the release. CLI `books download`.
func handleBookDownload(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed")
			return
		}
		id, ok := bookID(w, r)
		if !ok {
			return
		}
		var body daemon.BookDownloadRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.NyaaID <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_BODY", "The body must name the release: {\"nyaa_id\": <id>}")
			return
		}
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		rec, err := daemon.DownloadBook(configs, server.Torrents, id, body)
		if err != nil {
			writeBookError(w, err)
			return
		}
		JSONSuccess(w, http.StatusCreated, rec)
	}
}

// handleBookGetNow is POST /books/{id}/get-now: the title's search now, outside the search queue and
// its budgets, and the fixed rule over what it finds (decisions/232): what it added and what is still
// missing. 404 NOT_FOLLOWED, 409 NO_BOOKS_FOLDER. CLI `books get-now`.
func handleBookGetNow(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed")
			return
		}
		id, ok := bookID(w, r)
		if !ok {
			return
		}
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		out, err := daemon.GetBookNow(r.Context(), configs, server.Torrents, id)
		if err != nil {
			writeBookError(w, err)
			return
		}
		JSONSuccess(w, http.StatusOK, out)
	}
}

// writeBookError maps the books side's errors to their status and code.
func writeBookError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, daemon.ErrBookFollowed):
		JSONError(w, http.StatusConflict, "ALREADY_FOLLOWED", err.Error())
	case errors.Is(err, daemon.ErrBookNotFound):
		JSONError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, daemon.ErrBookNotFollowed):
		JSONError(w, http.StatusNotFound, "NOT_FOLLOWED", err.Error())
	case errors.Is(err, daemon.ErrBookOnList):
		JSONError(w, http.StatusConflict, "ON_A_LIST", err.Error())
	case errors.Is(err, daemon.ErrNotABooksFolder):
		JSONError(w, http.StatusBadRequest, "NOT_A_BOOKS_FOLDER", err.Error())
	case errors.Is(err, daemon.ErrNoBooksFolder):
		JSONError(w, http.StatusConflict, "NO_BOOKS_FOLDER", err.Error())
	case errors.Is(err, daemon.ErrBooksOff):
		JSONError(w, http.StatusConflict, "BOOKS_OFF", err.Error())
	case errors.Is(err, daemon.ErrBookTaken):
		JSONError(w, http.StatusConflict, "ALREADY_TAKEN", err.Error())
	case errors.Is(err, daemon.ErrNotABookRelease):
		JSONError(w, http.StatusBadRequest, "NOT_A_BOOK_RELEASE", err.Error())
	case errors.Is(err, daemon.ErrBookNoCandidate):
		JSONError(w, http.StatusNotFound, "NO_CANDIDATE", err.Error())
	case errors.Is(err, daemon.ErrInsufficientDiskSpace):
		JSONDownloadError(w, err, "DOWNLOAD_FAILED")
	case errors.Is(err, daemon.ErrNoBookStore), errors.Is(err, daemon.ErrNoBookDownloads):
		JSONError(w, http.StatusServiceUnavailable, "BOOKS_UNAVAILABLE", err.Error())
	case errors.Is(err, daemon.ErrBookSetting), errors.Is(err, daemon.ErrBookName):
		JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		JSONInternalError(w, err)
	}
}
