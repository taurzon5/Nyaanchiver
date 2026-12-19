package api

import (
	"errors"
	"net/http"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// LibraryAdoptResponse is POST /library/adopt's answer: the folder that is now the library on record.
type LibraryAdoptResponse struct {
	Path string `json:"path" example:"/mnt/anime"`
}

// handleLibraryAdopt is POST /library/adopt: the user confirms that the folder at
// completed_anime_path, which the check holds because it isn't the library on record (its marker is
// gone), is their new library (decisions/290). The folder is marked and the swap latched, and a check
// starts: it clears the old library's paths, as for a replaced library (decisions/034). 409
// LIBRARY_NOT_HELD when the folder already is the library on record, 409 LIBRARY_UNAVAILABLE when it
// is missing or can't be written to. CLI `library adopt`.
func handleLibraryAdopt(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed")
			return
		}
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		err = daemon.AdoptLibrary(configs, server.Torrents)
		switch {
		case errors.Is(err, torrents.ErrLibraryNotHeld):
			JSONError(w, http.StatusConflict, "LIBRARY_NOT_HELD", "The library folder is already the library on record: there is nothing to confirm")
			return
		case errors.Is(err, daemon.ErrLibraryUnavailable):
			JSONError(w, http.StatusConflict, "LIBRARY_UNAVAILABLE", err.Error())
			return
		case err != nil:
			JSONInternalError(w, err)
			return
		}
		logger.Logger.Info().Str("path", configs.CompletedAnimePath).Msg("The library folder was adopted via the API; starting a check")
		server.startCheck()
		JSONSuccess(w, http.StatusOK, LibraryAdoptResponse{Path: configs.CompletedAnimePath})
	}
}
