package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// handleFindAgainEpisode is POST /animes/{id}/episodes/{episodeNumber}/find-again: search Nyaa now
// for the episode and take its best release by the anime's ranking; a downloaded release that
// isn't the best is replaced once the new one is in the library (decisions/208). The answer says,
// per episode, replaced / added / same / none. CLI `animes find-again <id> --episode N`.
func handleFindAgainEpisode(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed")
			return
		}
		animeID, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || animeID <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_ID", "Invalid anime ID")
			return
		}
		episode, err := strconv.Atoi(r.PathValue("episodeNumber"))
		if err != nil || episode <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_EPISODE_NUMBER", "Invalid episode number")
			return
		}
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		result, err := daemon.FindAgainEpisodeNow(r.Context(), server.FileManager, server.Torrents, configs, animeID, episode)
		if err != nil {
			logger.Logger.Error().Err(err).Int("anime_id", animeID).Int("episode", episode).Msg("Find again failed")
			JSONDownloadError(w, err, "FIND_AGAIN_FAILED")
			return
		}
		JSONSuccess(w, http.StatusOK, result)
	}
}

// handleFindAgainAnime is POST /animes/{id}/find-again: one search for the whole anime, then the
// same per episode, the missing ones included (decisions/208). CLI `animes find-again <id>`.
func handleFindAgainAnime(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed")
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
		result, err := daemon.FindAgainAnimeNow(r.Context(), server.FileManager, server.Torrents, server.State.Shoko(), configs, animeID)
		if err != nil {
			logger.Logger.Error().Err(err).Int("anime_id", animeID).Msg("Find again failed")
			JSONDownloadError(w, err, "FIND_AGAIN_FAILED")
			return
		}
		JSONSuccess(w, http.StatusOK, result)
	}
}

// handleGetEpisodeNow is POST /animes/{id}/episodes/{episodeNumber}/get-now: search Nyaa now for an
// aired episode the app is still waiting for (the next sweep or the search queue) and download its
// best release, as the check would have; the record is the check's own, not a manual download's
// (decisions/209). 409 EPISODE_NOT_WAITING for one already downloaded, blocked or not aired. CLI
// `animes get-now <id> <episode>`.
func handleGetEpisodeNow(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed")
			return
		}
		animeID, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || animeID <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_ID", "Invalid anime ID")
			return
		}
		episode, err := strconv.Atoi(r.PathValue("episodeNumber"))
		if err != nil || episode <= 0 {
			JSONError(w, http.StatusBadRequest, "INVALID_EPISODE_NUMBER", "Invalid episode number")
			return
		}
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		// An episode already in Shoko isn't the app's to fetch: Download in the ⋯ menu is for a copy
		// the user really wants (decisions/147, decisions/209).
		if status, ok := server.State.Shoko().AnimeStatus(animeID); ok {
			if _, owned := status.Owned[episode]; owned {
				JSONError(w, http.StatusConflict, "EPISODE_NOT_WAITING", "the episode is already in Shoko")
				return
			}
		}
		result, err := daemon.GetEpisodeNow(r.Context(), server.FileManager, server.Torrents, configs, animeID, episode)
		if errors.Is(err, daemon.ErrEpisodeNotWaiting) {
			JSONError(w, http.StatusConflict, "EPISODE_NOT_WAITING", err.Error())
			return
		}
		if err != nil {
			logger.Logger.Error().Err(err).Int("anime_id", animeID).Int("episode", episode).Msg("Get now failed")
			JSONDownloadError(w, err, "GET_NOW_FAILED")
			return
		}
		JSONSuccess(w, http.StatusOK, result)
	}
}
