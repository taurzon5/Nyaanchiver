package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/taurzon5/Nyaanchiver/src/internal/browser"
)

// The in-app browser's endpoints (internal/browser; the in-app browser spec). None has a CLI
// command: the user dropped the browser's CLI for now (decisions/185).

// BrowserGatheredEvent is the "browser_gathered" WebSocket message: a page arrived from the
// gathering add-on.
type BrowserGatheredEvent struct {
	PageURL     string           `json:"page_url"`
	PageTitle   string           `json:"page_title"`
	NewReleases int              `json:"new_releases"`
	Releases    int              `json:"releases"`
	Clicked     *browser.Release `json:"clicked,omitempty"`
}

// BrowserReleasePatch is the body of PATCH /api/v1/browser/gathered/releases/{id}.
type BrowserReleasePatch struct {
	Starred *bool `json:"starred,omitempty"`
	// SentTo marks the release sent to that anime (AniList media id).
	SentTo int `json:"sent_to,omitempty"`
}

// BrowserStartRequest is the optional body of POST /api/v1/browser/start.
type BrowserStartRequest struct {
	// PixelRatio is the viewing screen's devicePixelRatio: Firefox draws at it (1 when absent).
	PixelRatio float64 `json:"pixel_ratio,omitempty"`
}

// maxPagePost bounds what the add-on may post for one page (3000 links and their text).
const maxPagePost = 8 << 20

func browserUnavailable(w http.ResponseWriter) {
	JSONError(w, http.StatusServiceUnavailable, "BROWSER_UNAVAILABLE", "The in-app browser isn't set up in this app")
}

// handleBrowser serves GET /api/v1/browser: the browser's status.
func handleBrowser(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET is allowed")
			return
		}
		if server.Browser == nil {
			browserUnavailable(w)
			return
		}
		JSONSuccess(w, http.StatusOK, server.Browser.Status())
	}
}

// handleBrowserStart serves POST /api/v1/browser/start. It answers once Firefox was started; a
// running browser is left as it is, unless its Firefox draws at another pixel ratio than the
// body's, when only Firefox restarts at the new one.
func handleBrowserStart(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if server.Browser == nil {
			browserUnavailable(w)
			return
		}
		var body BrowserStartRequest
		if r.Body != nil && r.ContentLength != 0 {
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil && err != io.EOF {
				JSONError(w, http.StatusBadRequest, "INVALID_REQUEST", "Invalid body: "+err.Error())
				return
			}
		}
		status, err := server.Browser.Start(r.Context(), body.PixelRatio)
		var missing *browser.MissingError
		switch {
		case err == nil:
			JSONSuccess(w, http.StatusOK, status)
		case errors.Is(err, browser.ErrUnsupported):
			JSONError(w, http.StatusConflict, "BROWSER_UNSUPPORTED", err.Error())
		case errors.As(err, &missing):
			JSONError(w, http.StatusConflict, "BROWSER_NOT_INSTALLED", err.Error())
		case errors.Is(err, browser.ErrLANNeedsPassword):
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		default:
			JSONError(w, http.StatusInternalServerError, "BROWSER_START_FAILED", err.Error())
		}
	}
}

// handleBrowserStop serves POST /api/v1/browser/stop. The profile stays for the next start.
func handleBrowserStop(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if server.Browser == nil {
			browserUnavailable(w)
			return
		}
		JSONSuccess(w, http.StatusOK, server.Browser.Stop())
	}
}

// handleBrowserPages serves POST /api/v1/browser/pages, where the gathering add-on sends each page
// it read, and the magnet links clicked in it.
func handleBrowserPages(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if server.Gathered == nil {
			browserUnavailable(w)
			return
		}
		var page browser.PagePost
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPagePost)).Decode(&page); err != nil {
			JSONError(w, http.StatusBadRequest, "INVALID_REQUEST", "Invalid page: "+err.Error())
			return
		}
		res := server.Gathered.Add(page)
		if server.WSManager != nil && (res.Releases > 0 || res.Clicked != nil || page.URL != "") {
			server.WSManager.Broadcast("browser_gathered", BrowserGatheredEvent{
				PageURL: page.URL, PageTitle: page.Title, NewReleases: res.NewReleases, Releases: res.Releases, Clicked: res.Clicked,
			})
		}
		JSONSuccess(w, http.StatusOK, res)
	}
}

// handleBrowserGathered serves GET (the list: releases first, then pages; `q` filters by words,
// `limit` caps each) and DELETE (clear: every page and every release but the starred ones) on
// /api/v1/browser/gathered.
func handleBrowserGathered(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if server.Gathered == nil {
			browserUnavailable(w)
			return
		}
		switch r.Method {
		case http.MethodGet:
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			if limit < 0 {
				limit = 0
			}
			JSONSuccess(w, http.StatusOK, server.Gathered.List(r.URL.Query().Get("q"), limit))
		case http.MethodDelete:
			server.Gathered.Clear()
			JSONSuccess(w, http.StatusOK, map[string]bool{"cleared": true})
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and DELETE are allowed")
		}
	}
}

// handleBrowserGatheredPage serves GET /api/v1/browser/gathered/page?url=: one page with its links.
func handleBrowserGatheredPage(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET is allowed")
			return
		}
		if server.Gathered == nil {
			browserUnavailable(w)
			return
		}
		page, ok := server.Gathered.Page(r.URL.Query().Get("url"))
		if !ok {
			JSONError(w, http.StatusNotFound, "PAGE_NOT_FOUND", "No gathered page with that address")
			return
		}
		JSONSuccess(w, http.StatusOK, page)
	}
}

// handleBrowserGatheredRelease serves GET, PATCH (star, mark sent) and DELETE on
// /api/v1/browser/gathered/releases/{id}.
func handleBrowserGatheredRelease(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if server.Gathered == nil {
			browserUnavailable(w)
			return
		}
		id := r.PathValue("id")
		switch r.Method {
		case http.MethodGet:
			rel, ok := server.Gathered.Get(id)
			if !ok {
				JSONError(w, http.StatusNotFound, "RELEASE_NOT_FOUND", browser.ErrReleaseNotFound.Error())
				return
			}
			JSONSuccess(w, http.StatusOK, rel)
		case http.MethodPatch:
			var body BrowserReleasePatch
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_REQUEST", "Invalid body: "+err.Error())
				return
			}
			if body.SentTo < 0 {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "sent_to must be an AniList media id")
				return
			}
			rel, err := server.Gathered.Update(id, body.Starred, body.SentTo)
			if err != nil {
				JSONError(w, http.StatusNotFound, "RELEASE_NOT_FOUND", err.Error())
				return
			}
			JSONSuccess(w, http.StatusOK, rel)
		case http.MethodDelete:
			if err := server.Gathered.Remove(id); err != nil {
				JSONError(w, http.StatusNotFound, "RELEASE_NOT_FOUND", err.Error())
				return
			}
			JSONSuccess(w, http.StatusOK, map[string]bool{"removed": true})
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET, PATCH and DELETE are allowed")
		}
	}
}
