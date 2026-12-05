package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// handleQueueNyaaSections is PUT /queues/{id}/nyaa-sections {"categories": [...], "trusted_only"}:
// the queue searches those Nyaa categories ("custom") instead of config.json's nyaa_sections; and
// DELETE /queues/{id}/nyaa-sections: it follows them again (decisions/180). The default queue is the
// global setting, as its ranking is config.json's priorities: 400 DEFAULT_QUEUE_IS_GLOBAL, set it
// with PUT /config (config set nyaa_sections...).
func handleQueueNyaaSections(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut && r.Method != http.MethodDelete {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PUT and DELETE methods are allowed")
			return
		}
		store := queueStoreOr503(w)
		if store == nil {
			return
		}
		id := r.PathValue("id")
		if id == files.DefaultQueueID {
			JSONError(w, http.StatusBadRequest, "DEFAULT_QUEUE_IS_GLOBAL", "The default queue searches the global Nyaa categories: set them with PUT /config (config set nyaa_sections...)")
			return
		}
		var sections *nyaa.Sections
		if r.Method == http.MethodPut {
			var body nyaa.Sections
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", `Body must be {"categories": ["english", ...], "trusted_only": false}`)
				return
			}
			if err := body.Validate(); err != nil {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
				return
			}
			// Here an empty list is a mistake, not an older client: a custom set names its categories.
			if len(body.Categories) == 0 {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "A queue's own Nyaa categories name at least one (DELETE follows the global setting)")
				return
			}
			n := body.Normalized()
			sections = &n
		}
		_, err := store.Update(func(list []files.DownloadQueue) ([]files.DownloadQueue, error) {
			i := slices.IndexFunc(list, func(q files.DownloadQueue) bool { return q.ID == id })
			if i < 0 {
				return nil, errQueueRefused{http.StatusNotFound, "QUEUE_NOT_FOUND", "No queue has the id " + strconv.Quote(id)}
			}
			list[i].NyaaSections = sections
			return list, nil
		})
		if err != nil {
			writeQueueError(w, err)
			return
		}
		msg := "Queue searches its own Nyaa categories"
		if sections == nil {
			msg = "Queue follows the global Nyaa categories"
		}
		JSONSuccess(w, http.StatusOK, map[string]string{"message": msg})
	}
}
