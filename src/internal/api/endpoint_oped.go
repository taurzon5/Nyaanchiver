package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// handleAnimeOPED is /animes/{id}/op-ed, an anime's creditless openings and endings
// (decisions/211). GET is their status: the setting the anime follows and where it comes from, what
// was taken, and the search queue's OP/ED entry. POST searches now, outside the queue and its
// budget, and downloads what it finds: 200 with found false when nothing was found, 409
// OP_ED_TAKEN when they were taken and their torrent is still there, 409 OP_ED_IN_PACK when a
// downloaded pack holds some. CLI `animes op-ed status|get`.
func handleAnimeOPED(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST methods are allowed")
			return
		}
		animeID, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || animeID <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_ID", "Invalid anime ID")
			return
		}
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		if r.Method == http.MethodGet {
			status, err := daemon.GetOPEDStatus(server.FileManager, server.Torrents, configs, animeID)
			if err != nil {
				JSONInternalError(w, err)
				return
			}
			JSONSuccess(w, http.StatusOK, status)
			return
		}
		result, err := daemon.GetOPEDNow(server.FileManager, server.Torrents, configs, animeID)
		switch {
		case errors.Is(err, daemon.ErrOPEDTaken):
			JSONError(w, http.StatusConflict, "OP_ED_TAKEN", err.Error())
		case errors.Is(err, daemon.ErrOPEDInPack):
			JSONError(w, http.StatusConflict, "OP_ED_IN_PACK", err.Error())
		case errors.Is(err, daemon.ErrOPEDUnavailable):
			JSONError(w, http.StatusServiceUnavailable, "OP_ED_UNAVAILABLE", err.Error())
		case err != nil:
			logger.Logger.Error().Err(err).Int("anime_id", animeID).Msg("Get OP/ED failed")
			JSONDownloadError(w, err, "OP_ED_FAILED")
		default:
			JSONSuccess(w, http.StatusOK, result)
		}
	}
}

type queueOPEDRequest struct {
	On *bool `json:"on"`
}

// handleQueueOPED is PUT /queues/{id}/op-ed {"on": bool}: the queue's own creditless opening/ending
// download, and DELETE: it follows config.json's download_op_ed again (decisions/211). The default
// queue is the global setting: 400 DEFAULT_QUEUE_IS_GLOBAL. CLI `queues op-ed set/global`.
func handleQueueOPED(server *Server) http.HandlerFunc {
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
			JSONError(w, http.StatusBadRequest, "DEFAULT_QUEUE_IS_GLOBAL", "The default queue follows the global setting: set it with PUT /config (config set download_op_ed ...)")
			return
		}
		var on *bool
		if r.Method == http.MethodPut {
			var body queueOPEDRequest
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
			list[i].OPED = on
			return list, nil
		})
		if err != nil {
			writeQueueError(w, err)
			return
		}
		msg := "Queue follows the global OP/ED setting"
		switch {
		case on != nil && *on:
			msg = "Queue takes its finished anime's creditless openings and endings"
		case on != nil:
			msg = "Queue doesn't take creditless openings and endings"
		}
		JSONSuccess(w, http.StatusOK, map[string]string{"message": msg})
	}
}
