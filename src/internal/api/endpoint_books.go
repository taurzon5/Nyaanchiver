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
	Kind     string `json:"kind"`
	Followed bool   `json:"followed"`
}

// handleBooks is /books: GET lists the followed titles and whether books are on; POST {media_id}
// adds a title by hand (201), 409 ALREADY_FOLLOWED, 404 NOT_FOUND when AniList knows no MANGA media
// with that id.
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
				MediaID int `json:"media_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.MediaID <= 0 {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", "The body must be {\"media_id\": <AniList id>}")
				return
			}
			view, err := daemon.FollowBook(body.MediaID)
			if err != nil {
				writeBookError(w, err)
				return
			}
			logger.Logger.Info().Int("media_id", body.MediaID).Str("title", view.Name).Msg("Book title added by hand")
			JSONSuccess(w, http.StatusCreated, view)
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST methods are allowed")
		}
	}
}

// handleBookSearch is GET /books/search?q=: AniList's manga, one-shots and light novels matching
// the term. A term shorter than minSearchTermLength returns an empty list without asking AniList.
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
		results, err := anilist.SearchBooks(term)
		if err != nil {
			logger.Logger.Error().Err(err).Str("term", term).Msg("AniList book search failed")
			JSONInternalError(w, err)
			return
		}
		// From the records only: the search costs one AniList request, not a second for the list.
		followed, err := daemon.FollowedBookIDs()
		if err != nil {
			followed = map[int]bool{}
		}
		out := make([]BookSearchResult, 0, len(results))
		for _, b := range results {
			out = append(out, BookSearchResult{BookMedia: b, Kind: b.Kind(), Followed: followed[b.Id]})
		}
		JSONSuccess(w, http.StatusOK, out)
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
			view, err := daemon.GetBook(id)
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
			view, err := daemon.GetBook(id)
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
		JSONError(w, http.StatusBadRequest, "INVALID_ID", "Invalid AniList id")
		return 0, false
	}
	return id, true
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
	case errors.Is(err, daemon.ErrNoBookStore):
		JSONError(w, http.StatusServiceUnavailable, "BOOKS_UNAVAILABLE", err.Error())
	case errors.Is(err, daemon.ErrBookSetting):
		JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		JSONInternalError(w, err)
	}
}
