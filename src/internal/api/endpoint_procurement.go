package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// handleSweep is GET /sweep: the daily sweep's state (the last sweep, the next one, the categories
// it reads), and POST /sweep: a sweep now, in the background, then a check (decisions/190). 409
// SWEEP_RUNNING while one reads Nyaa. CLI `sweep`, `sweep run`.
func handleSweep(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			configs, err := server.FileManager.LoadConfigs()
			if err != nil {
				JSONInternalError(w, err)
				return
			}
			JSONSuccess(w, http.StatusOK, daemon.GetSweepStatus(configs))
		case http.MethodPost:
			if err := daemon.RequestSweep(server.FileManager); err != nil {
				if errors.Is(err, daemon.ErrSweepRunning) {
					JSONError(w, http.StatusConflict, "SWEEP_RUNNING", "A sweep is already reading Nyaa")
					return
				}
				JSONInternalError(w, err)
				return
			}
			JSONSuccess(w, http.StatusAccepted, map[string]string{"message": "Sweep started; a check follows it"})
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST methods are allowed")
		}
	}
}

// handleSearchQueue is GET /search-queue: the search queue's budget, its next search and the anime
// waiting, oldest first (decisions/191). CLI `search-queue`.
func handleSearchQueue(server *Server) http.HandlerFunc {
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
		JSONSuccess(w, http.StatusOK, daemon.GetSearchQueueStatus(configs, time.Now()))
	}
}

type rightAwayRequest struct {
	On *bool `json:"on"`
}

// handleQueueRightAway is PUT /queues/{id}/right-away {"on": bool}: the queue's own right-away
// download for airing anime, and DELETE: it follows config.json's right_away_airing again
// (decisions/193). The default queue is the global setting: 400 DEFAULT_QUEUE_IS_GLOBAL. CLI
// `queues right-away set/global`.
func handleQueueRightAway(server *Server) http.HandlerFunc {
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
			JSONError(w, http.StatusBadRequest, "DEFAULT_QUEUE_IS_GLOBAL", "The default queue follows the global setting: set it with PUT /config (config set right_away_airing ...)")
			return
		}
		var on *bool
		if r.Method == http.MethodPut {
			var body rightAwayRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.On == nil {
				JSONError(w, http.StatusBadRequest, "INVALID_BODY", `Body must be {"on": true} or {"on": false}`)
				return
			}
			on = body.On
		}
		_, err := store.Update(func(list []files.DownloadQueue) ([]files.DownloadQueue, error) {
			i := slices.IndexFunc(list, func(q files.DownloadQueue) bool { return q.ID == id })
			if i < 0 {
				return nil, errQueueRefused{http.StatusNotFound, "QUEUE_NOT_FOUND", "No queue has the id " + strconv.Quote(id)}
			}
			list[i].RightAway = on
			return list, nil
		})
		if err != nil {
			writeQueueError(w, err)
			return
		}
		msg := "Queue follows the global right-away setting"
		switch {
		case on != nil && *on:
			msg = "Queue takes airing episodes from the RSS feed right away"
		case on != nil:
			msg = "Queue waits for the sweep for airing episodes"
		}
		JSONSuccess(w, http.StatusOK, map[string]string{"message": msg})
	}
}
