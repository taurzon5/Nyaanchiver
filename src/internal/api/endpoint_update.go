package api

// The built-in updater (decisions/280): GET /update says what is installed, what is newer on the
// channel, whether this install can update itself and how the last update went; POST /update asks
// the updater for a release; PUT /config/updates saves the channel and auto-update without the
// full config save's checks (decisions/161). The daemon never replaces its own binary: it writes the
// tag, and the updater installed next to it does the rest.

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/updates"
	"io"
	"net/http"
	"time"
)

// UpdateStatusResponse is GET /update.
type UpdateStatusResponse struct {
	// Current is the running version; Latest the newer release the check found on Channel ("" when
	// none, the check is off or hasn't run), LatestURL its release notes.
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	LatestURL string `json:"latest_url"`
	// Channel is the channel in effect; ChannelSetting is update_channel as saved ("" automatic).
	Channel         string `json:"channel"`
	ChannelSetting  string `json:"channel_setting"`
	AutoUpdate      bool   `json:"auto_update"`
	CheckForUpdates bool   `json:"check_for_updates"`
	// CanUpdate: the updater is installed and watches this daemon's request. Otherwise WhyNot says
	// what to do instead, WhyNotCode why (updates.Why*).
	CanUpdate  bool   `json:"can_update"`
	Mode       string `json:"mode,omitempty"`
	WhyNot     string `json:"why_not,omitempty"`
	WhyNotCode string `json:"why_not_code,omitempty"`
	// State is idle, requested, running, done or failed; Requested the tag waiting for the updater.
	State       string          `json:"state"`
	Requested   string          `json:"requested,omitempty"`
	RequestedAt *time.Time      `json:"requested_at,omitempty"`
	LastResult  *updates.Result `json:"last_result"`
}

// UpdateRequestBody is POST /update's optional body: the release to install, by default the newest
// on the channel.
type UpdateRequestBody struct {
	Version string `json:"version,omitempty"`
}

// UpdateRequestResponse answers a request the updater will pick up.
type UpdateRequestResponse struct {
	State      string `json:"state"`
	Tag        string `json:"tag"`
	ReleaseURL string `json:"release_url"`
}

// UpdateSettingsBody is PUT /config/updates: a field left out keeps its saved value.
type UpdateSettingsBody struct {
	UpdateChannel *string `json:"update_channel,omitempty"`
	AutoUpdate    *bool   `json:"auto_update,omitempty"`
}

func handleUpdate(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if server.Updater == nil {
			JSONError(w, http.StatusServiceUnavailable, "UPDATER_UNAVAILABLE", "The updater is not available")
			return
		}
		switch r.Method {
		case http.MethodGet:
			handleGetUpdate(server)(w, r)
		case http.MethodPost:
			handleRequestUpdate(server)(w, r)
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST methods are allowed")
		}
	}
}

func handleGetUpdate(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg, err := server.FileManager.LoadConfigs()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		u := server.Updater
		support := u.Support()
		st := u.Status()
		resp := UpdateStatusResponse{
			Current:         u.Version,
			Channel:         updates.EffectiveChannel(cfg.UpdateChannel, u.Version),
			ChannelSetting:  cfg.UpdateChannel,
			AutoUpdate:      cfg.AutoUpdate,
			CheckForUpdates: cfg.CheckForUpdates,
			CanUpdate:       support.CanUpdate(),
			Mode:            support.Mode,
			WhyNot:          support.WhyNotText,
			WhyNotCode:      support.WhyNot,
			State:           st.State,
			Requested:       st.Requested,
			RequestedAt:     st.RequestedAt,
			LastResult:      st.LastResult,
		}
		resp.Latest, resp.LatestURL = u.Latest()
		JSONSuccess(w, http.StatusOK, resp)
	}
}

func handleRequestUpdate(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body UpdateRequestBody
		raw, err := io.ReadAll(io.LimitReader(r.Body, 4096))
		if err != nil || (len(raw) > 0 && json.Unmarshal(raw, &body) != nil) {
			JSONError(w, http.StatusBadRequest, "INVALID_JSON", `Invalid JSON format: send {"version": "vX.Y.Z"} or nothing`)
			return
		}
		u := server.Updater
		support := u.Support()
		if !support.CanUpdate() {
			JSONError(w, http.StatusConflict, "UPDATE_UNSUPPORTED", support.WhyNotText)
			return
		}

		tag := updates.TagOf(body.Version)
		if tag == "" {
			latest, _ := u.Latest()
			if latest == "" {
				cfg, err := server.FileManager.LoadConfigs()
				if err != nil {
					JSONInternalError(w, err)
					return
				}
				channel := updates.EffectiveChannel(cfg.UpdateChannel, u.Version)
				JSONError(w, http.StatusConflict, "NO_UPDATE_KNOWN", fmt.Sprintf(
					"No newer release is known on the %s channel: the update check is off, hasn't run yet, or found none. Give a version to install one.", channel))
				return
			}
			tag = updates.TagOf(latest)
		}
		if !updates.ValidTag(tag) {
			JSONError(w, http.StatusBadRequest, "INVALID_VERSION", fmt.Sprintf("%q is not a release tag (vX.Y.Z or vX.Y.Z-rc.N)", body.Version))
			return
		}
		if !updates.Newer(tag, u.Version) {
			JSONError(w, http.StatusConflict, "NOT_NEWER", fmt.Sprintf(
				"%s is not newer than the installed %s: the updater never goes back to an older version", tag, u.Version))
			return
		}
		if err := u.Request(tag); err != nil {
			if errors.Is(err, updates.ErrUpdateRunning) {
				JSONError(w, http.StatusConflict, "UPDATE_RUNNING", "An update is being installed: wait for it to finish")
				return
			}
			logger.Logger.Error().Err(err).Msg("Failed to request the update")
			JSONInternalError(w, err)
			return
		}
		JSONSuccess(w, http.StatusAccepted, UpdateRequestResponse{
			State:      updates.StateRequested,
			Tag:        tag,
			ReleaseURL: fmt.Sprintf(updates.ReleasePageURL, tag),
		})
	}
}

// handleUpdateSettings is PUT /config/updates: update_channel and auto_update, merged over the saved
// config like the priorities and the notifications (decisions/161), so the update dialog can save
// them without the folder and client checks of a full save.
func handleUpdateSettings(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PUT method is allowed")
			return
		}
		raw, ok := readPartBody(w, r)
		if !ok {
			return
		}
		var previous files.Config
		saved := savePart(server, w, "Update settings saved", func(c *files.Config) string {
			var body UpdateSettingsBody
			if err := json.Unmarshal(raw, &body); err != nil {
				return "Invalid update settings: " + err.Error()
			}
			previous = *c
			if body.UpdateChannel != nil {
				if !updates.ValidChannel(*body.UpdateChannel) {
					return `update_channel must be "" (automatic), "stable" or "pre-release"`
				}
				c.UpdateChannel = *body.UpdateChannel
			}
			if body.AutoUpdate != nil {
				c.AutoUpdate = *body.AutoUpdate
			}
			return ""
		})
		if saved {
			if cfg, err := server.FileManager.LoadConfigs(); err == nil {
				recheckUpdatesIfChanged(&previous, cfg)
			}
		}
	}
}
