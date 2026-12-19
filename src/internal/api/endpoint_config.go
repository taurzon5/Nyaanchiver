package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"github.com/taurzon5/Nyaanchiver/src/internal/updates"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func handleConfig(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			handleGetConfig(server)(w, r)
		case http.MethodPut:
			handleUpdateConfig(server)(w, r)
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and PUT methods are allowed")
		}
	}
}

func handleGetConfig(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		configs, err := server.FileManager.LoadConfigs()
		if err != nil {
			logger.Logger.Error().Err(err).Msg("Failed to load configs")
			JSONInternalError(w, err)
			return
		}

		// The qBittorrent password and API key never leave the daemon (decisions/143).
		JSONSuccess(w, http.StatusOK, configs.MaskSecrets())
	}
}

func handleUpdateConfig(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			JSONError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON format")
			return
		}
		var config files.Config
		if err := json.Unmarshal(body, &config); err != nil {
			logger.Logger.Error().Err(err).Msg("Failed to decode config JSON")
			JSONError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON format")
			return
		}
		// The keys the body carries: a books setting it doesn't carry (a tab older than the setting)
		// keeps its saved value instead of saving false or 0.
		var sent map[string]json.RawMessage
		_ = json.Unmarshal(body, &sent)

		server.configMu.Lock()
		defer server.configMu.Unlock()

		// Read before anything else: a secret sent back as the placeholder keeps its saved value, and
		// disable_seeding and the qBittorrent settings are compared with it below.
		previous, err := server.FileManager.LoadConfigs()
		if err != nil {
			logger.Logger.Error().Err(err).Msg("Failed to load configs")
			JSONInternalError(w, err)
			return
		}
		// An empty qBittorrent address is qBittorrent's default, as in config.json. Before
		// KeepSecrets, which compares it with the saved one (loaded with the same default).
		if strings.TrimSpace(config.QBittorrentURL) == "" {
			config.QBittorrentURL = files.DefaultQBittorrentURL
		}
		// "192.168.1.5:8080" means http://192.168.1.5:8080. Before KeepSecrets, which compares the
		// addresses with the saved ones (decisions/223).
		config.NormalizeURLs()
		if err := config.KeepSecrets(previous); err != nil {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		// The ranking is decoded over the saved one, as PUT /config/priorities does: a list the body
		// leaves out keeps its value. A family sent without "languages" would otherwise save null,
		// which the next load reads as a ranking stored before that criterion (decisions/233). The
		// decoder finds the key, in any capitals, as it did for config.
		var sentRanking struct {
			Priorities json.RawMessage `json:"priorities"`
		}
		_ = json.Unmarshal(body, &sentRanking)
		config.Priorities = previous.Priorities
		if sentRanking.Priorities != nil {
			if err := json.Unmarshal(sentRanking.Priorities, &config.Priorities); err != nil {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid priorities: "+err.Error())
				return
			}
		}

		// The anilist_username -> anilist_usernames migration is NOT repeated here: LoadConfigs
		// migrates once, on write (decisions/090). A body that still sends the singular
		// key is persisted and cured on the next read.

		// anilist_usernames is NOT validated: an install that only uses standalone animes
		// never configures an account (decisions/049).

		if config.CompletedAnimePath == "" {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Completed anime path is required")
			return
		}

		switch config.IncompleteFiles {
		case "", files.IncompleteFilesPart, files.IncompleteFilesInPlace:
		default:
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", `Incomplete files must be "part" or "in_place"`)
			return
		}
		switch config.EpisodeNumbering {
		case "", files.EpisodeNumberingSeason, files.EpisodeNumberingEntry:
		default:
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", `Episode numbering must be "season" or "entry"`)
			return
		}
		if msg := validateQBittorrent(&config); msg != "" {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", msg)
			return
		}
		if msg := validateShoko(&config, server.State.Shoko()); msg != "" {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", msg)
			return
		}
		if msg := validateBrowser(&config); msg != "" {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", msg)
			return
		}

		// qBittorrent writes into the library and the download folders, so each must be a folder the
		// app can write to. The library is created only when the user is setting it: a new path, or
		// no library on record yet. One on record that the save leaves as it is gets the check's own
		// test, which never creates it, and a missing one doesn't refuse the save: changing any other
		// setting while its drive is away must neither create it on the system disk (the next check
		// would read that as a swap and clear the records) nor be refused. A download folder or the
		// incomplete folder the save leaves as it is may be missing too (decisions/285).
		libraryKept := !settingLibrary(previous, &config, server.Torrents)
		if !libraryKept {
			if err := files.ProbeWritable(config.CompletedAnimePath); err != nil {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
				return
			}
		} else if err := files.CheckWritable(config.CompletedAnimePath, false); err != nil && !errors.Is(err, files.ErrLibraryMissing) {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		if msg := validateDownloadRoots(config.DownloadRoots, config.CompletedAnimePath, libraryKept, previous.DownloadRoots); msg != "" {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", msg)
			return
		}
		if config.IncompletePath != "" {
			incompleteKept := filepath.Clean(previous.IncompletePath) == filepath.Clean(config.IncompletePath)
			for _, root := range config.AllRoots() {
				err := files.ProbeIncompleteFolder(config.IncompletePath, root.Path)
				if err != nil && !(incompleteKept && errors.Is(err, fs.ErrNotExist)) {
					JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
					return
				}
			}
		}

		if config.CheckInterval <= 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Check interval must be greater than 0")
			return
		}

		if config.RecentShelfDays < 0 || config.RecentShelfDays > 30 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Recent shelf days must be between 0 (off) and 30")
			return
		}

		// max_episodes_per_anime accepts 0 = no cap, aligned with the project's other caps
		// (max_batch_torrent_size_gb, min_seeders, watched_episodes_to_keep).
		if config.MaxEpisodesPerAnime < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Max episodes per anime must be non-negative")
			return
		}

		// 0 would try no magnet at all: no episode would ever download one by one.
		if config.EpisodeRetryLimit < 1 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Episode retry limit must be at least 1")
			return
		}

		if config.WatchedEpisodesToKeep < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Watched episodes to keep must be non-negative")
			return
		}

		if config.IncompleteMinFreeDiskGB < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Incomplete folder minimum free space must be non-negative")
			return
		}

		if config.MaxConcurrentDownloads < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Max concurrent downloads must be non-negative")
			return
		}

		if config.MaxBatchTorrentSizeGB < 0 || config.MaxEpisodeTorrentSizeGB < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Torrent size limits must be non-negative")
			return
		}

		if config.MinSeeders < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Min seeders must be non-negative")
			return
		}

		if config.FiltersWhenNotStated != "" && !slices.Contains(files.NotStatedModes, config.FiltersWhenNotStated) {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "filters_when_not_stated must be one of "+strings.Join(files.NotStatedModes, ", "))
			return
		}
		for _, g := range config.KnownGroups {
			if strings.TrimSpace(g.Group) == "" {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Each known group needs a group name")
				return
			}
		}

		if config.AskFirstAboveGB < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "The ask-first size must be non-negative")
			return
		}

		if config.MaxSearchPages < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Max search pages must be non-negative")
			return
		}

		if config.NyaaRequestDelaySeconds < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Nyaa request delay must be non-negative")
			return
		}

		if _, err := logger.ParseLevel(config.LogLevel); err != nil {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		if config.LogMaxSizeMB < 0 || config.LogMaxFiles < 0 || config.LogMaxAgeDays < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Log size, file count and age must be non-negative")
			return
		}

		keepBookSettings(&config, previous, sent)
		keepUpdateSettings(&config, previous, sent)
		if !updates.ValidChannel(config.UpdateChannel) {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", `update_channel must be "" (automatic), "stable" or "pre-release"`)
			return
		}
		if err := validateBackupSettings(&config, sent); err != nil {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		// A body without book_statuses (a tab older than the setting) keeps the saved ones; an empty
		// list is "read no reading list".
		if config.BookStatuses == nil {
			config.BookStatuses = previous.BookStatuses
		}
		for _, s := range config.BookStatuses {
			switch anilist.MediaListStatus(s) {
			case anilist.MediaListStatusCurrent, anilist.MediaListStatusPlanning, anilist.MediaListStatusCompleted,
				anilist.MediaListStatusDropped, anilist.MediaListStatusPaused, anilist.MediaListStatusRepeating:
			default:
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", fmt.Sprintf("Book status %q is not one of CURRENT, PLANNING, COMPLETED, DROPPED, PAUSED, REPEATING", s))
				return
			}
		}

		// book_left_list: a body without it (a tab older than the setting) keeps the saved value.
		switch config.BookLeftList {
		case "":
			config.BookLeftList = previous.BookLeftList
		case files.BookLeftKeep, files.BookLeftDelete, files.BookLeftFollow:
		default:
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", `book_left_list must be "keep", "delete" or "follow"`)
			return
		}
		if config.BookSearchBudget < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "book_search_budget must be 0 or more")
			return
		}
		for kind, gb := range config.BookMaxPackGB {
			if (kind != "manga" && kind != "light_novel") || gb <= 0 {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "book_max_pack_gb takes manga and light_novel, each above 0 GiB")
				return
			}
		}
		for kind, formats := range config.BookFormats {
			if (kind != "manga" && kind != "light_novel") || len(formats) == 0 {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "book_formats takes manga and light_novel, each with at least one format")
				return
			}
		}
		if msg := validateBookScan(&config); msg != "" {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", msg)
			return
		}

		// Saved in the fallback order; a body without them (a tab older than the setting) saves
		// English-translated, the default (decisions/180).
		if err := config.NyaaSections.Validate(); err != nil {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		config.NyaaSections = config.NyaaSections.Normalized()

		if msg := config.ValidateProcurement(); msg != "" {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", msg)
			return
		}

		// A download custom list names its AniList account: a bare list name would match a list of
		// the same name on every account.
		for _, src := range config.DownloadCustomLists {
			user, ok := strings.CutPrefix(src.Account, "anilist:")
			if !ok || strings.TrimSpace(user) == "" || strings.TrimSpace(src.CustomList) == "" {
				JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", `Each download custom list needs an AniList account ("anilist:<username>") and a custom_list name`)
				return
			}
		}

		if config.MinFreeDiskGB < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Min free disk space must be non-negative")
			return
		}

		if config.Notifications.BatchWindowSeconds < 0 {
			JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Notification batch window must be non-negative")
			return
		}

		if err := server.FileManager.SaveConfigs(&config); err != nil {
			logger.Logger.Error().Err(err).Msg("Failed to save configs")
			JSONInternalError(w, err)
			return
		}
		server.State.Shoko().ConfigChanged()
		recheckUpdatesIfChanged(previous, &config)
		// A new library path is the user picking that folder: one that isn't the library on record is
		// adopted, as a folder on a new path always replaced the library (decisions/290). Left as it
		// is, the path the user just chose would be held as not theirs.
		if server.Torrents != nil && !libraryKept && filepath.Clean(previous.CompletedAnimePath) != filepath.Clean(config.CompletedAnimePath) &&
			server.Torrents.LibraryForeign(config.CompletedAnimePath) {
			if err := server.Torrents.AdoptLibrary(config.CompletedAnimePath); err != nil && !errors.Is(err, torrents.ErrLibraryNotHeld) {
				logger.Logger.Warn().Err(err).Str("path", config.CompletedAnimePath).Msg("Failed to make the new library folder the library on record")
			}
		}

		// Apply the limit immediately: without this, lowering concurrent downloads would
		// only take effect on the next check pass (10 min by default), which reads as
		// the field not working.
		if server.Torrents != nil {
			server.Torrents.SetMaxActiveDownloads(config.MaxConcurrentDownloads)
			// Same for disable_seeding: qBittorrent applies the upload floor on Ensure, and waiting for
			// the next pass would keep uploading for up to check_interval after it was turned on. Only
			// when it changed: Ensure here would also apply a download path change, which is the
			// pass's job. An incomplete config has no connection yet; the first pass makes it.
			server.Torrents.SetUploadDisabled(config.DisableSeeding)
			// qBittorrent reads these two on Ensure too: its upload floor and whether it sets its queue.
			qbitChanged := previous != nil && (previous.QBittorrentDisableSeedingUploadKiB != config.QBittorrentDisableSeedingUploadKiB ||
				previous.QBittorrentManageSettings != config.QBittorrentManageSettings)
			if path := config.CompletedAnimePath; path != "" && (previous == nil || previous.DisableSeeding != config.DisableSeeding || qbitChanged) {
				if _, err := server.Torrents.Ensure(path); err != nil {
					logger.Logger.Warn().Err(err).Msg("Failed to apply disable_seeding to the torrent session; the next pass retries")
				}
			}
		}

		// The sweep hour, the budget and the windows apply now, not at the scheduler's next wake.
		daemon.WakeSweepScheduler()
		daemon.WakeSearchQueue()

		JSONSuccess(w, http.StatusOK, map[string]any{"message": "Configuration updated successfully"})
	}
}

// handleUpdatePriorities is PUT /config/priorities: it writes the priority lists and nothing else,
// so the Priorities page doesn't run the folder probes, the download-folder checks or the
// qBittorrent and Shoko checks of a full PUT /config (a drive unplugged elsewhere would refuse a
// fansub reorder). The lists go to the nyaa package on the next LoadConfigs, as after a full save.
func handleUpdatePriorities(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PUT method is allowed")
			return
		}
		body, ok := readPartBody(w, r)
		if !ok {
			return
		}
		savePart(server, w, "Priorities updated successfully", func(c *files.Config) string {
			// Over the saved lists: a list the body leaves out keeps its value.
			merged := c.Priorities
			if err := json.Unmarshal(body, &merged); err != nil {
				return "Invalid priorities: " + err.Error()
			}
			c.Priorities = merged
			return ""
		})
	}
}

// handleUpdateNotifications is PUT /config/notifications: the webhooks and the batch window, and
// nothing else, for the same reason as handleUpdatePriorities.
func handleUpdateNotifications(server *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PUT method is allowed")
			return
		}
		body, ok := readPartBody(w, r)
		if !ok {
			return
		}
		savePart(server, w, "Notifications updated successfully", func(c *files.Config) string {
			// Over the saved settings, as for the priorities. A null webhooks list is an empty one:
			// the Notifications page reads it as a list.
			merged := c.Notifications
			if err := json.Unmarshal(body, &merged); err != nil {
				return "Invalid notifications: " + err.Error()
			}
			if merged.Webhooks == nil {
				merged.Webhooks = []files.WebhookPreset{}
			}
			for i := range merged.Webhooks { // a scheme for one typed without (decisions/223)
				merged.Webhooks[i].URL = files.WithScheme(merged.Webhooks[i].URL)
			}
			if merged.BatchWindowSeconds < 0 {
				return "Notification batch window must be non-negative"
			}
			c.Notifications = merged
			return ""
		})
	}
}

// readPartBody reads a partial PUT's body and checks it is a JSON object, before the lock.
func readPartBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	var body json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) == 0 || body[0] != '{' {
		JSONError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON format: send a JSON object")
		return nil, false
	}
	return body, true
}

// savePart reads the saved config, lets change write one part of it (or refuse with a validation
// message), and saves it, under the same lock as PUT /config so neither drops the other's write.
// It runs none of PUT /config's checks on purpose (decisions/161). It reports whether it saved.
func savePart(server *Server, w http.ResponseWriter, done string, change func(*files.Config) string) bool {
	server.configMu.Lock()
	defer server.configMu.Unlock()
	config, err := server.FileManager.LoadConfigs()
	if err != nil {
		JSONInternalError(w, err)
		return false
	}
	if msg := change(config); msg != "" {
		JSONError(w, http.StatusBadRequest, "VALIDATION_ERROR", msg)
		return false
	}
	if err := server.FileManager.SaveConfigs(config); err != nil {
		logger.Logger.Error().Err(err).Msg("Failed to save configs")
		JSONInternalError(w, err)
		return false
	}
	server.State.Shoko().ConfigChanged()
	JSONSuccess(w, http.StatusOK, map[string]string{"message": done})
	return true
}

// validateShoko, while Shoko is on: signed in (the sign-in sets shoko_url and shoko_api_key; POST
// /shoko/login) and a refresh of at least an hour. Off, nothing is checked, as for the other
// features' fields. The Shoko path map is checked as qBittorrent's is. With a download folder in
// one of Shoko's import folders as last read (direct mode only, as download folders are), Shoko
// must never see a half-written file: Shoko imports only video extensions, so ".part" names. The
// incomplete folder doesn't do: qBittorrent moves a staged torrent in under its final names, a file
// partly there while it copies (decisions/145), so such a folder gets ".part" names only
// (decisions/152).
func validateShoko(c *files.Config, svc *daemon.ShokoService) string {
	if c.ShokoFullResyncDays < 0 {
		return "Shoko's full resync must be 0 (never) or more days"
	}
	if msg := validateShokoPathMap(c.ShokoPathMap); msg != "" {
		return msg
	}
	if !c.ShokoEnabled {
		return ""
	}
	if strings.TrimSpace(c.ShokoURL) == "" || c.ShokoAPIKey == "" {
		return "Sign in to Shoko before turning it on"
	}
	if c.ShokoRefreshHours < 1 {
		return "Shoko's refresh must be at least 1 hour"
	}
	// A download folder that is one of Shoko's import folders, as last read from Shoko: Shoko must
	// never see a half-written file there (decisions/152).
	for _, r := range c.Roots() {
		if _, ok := svc.ShokoFolder(c, r.Path); !ok {
			continue
		}
		if strings.TrimSpace(c.IncompletePath) != "" {
			return fmt.Sprintf("Download folder %q is one of Shoko's folders: it can't use an incomplete download folder, since qBittorrent moves the files in under their final names and Shoko could see a half-copied file", r.Name)
		}
		if c.IncompleteFiles == files.IncompleteFilesInPlace {
			return fmt.Sprintf(`Download folder %q is one of Shoko's folders: it needs incomplete files "part", so Shoko never sees a half-written file`, r.Name)
		}
	}
	return ""
}

// validateShokoPathMap: each entry has two absolute folders (Shoko's may be a Windows path), and
// no folder is listed twice or inside another on the same side, as for qBittorrent's map.
func validateShokoPathMap(maps []files.ShokoPathMapping) string {
	for i, m := range maps {
		if !filepath.IsAbs(m.App) || !isAbsAnyOS(m.Shoko) {
			return "Every Shoko path map entry needs two absolute folders (app and shoko)"
		}
		for _, other := range maps[:i] {
			if nestedOrSame(m.App, other.App) || nestedOrSame(m.Shoko, other.Shoko) {
				return "The Shoko path map lists the same folder twice, or one inside another"
			}
		}
	}
	return ""
}

// keepUpdateSettings keeps the saved update_channel and auto_update when the body leaves them out (a
// tab older than the settings), as keepBookSettings does: otherwise such a save would put the channel
// back to automatic and turn auto-update off.
func keepUpdateSettings(config, previous *files.Config, sent map[string]json.RawMessage) {
	if sent == nil {
		return
	}
	if _, ok := sent["update_channel"]; !ok {
		config.UpdateChannel = previous.UpdateChannel
	}
	if _, ok := sent["auto_update"]; !ok {
		config.AutoUpdate = previous.AutoUpdate
	}
}

// recheckUpdatesIfChanged checks for updates at once when the channel changed or the check was
// turned back on, so the badge and GET /update follow the new setting without waiting a day.
func recheckUpdatesIfChanged(previous, saved *files.Config) {
	if previous == nil {
		return
	}
	if previous.UpdateChannel != saved.UpdateChannel || (!previous.CheckForUpdates && saved.CheckForUpdates) {
		updates.Recheck()
	}
}

// keepBookSettings keeps the saved books settings the body doesn't carry: a page older than them
// would otherwise save each as false, 0 or empty, books off among them (decisions/232).
func keepBookSettings(config, previous *files.Config, sent map[string]json.RawMessage) {
	if sent == nil {
		return
	}
	absent := func(key string) bool { _, ok := sent[key]; return !ok }
	if absent("books_enabled") {
		config.BooksEnabled = previous.BooksEnabled
	}
	if absent("book_read_volumes") {
		config.BookReadVolumes = previous.BookReadVolumes
	}
	if absent("book_count_existing") {
		config.BookCountExisting = previous.BookCountExisting
	}
	if absent("book_search_queue") {
		config.BookSearchQueue = previous.BookSearchQueue
	}
	if absent("book_sweep_literature") {
		config.BookSweepLiterature = previous.BookSweepLiterature
	}
	if absent("book_search_budget") {
		config.BookSearchBudget = previous.BookSearchBudget
	}
	if absent("book_formats") {
		config.BookFormats = previous.BookFormats
	}
	if absent("book_max_pack_gb") {
		config.BookMaxPackGB = previous.BookMaxPackGB
	}
	if absent("books_hand_downloads") {
		config.BooksHandDownloads = previous.BooksHandDownloads
	}
	if absent("book_daily_scan") {
		config.BookDailyScan = previous.BookDailyScan
	}
	if absent("book_scan_kinds") {
		config.BookScanKinds = previous.BookScanKinds
	}
	if absent("book_scan_formats") {
		config.BookScanFormats = previous.BookScanFormats
	}
	if absent("book_scan_min_mb") {
		config.BookScanMinMB = previous.BookScanMinMB
	}
	if absent("book_scan_max_mb") {
		config.BookScanMaxMB = previous.BookScanMaxMB
	}
	if absent("book_scan_official_only") {
		config.BookScanOfficialOnly = previous.BookScanOfficialOnly
	}
	if absent("book_scan_exclude") {
		config.BookScanExclude = previous.BookScanExclude
	}
	if absent("book_scan_unmatched") {
		config.BookScanUnmatched = previous.BookScanUnmatched
	}
	if absent("book_scan_anilist") {
		config.BookScanAniList = previous.BookScanAniList
	}
	if absent("book_scan_details") {
		config.BookScanDetails = previous.BookScanDetails
	}
	// The backup settings (decisions/261): a tab older than them would otherwise turn backups off.
	if absent("backup_enabled") {
		config.BackupEnabled = previous.BackupEnabled
	}
	if absent("backup_interval_hours") {
		config.BackupIntervalHours = previous.BackupIntervalHours
	}
	if absent("backup_keep") {
		config.BackupKeep = previous.BackupKeep
	}
	if absent("backup_folder") {
		config.BackupFolder = previous.BackupFolder
	}
}

// validateBackupSettings checks the backup_* fields a config save sends (decisions/261); a field it
// leaves out keeps its saved value, checked when it was saved.
func validateBackupSettings(config *files.Config, sent map[string]json.RawMessage) error {
	has := func(key string) bool { _, ok := sent[key]; return sent == nil || ok }
	// 0 (a body from before the setting, decoded whole) is the default interval, not an error.
	if config.BackupIntervalHours == 0 {
		config.BackupIntervalHours = files.DefaultConfig().BackupIntervalHours
	}
	if has("backup_interval_hours") && config.BackupIntervalHours < 1 {
		return fmt.Errorf("backup_interval_hours must be at least 1")
	}
	if has("backup_keep") && config.BackupKeep < 0 {
		return fmt.Errorf("backup_keep must be 0 (keep every backup) or more")
	}
	if f := strings.TrimSpace(config.BackupFolder); has("backup_folder") && f != "" && !filepath.IsAbs(f) {
		return fmt.Errorf("backup_folder must be an absolute path, or empty for the data folder's backups folder")
	}
	return nil
}

// settingLibrary reports whether a full config save sets the library, so it may create the folder:
// the path changed, or no library is on record yet (a first save, or no backend to ask), as the
// check creates it only on a first run (decisions/276, decisions/285).
func settingLibrary(previous, config *files.Config, backend torrents.TorrentBackend) bool {
	if previous == nil || filepath.Clean(previous.CompletedAnimePath) != filepath.Clean(config.CompletedAnimePath) {
		return true
	}
	return backend == nil || !backend.LibraryOnRecord()
}

// validateDownloadRoots checks download_roots, direct mode's several download folders
// (decisions/154): names unique and not empty, paths absolute, distinct, not inside one another,
// existing and writable. A kind is anime or books, and a books folder is neither the library nor
// inside it nor around it: a media server scanning the library would read Manga/ as a show
// (decisions/228). Empty is one root, the library. "" when valid.
//
// libraryKept says the save leaves an on-record library as it is: the library's own row then gets
// the library's rule, not this one's, or a save with its drive away would still be refused when the
// library is one of the folders. saved are the download folders on record: one the save leaves at
// its path may be missing, its drive away, and is neither created nor refused (decisions/285).
func validateDownloadRoots(roots []files.DownloadRoot, library string, libraryKept bool, saved []files.DownloadRoot) string {
	kept := make(map[string]bool, len(saved))
	for _, r := range saved {
		if filepath.IsAbs(r.Path) {
			kept[filepath.Clean(r.Path)] = true
		}
	}
	names := map[string]bool{}
	for i, r := range roots {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			return "Every download folder needs a name"
		}
		if r.Kind != "" && r.Kind != files.RootKindAnime && r.Kind != files.RootKindBooks {
			return fmt.Sprintf("Download folder %q: the kind must be anime or books", name)
		}
		// What a books folder holds and how it lays out its series (decisions/295). Both kinds is
		// saved as none listed, which means both.
		if !r.IsBooks() && (len(r.BookKinds) > 0 || r.Layout != "") {
			return fmt.Sprintf("Download folder %q: book_kinds and layout are for books folders", name)
		}
		var bookKinds []string
		for _, k := range r.BookKinds {
			if k != nyaa.BookFileManga && k != nyaa.BookFileLightNovel {
				return fmt.Sprintf("Books folder %q: book_kinds takes \"manga\" and \"light_novel\"", name)
			}
			if !slices.Contains(bookKinds, k) {
				bookKinds = append(bookKinds, k)
			}
		}
		if len(bookKinds) == 2 {
			bookKinds = nil
		}
		roots[i].BookKinds = bookKinds
		if r.Layout != files.RootLayoutKindFolders && r.Layout != files.RootLayoutFlat {
			return fmt.Sprintf("Books folder %q: layout must be \"flat\" or left out", name)
		}
		// Flat takes one kind: a manga and a light novel of the same name would share a series
		// folder, and each count the other's files as its volumes (decisions/295).
		if r.Layout == files.RootLayoutFlat && len(bookKinds) != 1 {
			return fmt.Sprintf("Books folder %q: a flat folder takes one kind, manga or light_novel, in book_kinds", name)
		}
		// While no anime folder is listed, the library is a root of that name, and RootNamed would
		// find it before the books folder (decisions/228).
		if r.IsBooks() && name == files.LibraryRootName {
			return fmt.Sprintf("Books folder %q: %q is the anime library's name, give books another", name, files.LibraryRootName)
		}
		if r.IsBooks() && strings.TrimSpace(library) != "" && filepath.IsAbs(r.Path) {
			lib, clean := filepath.Clean(library), filepath.Clean(r.Path)
			if rel, err := filepath.Rel(lib, clean); err == nil && !strings.HasPrefix(rel, "..") {
				return fmt.Sprintf("Books folder %q is the library or inside it: give books a folder of their own", name)
			}
			if rel, err := filepath.Rel(clean, lib); err == nil && !strings.HasPrefix(rel, "..") {
				return fmt.Sprintf("Books folder %q holds the library: give books a folder of their own", name)
			}
		}
		if names[name] {
			return fmt.Sprintf("Two download folders are named %q", name)
		}
		names[name] = true
		if !filepath.IsAbs(r.Path) {
			return fmt.Sprintf("Download folder %q must be an absolute path", name)
		}
		if r.MinFreeGB != nil && *r.MinFreeGB < 0 {
			return fmt.Sprintf("Download folder %q: the free space to keep must be 0 or more GiB", name)
		}
		clean := filepath.Clean(r.Path)
		for _, other := range roots[:i] {
			o := filepath.Clean(other.Path)
			if o == clean {
				return fmt.Sprintf("Download folders %q and %q are the same folder", other.Name, name)
			}
			if rel, err := filepath.Rel(o, clean); err == nil && !strings.HasPrefix(rel, "..") {
				return fmt.Sprintf("Download folder %q is inside %q", name, other.Name)
			}
			if rel, err := filepath.Rel(clean, o); err == nil && !strings.HasPrefix(rel, "..") {
				return fmt.Sprintf("Download folder %q is inside %q", other.Name, name)
			}
		}
		// The library's own row, left as it is: the library's rule. Checked without being created, and
		// a missing one doesn't refuse the save (decisions/285).
		if libraryKept && strings.TrimSpace(library) != "" && clean == filepath.Clean(library) {
			if err := files.CheckWritable(r.Path, false); err != nil && !errors.Is(err, files.ErrLibraryMissing) {
				return fmt.Sprintf("Download folder %q: %v", name, err)
			}
			continue
		}
		// Never created: a drive that isn't mounted would otherwise fill the disk its mount point
		// sits on, as for the incomplete folder (decisions/141). One on record left at its path may
		// be missing: the poll holds its torrents until it is back (decisions/154, decisions/285).
		info, err := os.Stat(r.Path)
		if kept[clean] && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() {
			return fmt.Sprintf("Download folder %q (%s) must be an existing folder", name, r.Path)
		}
		if err := files.ProbeWritable(r.Path); err != nil {
			return fmt.Sprintf("Download folder %q: %v", name, err)
		}
	}
	return ""
}

// validateQBittorrent checks the qBittorrent settings: the app's only client, so its address is
// required (decisions/021). "" when valid.
func validateQBittorrent(c *files.Config) string {
	if msg := validatePathMap(c.QBittorrentPathMap); msg != "" {
		return msg
	}
	// 0 would be unlimited in qBittorrent (decisions/144). Only while disable_seeding is on, the
	// one time the value is used and the settings page shows it.
	if c.DisableSeeding && c.QBittorrentDisableSeedingUploadKiB < 1 {
		return "The upload limit for disable seeding with qBittorrent must be at least 1 KiB/s"
	}
	u, err := url.Parse(strings.TrimSpace(c.QBittorrentURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "qBittorrent URL must be an http(s) address, like http://127.0.0.1:8080"
	}
	if len(c.QBittorrentPathMap) > 0 && !underAnyMapping(c.CompletedAnimePath, c.QBittorrentPathMap) {
		return "The library folder is not under any app folder of the qBittorrent path map"
	}
	// Each download folder is a torrent's save path in qBittorrent (decisions/154).
	if len(c.QBittorrentPathMap) > 0 {
		for _, r := range c.AllRoots() {
			if !underAnyMapping(r.Path, c.QBittorrentPathMap) {
				return fmt.Sprintf("Download folder %q is not under any app folder of the qBittorrent path map", r.Name)
			}
		}
	}
	// qBittorrent downloads staged torrents there itself (decisions/145).
	if staging := c.StagingPath(); staging != "" && len(c.QBittorrentPathMap) > 0 && !underAnyMapping(staging, c.QBittorrentPathMap) {
		return "The incomplete download folder is not under any app folder of the qBittorrent path map"
	}
	return ""
}

// validatePathMap: both sides absolute, and no folder listed twice or inside another on the same
// side — the translation takes the longest prefix, and an overlap would make it ambiguous.
func validatePathMap(maps []files.PathMapping) string {
	for i, m := range maps {
		if !filepath.IsAbs(m.App) || !isAbsAnyOS(m.QBittorrent) {
			return "Every qBittorrent path map entry needs two absolute folders (app and qbittorrent)"
		}
		for _, other := range maps[:i] {
			if nestedOrSame(m.App, other.App) || nestedOrSame(m.QBittorrent, other.QBittorrent) {
				return "The qBittorrent path map lists the same folder twice, or one inside another"
			}
		}
	}
	return ""
}

// isAbsAnyOS accepts an absolute path of either OS: qBittorrent may run on another machine.
func isAbsAnyOS(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) ||
		(len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/'))
}

func nestedOrSame(a, b string) bool {
	a, b = strings.TrimRight(a, `/\`), strings.TrimRight(b, `/\`)
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") ||
		strings.HasPrefix(a, b+`\`) || strings.HasPrefix(b, a+`\`)
}

func underAnyMapping(path string, maps []files.PathMapping) bool {
	for _, m := range maps {
		if nestedOrSame(path, m.App) && len(strings.TrimRight(path, `/\`)) >= len(strings.TrimRight(m.App, `/\`)) {
			return true
		}
	}
	return false
}

// validateBrowser checks the in-app browser's settings. "" when valid. An empty access mode is
// the default, random.
func validateBrowser(c *files.Config) string {
	switch c.BrowserAccess {
	case "":
		c.BrowserAccess = files.BrowserAccessRandom
	case files.BrowserAccessRandom, files.BrowserAccessPassword, files.BrowserAccessNone:
	default:
		return `Browser access must be "random", "password" or "none"`
	}
	if c.BrowserQuality == "" {
		c.BrowserQuality = "high"
	} else if !slices.Contains(files.BrowserQualities, c.BrowserQuality) {
		return `Browser picture quality must be "medium", "high", "extreme" or "lossless"`
	}
	if c.BrowserIdleStopMinutes < 0 {
		return "The browser's idle stop must be 0 (never) or more minutes"
	}
	if c.BrowserGatheredDays < 0 {
		return "Gathered links must be kept 0 (until cleared) or more days"
	}
	if c.BrowserAccess == files.BrowserAccessPassword && c.BrowserPassword == "" {
		return "Type a password for the browser, or pick another access mode"
	}
	if c.BrowserLAN {
		if c.BrowserAccess != files.BrowserAccessPassword {
			return "Opening the browser on the LAN needs your own password (access mode \"password\")"
		}
		if c.BrowserLANPort < 1024 || c.BrowserLANPort > 65535 {
			return "The browser's LAN port must be between 1024 and 65535"
		}
	}
	return ""
}

// validateBookScan checks the daily book scan's filters and tidies them: kinds known, formats
// lower case without a dot, sizes not negative and in order, excluded words trimmed. It returns
// the message of the first problem, "" when they are fine.
func validateBookScan(config *files.Config) string {
	var kinds []string
	for _, k := range config.BookScanKinds {
		if k != nyaa.BookFileManga && k != nyaa.BookFileLightNovel {
			return `book_scan_kinds takes "manga" and "light_novel"`
		}
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	config.BookScanKinds = kinds
	var formats []string
	for _, f := range config.BookScanFormats {
		f = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(f), "."))
		if f == "" || strings.ContainsFunc(f, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
			return "book_scan_formats takes file extensions such as cbz or epub"
		}
		if !slices.Contains(formats, f) {
			formats = append(formats, f)
		}
	}
	config.BookScanFormats = formats
	if config.BookScanMinMB < 0 || config.BookScanMaxMB < 0 {
		return "book_scan_min_mb and book_scan_max_mb must be 0 or more"
	}
	if config.BookScanMaxMB > 0 && config.BookScanMinMB > config.BookScanMaxMB {
		return "book_scan_min_mb must not be above book_scan_max_mb"
	}
	var words []string
	for _, w := range config.BookScanExclude {
		if w = strings.TrimSpace(w); w != "" && !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	config.BookScanExclude = words
	return ""
}
