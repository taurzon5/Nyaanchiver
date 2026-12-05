package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

const maxFilterNameLength = 60

func filterStoreOr503(w http.ResponseWriter) *files.FilterStore {
	s := daemon.FilterStore()
	if s == nil {
		JSONError(w, http.StatusServiceUnavailable, "FILTERS_UNAVAILABLE", "Filters are not available")
	}
	return s
}

// filterName checks a filter name against the others (case-insensitive, except the filter itself).
func filterName(raw string, list []files.Filter, self string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errQueueRefused{http.StatusBadRequest, "VALIDATION_ERROR", "A filter needs a name"}
	}
	if len(name) > maxFilterNameLength {
		return "", errQueueRefused{http.StatusBadRequest, "VALIDATION_ERROR", "A filter name is at most " + strconv.Itoa(maxFilterNameLength) + " characters"}
	}
	for _, f := range list {
		if f.ID != self && strings.EqualFold(f.Name, name) {
			return "", errQueueRefused{http.StatusConflict, "FILTER_EXISTS", "A filter is already named " + strconv.Quote(name)}
		}
	}
	return name, nil
}

// handleFilters is GET /filters (every filter, in the order made) and POST /filters {"name": …}
// (a new filter: enabled, priority 0, on no list, so it applies to nothing yet; decisions/200).
func handleFilters(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store := filterStoreOr503(w)
		if store == nil {
			return
		}
		switch r.Method {
		case http.MethodGet:
			list, err := store.All()
			if err != nil {
				JSONInternalError(w, err)
				return
			}
			if list == nil {
				list = []files.Filter{}
			}
			JSONSuccess(w, http.StatusOK, list)
		case http.MethodPost:
			var req listNameRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", `Body must be {"name": "<filter name>"}`)
				return
			}
			var created files.Filter
			_, err := store.Update(func(list []files.Filter) ([]files.Filter, error) {
				name, err := filterName(req.Name, list, "")
				if err != nil {
					return nil, err
				}
				created = files.Filter{ID: files.FilterID(name, func(id string) bool {
					_, taken := files.FindFilter(list, id)
					return taken
				}), Name: name, Enabled: true}
				return append(list, created), nil
			})
			if err != nil {
				writeQueueError(w, err)
				return
			}
			JSONSuccess(w, http.StatusCreated, created)
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST methods are allowed")
		}
	}
}

// handleFilter is PUT /filters/{id} (the whole filter; the id stays) and DELETE /filters/{id}. A
// list the filter names must exist (the lists table).
func handleFilter(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store := filterStoreOr503(w)
		if store == nil {
			return
		}
		id := r.PathValue("id")
		switch r.Method {
		case http.MethodPut:
			var body files.Filter
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", "Body must be a filter (see GET /filters)")
				return
			}
			lists, err := daemon.ListStore().All()
			if err != nil {
				JSONInternalError(w, err)
				return
			}
			var saved files.Filter
			_, err = store.Update(func(list []files.Filter) ([]files.Filter, error) {
				i := slices.IndexFunc(list, func(f files.Filter) bool { return f.ID == id })
				if i < 0 {
					return nil, errQueueRefused{http.StatusNotFound, "FILTER_NOT_FOUND", "No filter has the id " + strconv.Quote(id)}
				}
				name, err := filterName(body.Name, list, id)
				if err != nil {
					return nil, err
				}
				body.ID, body.Name = id, name
				for _, l := range body.Lists {
					if _, ok := files.FindList(lists, l); !ok {
						return nil, errQueueRefused{http.StatusBadRequest, "LIST_NOT_FOUND", "No list has the id " + strconv.Quote(l)}
					}
				}
				if err := body.Validate(); err != nil {
					return nil, errQueueRefused{http.StatusBadRequest, "VALIDATION_ERROR", err.Error()}
				}
				list[i] = body
				saved = body
				return list, nil
			})
			if err != nil {
				writeQueueError(w, err)
				return
			}
			JSONSuccess(w, http.StatusOK, saved)
		case http.MethodDelete:
			_, err := store.Update(func(list []files.Filter) ([]files.Filter, error) {
				i := slices.IndexFunc(list, func(f files.Filter) bool { return f.ID == id })
				if i < 0 {
					return nil, errQueueRefused{http.StatusNotFound, "FILTER_NOT_FOUND", "No filter has the id " + strconv.Quote(id)}
				}
				return slices.Delete(list, i, i+1), nil
			})
			if err != nil {
				writeQueueError(w, err)
				return
			}
			JSONSuccess(w, http.StatusOK, map[string]string{"message": "Filter deleted"})
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PUT and DELETE methods are allowed")
		}
	}
}

// AnimeFilters is which lists hold an anime now and which filters apply to it, best priority first.
type AnimeFilters struct {
	Lists   []string        `json:"lists"`
	Filters []daemon.Filter `json:"filters"`
}

// handleAnimeFilters is GET /animes/{id}/filters: the lists that hold the anime and the filters that
// apply to it (decisions/200), for its page and `filters for`.
func handleAnimeFilters(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed")
			return
		}
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_ID", "The anime id must be a positive number")
			return
		}
		cfg, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		standalone, _ := server.FileManager.LoadStandaloneAnimes()
		lists, filters := daemon.AnimeListsAndFilters(cfg, id, standalone)
		JSONSuccess(w, http.StatusOK, AnimeFilters{Lists: lists, Filters: filters})
	}
}
