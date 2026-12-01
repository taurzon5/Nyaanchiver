package api

import (
	"net/http"
	"strconv"

	"AutoAnimeDownloader/src/internal/daemon"
	"AutoAnimeDownloader/src/internal/logger"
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
		result, err := daemon.FindAgainEpisodeNow(server.FileManager, server.Torrents, configs, animeID, episode)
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
		result, err := daemon.FindAgainAnimeNow(server.FileManager, server.Torrents, server.State.Shoko(), configs, animeID)
		if err != nil {
			logger.Logger.Error().Err(err).Int("anime_id", animeID).Msg("Find again failed")
			JSONDownloadError(w, err, "FIND_AGAIN_FAILED")
			return
		}
		JSONSuccess(w, http.StatusOK, result)
	}
}
