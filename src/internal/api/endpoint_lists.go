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

// AnimeList is a list made in the app with the anime it holds now (decisions/199). Members come
// from what the last check read of each account: a list whose sources no check has read yet holds
// only its anime picked one by one and the anime added by hand.
type AnimeList struct {
	files.AnimeList
	Members []int `json:"members"`
}

type listNameRequest struct {
	Name string `json:"name"`
}

const maxListNameLength = 60

func listStoreOr503(w http.ResponseWriter) *files.ListStore {
	s := daemon.ListStore()
	if s == nil {
		JSONError(w, http.StatusServiceUnavailable, "LISTS_UNAVAILABLE", "Lists are not available")
	}
	return s
}

// listName checks a list name against the others (case-insensitive, except the list itself).
func listName(raw string, list []files.AnimeList, self string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errQueueRefused{http.StatusBadRequest, "VALIDATION_ERROR", "A list needs a name"}
	}
	if len(name) > maxListNameLength {
		return "", errQueueRefused{http.StatusBadRequest, "VALIDATION_ERROR", "A list name is at most " + strconv.Itoa(maxListNameLength) + " characters"}
	}
	for _, l := range list {
		if l.ID != self && strings.EqualFold(l.Name, name) {
			return "", errQueueRefused{http.StatusConflict, "LIST_EXISTS", "A list is already named " + strconv.Quote(name)}
		}
	}
	return name, nil
}

func (s *Server) listsOut(list []files.AnimeList) []AnimeList {
	standalone, _ := s.FileManager.LoadStandaloneAnimes()
	cfg, _ := s.FileManager.LoadConfigs()
	out := make([]AnimeList, 0, len(list))
	for _, l := range list {
		out = append(out, AnimeList{AnimeList: l, Members: daemon.ListMembers(l, cfg, standalone)})
	}
	return out
}

// handleLists is GET /lists (every list with the anime it holds now) and POST /lists {"name": …}
// (a new empty list).
func handleLists(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store := listStoreOr503(w)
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
			JSONSuccess(w, http.StatusOK, server.listsOut(list))
		case http.MethodPost:
			var req listNameRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", `Body must be {"name": "<list name>"}`)
				return
			}
			var created files.AnimeList
			_, err := store.Update(func(list []files.AnimeList) ([]files.AnimeList, error) {
				name, err := listName(req.Name, list, "")
				if err != nil {
					return nil, err
				}
				created = files.AnimeList{ID: files.ListID(name, func(id string) bool {
					_, taken := files.FindList(list, id)
					return taken
				}), Name: name}
				return append(list, created), nil
			})
			if err != nil {
				writeQueueError(w, err)
				return
			}
			JSONSuccess(w, http.StatusCreated, server.listsOut([]files.AnimeList{created})[0])
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST methods are allowed")
		}
	}
}

// handleList is PUT /lists/{id} (the whole list: name, sources, anime, except; the id stays) and
// DELETE /lists/{id}.
func handleList(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store := listStoreOr503(w)
		if store == nil {
			return
		}
		id := r.PathValue("id")
		switch r.Method {
		case http.MethodPut:
			var body files.AnimeList
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", "Body must be a list: name, sources, anime, except")
				return
			}
			var saved files.AnimeList
			_, err := store.Update(func(list []files.AnimeList) ([]files.AnimeList, error) {
				i := slices.IndexFunc(list, func(l files.AnimeList) bool { return l.ID == id })
				if i < 0 {
					return nil, errQueueRefused{http.StatusNotFound, "LIST_NOT_FOUND", "No list has the id " + strconv.Quote(id)}
				}
				name, err := listName(body.Name, list, id)
				if err != nil {
					return nil, err
				}
				body.ID, body.Name = id, name
				body.Anime, body.Except = uniqueIDs(body.Anime), uniqueIDs(body.Except)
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
			JSONSuccess(w, http.StatusOK, server.listsOut([]files.AnimeList{saved})[0])
		case http.MethodDelete:
			_, err := store.Update(func(list []files.AnimeList) ([]files.AnimeList, error) {
				i := slices.IndexFunc(list, func(l files.AnimeList) bool { return l.ID == id })
				if i < 0 {
					return nil, errQueueRefused{http.StatusNotFound, "LIST_NOT_FOUND", "No list has the id " + strconv.Quote(id)}
				}
				return slices.Delete(list, i, i+1), nil
			})
			if err != nil {
				writeQueueError(w, err)
				return
			}
			// A filter that named it keeps its other lists (decisions/200).
			if err := daemon.DropListFromFilters(id); err != nil {
				JSONInternalError(w, err)
				return
			}
			JSONSuccess(w, http.StatusOK, map[string]string{"message": "List deleted"})
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PUT and DELETE methods are allowed")
		}
	}
}

// uniqueIDs keeps the positive ids once, in their order.
func uniqueIDs(ids []int) []int {
	out := []int{}
	for _, id := range ids {
		if id > 0 && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
