package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// handleQueueLimits is PUT /queues/{id}/limits {"max_episode_torrent_size_gb": 8,
// "max_batch_torrent_size_gb": 200, "min_seeders": 1} and DELETE /queues/{id}/limits: a queue's own
// size ceilings and seeders floor over config.json's (decisions/197). A field left out of the body
// (or null) follows the global value; DELETE makes every one follow it. The default queue is the
// global setting.
func handleQueueLimits(server *Server) http.HandlerFunc {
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
			JSONError(w, http.StatusBadRequest, "DEFAULT_QUEUE_IS_GLOBAL", "The default queue follows the global limits: set them with PUT /config (config set max_batch_torrent_size_gb ...)")
			return
		}
		var limits *files.QueueLimits
		if r.Method == http.MethodPut {
			var body files.QueueLimits
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", "Body must be a JSON object with max_episode_torrent_size_gb, max_batch_torrent_size_gb and/or min_seeders")
				return
			}
			if err := body.Validate(); err != nil {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
				return
			}
			if !body.IsZero() {
				limits = &body
			}
		}
		_, err := store.Update(func(list []files.DownloadQueue) ([]files.DownloadQueue, error) {
			i := slices.IndexFunc(list, func(q files.DownloadQueue) bool { return q.ID == id })
			if i < 0 {
				return nil, errQueueRefused{http.StatusNotFound, "QUEUE_NOT_FOUND", "No queue has the id " + strconv.Quote(id)}
			}
			list[i].Limits = limits
			return list, nil
		})
		if err != nil {
			writeQueueError(w, err)
			return
		}
		msg := "Queue follows the global limits"
		if limits != nil {
			msg = "Queue limits updated"
		}
		JSONSuccess(w, http.StatusOK, map[string]string{"message": msg})
	}
}
