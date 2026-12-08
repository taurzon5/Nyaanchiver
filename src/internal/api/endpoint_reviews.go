package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// Releases held for review (decisions/172): a name close to an anime's title without matching it
// is never downloaded on its own. Accept downloads it and keeps its title as an alias; Reject
// forgets it, remembering the release, its title, both or neither.

// ReviewsResponse is GET /api/v1/reviews. Rejected is filled only for one anime (?anime=).
type ReviewsResponse struct {
	Held     []files.HeldRelease `json:"held"`
	Rejected []files.Rejection   `json:"rejected,omitempty"`
}

// ReviewAcceptResponse says what POST /api/v1/reviews/{id}/accept did.
type ReviewAcceptResponse struct {
	// Episodes is how many episode records the download wrote.
	Episodes int `json:"episodes"`
	// Alias is the title kept as an alias of the anime; "" when it already had it.
	Alias string `json:"alias,omitempty"`
}

// ReviewRejectRequest is the body of POST /api/v1/reviews/{id}/reject. Both false: the release
// only leaves the list, and the next search may hold it again.
type ReviewRejectRequest struct {
	// RememberRelease keeps this release (by its name) out for the anime.
	RememberRelease bool `json:"remember_release"`
	// RememberTitle keeps every release with the same title out for the anime, and takes the other
	// held ones with it.
	RememberTitle bool `json:"remember_title"`
}

// ReviewRejectResponse says how many held releases left the list.
type ReviewRejectResponse struct {
	Removed int `json:"removed"`
}

func reviewStoreOr503(w http.ResponseWriter) *files.ReviewStore {
	s := daemon.ReviewStore()
	if s == nil {
		JSONError(w, http.StatusServiceUnavailable, "REVIEWS_UNAVAILABLE", "The review store is not available")
	}
	return s
}

func writeReviewError(w http.ResponseWriter, err error) {
	if errors.Is(err, files.ErrReviewNotFound) {
		JSONError(w, http.StatusNotFound, "REVIEW_NOT_FOUND", "No release is held for review with that id")
		return
	}
	JSONInternalError(w, err)
}

func handleReviews(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET is allowed")
			return
		}
		s := reviewStoreOr503(w)
		if s == nil {
			return
		}
		animeID := 0
		if v := r.URL.Query().Get("anime"); v != "" {
			id, err := strconv.Atoi(v)
			if err != nil || id <= 0 {
				JSONError(w, http.StatusBadRequest, "INVALID_ID", "Invalid anime ID")
				return
			}
			animeID = id
		}
		held, err := s.List(animeID)
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		resp := ReviewsResponse{Held: held}
		if animeID != 0 {
			if resp.Rejected, err = s.Rejections(animeID); err != nil {
				JSONInternalError(w, err)
				return
			}
		}
		JSONSuccess(w, http.StatusOK, resp)
	}
}

func handleReviewAccept(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if reviewStoreOr503(w) == nil {
			return
		}
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		id := r.PathValue("id")
		records, alias, err := daemon.AcceptHeld(r.Context(), server.FileManager, server.Torrents, configs, id)
		if errors.Is(err, files.ErrReviewNotFound) {
			writeReviewError(w, err)
			return
		}
		if err != nil {
			logger.Logger.Error().Err(err).Str("id", id).Msg("Failed to download an accepted review")
			JSONDownloadError(w, err, "ACCEPT_FAILED")
			return
		}
		logger.Logger.Info().Str("id", id).Int("episodes", len(records)).Str("alias", alias).Msg("Accepted a release held for review")
		JSONSuccess(w, http.StatusOK, ReviewAcceptResponse{Episodes: len(records), Alias: alias})
	}
}

func handleReviewReject(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		s := reviewStoreOr503(w)
		if s == nil {
			return
		}
		var req ReviewRejectRequest
		if r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", "Invalid request body")
				return
			}
		}
		removed, err := s.Reject(r.PathValue("id"), req.RememberRelease, req.RememberTitle)
		if err != nil {
			writeReviewError(w, err)
			return
		}
		JSONSuccess(w, http.StatusOK, ReviewRejectResponse{Removed: removed})
	}
}

// handleReviewRejection undoes a remembered rejection: DELETE
// /api/v1/reviews/rejections?anime=<id>&name=<release name> (or &title=<title>).
func handleReviewRejection(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only DELETE is allowed")
			return
		}
		s := reviewStoreOr503(w)
		if s == nil {
			return
		}
		q := r.URL.Query()
		animeID, err := strconv.Atoi(q.Get("anime"))
		if err != nil || animeID <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_ID", "Invalid anime ID")
			return
		}
		name, title := q.Get("name"), q.Get("title")
		if (name == "") == (title == "") {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Give exactly one of name or title")
			return
		}
		ok, err := s.Forget(animeID, name, title)
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		if !ok {
			JSONError(w, http.StatusNotFound, "REJECTION_NOT_FOUND", "That anime has no such rejection")
			return
		}
		JSONSuccess(w, http.StatusOK, nil)
	}
}
