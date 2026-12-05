package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// An anime's aliases (decisions/173): more names it is searched and matched by. Learned ones come
// from an accepted review; typed ones are added here, only while typed_aliases is on. Any alias can
// be removed (a wrong Accept is undone this way).

// AnimeAliasesResponse is GET /api/v1/animes/{id}/aliases.
type AnimeAliasesResponse struct {
	Aliases []files.Alias `json:"aliases"`
	// TypedAliases is the typed_aliases option: off, typed aliases are kept but not used, and none
	// can be added.
	TypedAliases bool `json:"typed_aliases"`
}

// AnimeAliasRequest is the body of POST /api/v1/animes/{id}/aliases.
type AnimeAliasRequest struct {
	Name string `json:"name" example:"Dunmeshi"`
}

func handleAnimeAliases(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_ID", "Invalid anime ID")
			return
		}
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		settings := files.AnimeSettings{}
		if existing, err := server.FileManager.LoadAnimeSettings(id); err != nil {
			JSONInternalError(w, err)
			return
		} else if existing != nil {
			settings = *existing
		}

		switch r.Method {
		case http.MethodGet:
		case http.MethodPost:
			if !configs.TypedAliases {
				JSONError(w, http.StatusConflict, "TYPED_ALIASES_OFF", "Typed aliases are off: turn on typed_aliases first")
				return
			}
			var req AnimeAliasRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "name is required")
				return
			}
			if !settings.AddAlias(req.Name, true, time.Now().UTC()) {
				JSONError(w, http.StatusConflict, "ALIAS_EXISTS", "The anime already has that alias")
				return
			}
			if err := server.FileManager.SaveAnimeSettings(id, settings); err != nil {
				JSONInternalError(w, err)
				return
			}
		case http.MethodDelete:
			if !settings.RemoveAlias(r.URL.Query().Get("name")) {
				JSONError(w, http.StatusNotFound, "ALIAS_NOT_FOUND", "The anime has no such alias")
				return
			}
			if err := server.FileManager.SaveAnimeSettings(id, settings); err != nil {
				JSONInternalError(w, err)
				return
			}
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET, POST and DELETE are allowed")
			return
		}
		aliases := settings.Aliases
		if aliases == nil {
			aliases = []files.Alias{}
		}
		JSONSuccess(w, http.StatusOK, AnimeAliasesResponse{Aliases: aliases, TypedAliases: configs.TypedAliases})
	}
}
