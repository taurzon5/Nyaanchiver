package api

import (
	"context"
	"github.com/taurzon5/Nyaanchiver/src/internal/auth"
	"github.com/taurzon5/Nyaanchiver/src/internal/backup"
	"github.com/taurzon5/Nyaanchiver/src/internal/browser"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/frontend"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"github.com/taurzon5/Nyaanchiver/src/internal/updates"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"
)

// FileManagerInterface defines the interface for file management operations
// This interface matches daemon.FileManagerInterface
type FileManagerInterface interface {
	LoadConfigs() (*files.Config, error)
	SaveConfigs(config *files.Config) error
	LoadSavedEpisodes() ([]files.EpisodeStruct, error)
	SaveEpisodesToFile(episodes []files.EpisodeStruct) error
	UpsertEpisodes(episodes []files.EpisodeStruct) error
	RekeyAnimeIDs(mediaByEntry map[int]int) (int, error)
	DropMigrationCopies(mediaByEntry map[int]int) (int, error)
	AnimeIDsAreMediaIDs() (bool, error)
	DeleteEpisodesFromFile(keys []files.EpisodeKey) error
	DeleteEmptyFolders(completedAnimeSaveFolder string) error
	LoadBlockedEpisodes() ([]files.EpisodeKey, error)
	BlockEpisode(key files.EpisodeKey) error
	UnblockEpisode(key files.EpisodeKey) error
	UnmanageEpisode(key files.EpisodeKey) error
	LoadAllAnimeSettings() (map[int]files.AnimeSettings, error)
	LoadAnimeSettings(animeID int) (*files.AnimeSettings, error)
	UpdateAnimeSettings(animeID int, change func(*files.AnimeSettings) bool) (files.AnimeSettings, error)
	LoadStandaloneAnimes() ([]int, error)
	AddStandaloneAnime(mediaID int) error
	RemoveStandaloneAnime(mediaID int) error
}

type Server struct {
	http.Server
	State         *daemon.State
	FileManager   FileManagerInterface
	StartLoopFunc func(daemon.StartLoopPayload) *daemon.LoopControl
	WSManager     *WebSocketManager
	JobQueue      *daemon.JobQueue
	Torrents      torrents.TorrentBackend
	Librarian     files.Librarian
	// DataDir is where the diagnostics endpoints read the bug report files from. Empty (tests that
	// don't set it) means no pending crash and no bundle.
	DataDir string
	// Browser runs the in-app browser and Gathered keeps what its add-on reports; nil (tests that
	// don't set them) answers 503 BROWSER_UNAVAILABLE.
	Browser  *browser.Manager
	Gathered *browser.Store
	// Auth is the login (decisions/234). nil (tests that don't set it) leaves every route open
	// but still refuses changes sent from another site's page.
	Auth *auth.Store
	// Backups makes and restores the backups (decisions/261); nil answers 503 BACKUPS_UNAVAILABLE.
	Backups *backup.Manager
	// Updater is the built-in updater's daemon side (decisions/280); nil answers 503
	// UPDATER_UNAVAILABLE.
	Updater *updates.Installer

	mu                 sync.Mutex
	currentLoopControl *daemon.LoopControl

	// configMu serializes the writes of config.json: PUT /config, the partial PUTs of
	// /config/priorities and /config/notifications, and the Shoko sign-in each read, change and
	// save, so two at once would drop one of the changes (decisions/161).
	configMu sync.Mutex

	// checks tracks the manual-verification goroutines started by handleCheck. The endpoint
	// is fire-and-forget by design, so production never waits on it — the tests do
	// (waitForChecks). A verification that outlives its test keeps calling into package-level
	// globals the next test is busy replacing (anilist's httpDo swap, the logger), and it
	// keeps hitting the network and the real disk; -race then reports the collision against
	// whichever test happens to run next, far from the one that actually leaked it.
	checks sync.WaitGroup
}

func NewServer(port string, state *daemon.State, fileManager FileManagerInterface, startLoopFunc func(daemon.StartLoopPayload) *daemon.LoopControl) *Server {
	wsManager := NewWebSocketManager()

	// Set state getter for WebSocket manager
	wsManager.SetStateGetter(func() (daemon.Status, time.Time, bool) {
		return state.GetAll()
	})

	server := &Server{
		State:         state,
		FileManager:   fileManager,
		StartLoopFunc: startLoopFunc,
		WSManager:     wsManager,
	}

	server.Server = http.Server{
		Addr:    port,
		Handler: nil, // Will be configured in SetupRoutes
	}

	return server
}

func (s *Server) SetupRoutes() *http.ServeMux {
	mux := http.NewServeMux()

	// API routes - apply JSON middleware only to API routes
	apiMux := http.NewServeMux()
	apiMux.HandleFunc("/api/v1/health", handleHealth(s))
	apiMux.HandleFunc("/api/v1/auth/status", handleAuthStatus(s))
	apiMux.HandleFunc("/api/v1/auth/login", handleAuthLogin(s))
	apiMux.HandleFunc("/api/v1/auth/logout", handleAuthLogout(s))
	apiMux.HandleFunc("/api/v1/auth/setup", handleAuthSetup(s))
	apiMux.HandleFunc("/api/v1/auth/password", handleAuthPassword(s))
	apiMux.HandleFunc("/api/v1/auth/settings", handleAuthSettings(s))
	apiMux.HandleFunc("/api/v1/auth/api-key", handleAuthAPIKey(s))
	apiMux.HandleFunc("/api/v1/backups", handleBackups(s))
	apiMux.HandleFunc("/api/v1/backups/{name}/download", handleBackupDownload(s))
	apiMux.HandleFunc("/api/v1/backups/{name}/restore-settings", handleBackupRestoreSettings(s))
	// Recovery is a run of its own (RecoveryRoutes); in a normal run it is never active.
	apiMux.HandleFunc("/api/v1/recovery", handleRecoveryInactive())
	apiMux.HandleFunc("/api/v1/status", handleStatus(s))
	apiMux.HandleFunc("/api/v1/last-check", handleLastCheck(s))
	apiMux.HandleFunc("/api/v1/config", handleConfig(s))
	apiMux.HandleFunc("/api/v1/config/priorities/defaults", handlePriorityDefaults(s))
	apiMux.HandleFunc("/api/v1/config/priorities", handleUpdatePriorities(s))
	apiMux.HandleFunc("/api/v1/config/notifications", handleUpdateNotifications(s))
	apiMux.HandleFunc("/api/v1/config/updates", handleUpdateSettings(s))
	apiMux.HandleFunc("/api/v1/update", handleUpdate(s))
	apiMux.HandleFunc("/api/v1/animes", handleAnimes(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes", handleAnimeEpisodes(s))
	apiMux.HandleFunc("/api/v1/shoko/login", handleShokoLogin(s))
	apiMux.HandleFunc("/api/v1/shoko/status", handleShokoStatus(s))
	apiMux.HandleFunc("/api/v1/shoko/sync", handleShokoSync(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes/{episodeNumber}/download", handleDownloadEpisode(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes/{episodeNumber}/redownload", handleRedownloadEpisode(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes/{episodeNumber}/release", handleReleaseEpisode(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes/{episodeNumber}/replace", handleReplaceEpisodeWithMagnet(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes/{episodeNumber}/find-again", handleFindAgainEpisode(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes/{episodeNumber}/get-now", handleGetEpisodeNow(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes/{episodeNumber}/torrent-candidates", handleEpisodeTorrentCandidates(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes/{episodeNumber}", handleDeleteEpisode(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes/batch-delete", handleBatchDeleteEpisodes(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/episodes/batch-redownload", handleBatchRedownloadEpisodes(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/replace", handleReplaceAnimeWithMagnet(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/find-again", handleFindAgainAnime(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/settings", handleAnimeSettings(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/aliases", handleAnimeAliases(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/queue", handleAnimeQueue(s))
	apiMux.HandleFunc("/api/v1/queues", handleQueues(s))
	apiMux.HandleFunc("/api/v1/queues/order", handleQueueOrder(s))
	apiMux.HandleFunc("/api/v1/queues/{id}", handleQueue(s))
	apiMux.HandleFunc("/api/v1/queues/{id}/priorities", handleQueuePriorities(s))
	apiMux.HandleFunc("/api/v1/queues/{id}/nyaa-sections", handleQueueNyaaSections(s))
	apiMux.HandleFunc("/api/v1/queues/{id}/right-away", handleQueueRightAway(s))
	apiMux.HandleFunc("/api/v1/queues/{id}/limits", handleQueueLimits(s))
	apiMux.HandleFunc("/api/v1/lists", handleLists(s))
	apiMux.HandleFunc("/api/v1/lists/{id}", handleList(s))
	apiMux.HandleFunc("/api/v1/filters", handleFilters(s))
	apiMux.HandleFunc("/api/v1/filters/{id}", handleFilter(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/filters", handleAnimeFilters(s))
	apiMux.HandleFunc("/api/v1/queues/{id}/op-ed", handleQueueOPED(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/op-ed", handleAnimeOPED(s))
	apiMux.HandleFunc("/api/v1/sweep", handleSweep(s))
	apiMux.HandleFunc("/api/v1/search-queue", handleSearchQueue(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/releases", handleAnimeReleases(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/debug", handleAnimeDebug(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/torrent-candidates", handleTorrentCandidates(s))
	apiMux.HandleFunc("/api/v1/animes/{id}/torrent-candidates/{nyaaId}", handleTorrentCandidateDetail(s))
	apiMux.HandleFunc("/api/v1/anilist/search", handleAniListSearch(s))
	apiMux.HandleFunc("/api/v1/books", handleBooks(s))
	apiMux.HandleFunc("/api/v1/books/search", handleBookSearch(s))
	apiMux.HandleFunc("/api/v1/books/daily", handleBookDaily(s))
	apiMux.HandleFunc("/api/v1/books/past-scan", handleBookPastScan(s))
	apiMux.HandleFunc("/api/v1/books/past-scan/stop", handleBookPastScanStop(s))
	apiMux.HandleFunc("/api/v1/books/{id}", handleBook(s))
	apiMux.HandleFunc("/api/v1/books/{id}/settings", handleBookSettings(s))
	apiMux.HandleFunc("/api/v1/books/{id}/candidates", handleBookCandidates(s))
	apiMux.HandleFunc("/api/v1/books/{id}/candidates/{nyaaId}", handleBookCandidateFiles(s))
	apiMux.HandleFunc("/api/v1/books/{id}/download", handleBookDownload(s))
	apiMux.HandleFunc("/api/v1/books/{id}/get-now", handleBookGetNow(s))
	apiMux.HandleFunc("/api/v1/animes/{id}", handleAnimeDelete(s))
	apiMux.HandleFunc("/api/v1/blacklist", handleBlacklist(s))
	apiMux.HandleFunc("/api/v1/blacklist/{id}", handleBlacklistRemove(s))
	apiMux.HandleFunc("/api/v1/reviews", handleReviews(s))
	apiMux.HandleFunc("/api/v1/reviews/rejections", handleReviewRejection(s))
	apiMux.HandleFunc("/api/v1/reviews/{id}/accept", handleReviewAccept(s))
	apiMux.HandleFunc("/api/v1/reviews/{id}/reject", handleReviewReject(s))
	apiMux.HandleFunc("/api/v1/found-files", handleFoundFiles(s))
	apiMux.HandleFunc("/api/v1/found-files/scan", handleFoundScan(s))
	apiMux.HandleFunc("/api/v1/found-files/{id}/anime", handleFoundAnime(s))
	apiMux.HandleFunc("/api/v1/found-files/{id}/torrent", handleFoundTorrent(s))
	apiMux.HandleFunc("/api/v1/found-files/{id}/retry", handleFoundRetry(s))
	apiMux.HandleFunc("/api/v1/found-files/{id}", handleFoundForget(s))
	apiMux.HandleFunc("/api/v1/standalone-animes", handleStandaloneAnimeAdd(s))
	apiMux.HandleFunc("/api/v1/standalone-animes/{id}", handleStandaloneAnimeRemove(s))
	apiMux.HandleFunc("/api/v1/check", handleCheck(s))
	apiMux.HandleFunc("/api/v1/library/adopt", handleLibraryAdopt(s))
	apiMux.HandleFunc("/api/v1/daemon/start", handleDaemonStart(s))
	apiMux.HandleFunc("/api/v1/daemon/stop", handleDaemonStop(s))
	apiMux.HandleFunc("/api/v1/logs", handleLogs(s))
	apiMux.HandleFunc("/api/v1/logs/export", handleLogsExport(s))
	apiMux.HandleFunc("/api/v1/logs/files", handleLogFiles(s))
	apiMux.HandleFunc("/api/v1/folders", handleFolders(s))
	apiMux.HandleFunc("/api/v1/diagnostics", handleDiagnostics(s))
	apiMux.HandleFunc("/api/v1/diagnostics/crash", handleDiagnosticsCrash(s))
	apiMux.HandleFunc("/api/v1/torrents", handleTorrents(s))
	apiMux.HandleFunc("/api/v1/torrent-client/test", handleTorrentClientTest(s))
	// Single pattern for every method on this path: Go 1.22+ ServeMux patterns without a
	// method prefix match all verbs, so handleTorrentDelete's own method check is what turns
	// a non-DELETE request into a 405 instead of the mux ever seeing an unmatched pattern.
	// This does not collide with "/api/v1/torrents" (different segment count), nor with the
	// "/pause", "/resume", "/announce", "/prioritize" sub-paths below (a bare "{hash}" pattern
	// only matches a single path segment), nor with the literal "/api/v1/torrents/prioritize"
	// batch route: Go 1.22+ gives a literal segment precedence over a wildcard, and no info
	// hash is the string "prioritize" anyway (they are 40 hex chars).
	apiMux.HandleFunc("/api/v1/torrents/prioritize", handleTorrentsPrioritize(s))
	apiMux.HandleFunc("/api/v1/torrents/redownload-missing", handleTorrentsRedownloadMissing(s))
	apiMux.HandleFunc("/api/v1/torrents/{hash}", handleTorrentDelete(s))
	apiMux.HandleFunc("/api/v1/torrents/{hash}/pause", handleTorrentPause(s))
	apiMux.HandleFunc("/api/v1/torrents/{hash}/resume", handleTorrentResume(s))
	apiMux.HandleFunc("/api/v1/torrents/{hash}/announce", handleTorrentAnnounce(s))
	apiMux.HandleFunc("/api/v1/torrents/{hash}/files", handleTorrentFiles(s))
	apiMux.HandleFunc("/api/v1/torrents/{hash}/prioritize", handleTorrentPrioritize(s))
	apiMux.HandleFunc("/api/v1/browser", handleBrowser(s))
	apiMux.HandleFunc("/api/v1/browser/start", handleBrowserStart(s))
	apiMux.HandleFunc("/api/v1/browser/stop", handleBrowserStop(s))
	apiMux.HandleFunc("/api/v1/browser/pages", handleBrowserPages(s))
	apiMux.HandleFunc("/api/v1/browser/gathered", handleBrowserGathered(s))
	apiMux.HandleFunc("/api/v1/browser/gathered/page", handleBrowserGatheredPage(s))
	apiMux.HandleFunc("/api/v1/browser/gathered/releases/{id}", handleBrowserGatheredRelease(s))
	apiMux.HandleFunc("/api/v1/notifications/webhooks/preview", handleNotificationWebhookPreview(s))
	apiMux.HandleFunc("/api/v1/notifications/webhooks/{name}/test", handleNotificationWebhookTest(s))

	// Every route but the static files goes through the guard: the sign-in, and the refusal of a
	// change sent from another site's page (decisions/234).

	// WebSocket route (no JSON middleware)
	mux.Handle("/api/v1/ws", s.guard(s.handleWebSocket()))

	// KasmVNC's web client and its WebSocket, for the Browser page's frame (no JSON middleware:
	// it serves HTML and binary frames).
	if s.Browser != nil {
		mux.Handle(BrowserProxyPrefix, s.guard(s.Browser.ProxyHandler(BrowserProxyPrefix)))
	}

	// Apply middlewares to API routes
	mux.Handle("/api/", ApplyMiddlewares(s.guard(apiMux)))

	// Static files (frontend): open, so the sign-in page can load; only logging. No CORS anywhere:
	// the dev server proxies the API, so no other origin needs to read it.
	mux.Handle("/", loggingMiddleware(s.handleStaticFiles()))

	return mux
}

// BrowserProxyPrefix is where the app serves KasmVNC's web client.
const BrowserProxyPrefix = "/browser/vnc/"

func (s *Server) handleStaticFiles() http.HandlerFunc {
	// Use embedded frontend filesystem
	// The embed includes dist/*, so we need to use fs.Sub to get the dist directory
	distFS, err := fs.Sub(frontend.DistFS, "dist")
	if err != nil {
		logger.Logger.Fatal().
			Err(err).
			Msg("Failed to create sub filesystem for frontend dist")
	}

	logger.Logger.Info().
		Msg("Serving frontend from embedded filesystem")

	fileServer := http.FileServer(http.FS(distFS))

	return func(w http.ResponseWriter, r *http.Request) {
		// Don't serve static files for API routes
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}

		path := r.URL.Path

		// For SPA routing: serve index.html for paths without file extensions
		if path == "/" || (!strings.Contains(path, ".") && path != "/") {
			// Check if the requested path exists as a file
			if path != "/" {
				file, err := distFS.Open(strings.TrimPrefix(path, "/"))
				if err == nil {
					// File exists, serve it normally
					file.Close()
					fileServer.ServeHTTP(w, r)
					return
				}
			}
			// File doesn't exist or it's root path, serve index.html for SPA routing
			// Read and serve the file directly to avoid redirect loops
			file, err := distFS.Open("index.html")
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer file.Close()

			// Set content type
			w.Header().Set("Content-Type", "text/html; charset=utf-8")

			// Copy file content to response
			_, err = io.Copy(w, file)
			if err != nil {
				logger.Logger.Error().Err(err).Msg("Failed to serve index.html")
			}
			return
		}

		// Serve the file normally for paths with extensions
		fileServer.ServeHTTP(w, r)
	}
}

func (s *Server) Start() error {
	mux := s.SetupRoutes()
	s.Handler = mux

	logger.Logger.Info().
		Str("addr", s.Addr).
		Msg("Starting API server")

	return s.ListenAndServe()
}

func (s *Server) StartDaemonLoop() error {
	configs, err := s.FileManager.LoadConfigs()
	if err != nil {
		return err
	}

	interval := time.Duration(configs.CheckInterval) * time.Minute

	s.mu.Lock()
	var oldDone <-chan struct{}
	if s.currentLoopControl != nil {
		s.currentLoopControl.Cancel()
		oldDone = s.currentLoopControl.Done
	}
	s.mu.Unlock()

	// Wait for old goroutine to finish before starting new one to avoid race on status
	if oldDone != nil {
		select {
		case <-oldDone:
		case <-time.After(5 * time.Second):
		}
	}

	s.mu.Lock()
	loopControl := s.StartLoopFunc(daemon.StartLoopPayload{
		FileManager: s.FileManager,
		Interval:    interval,
		State:       s.State,
		JobQueue:    s.JobQueue,
		Backend:     s.Torrents,
		Librarian:   s.Librarian,
	})
	s.currentLoopControl = loopControl
	s.mu.Unlock()

	return nil
}

func (s *Server) StopDaemonLoop() {
	s.mu.Lock()
	hadLoop := s.currentLoopControl != nil
	var oldDone <-chan struct{}
	if s.currentLoopControl != nil {
		s.currentLoopControl.Cancel()
		oldDone = s.currentLoopControl.Done
		s.currentLoopControl = nil
	}
	s.mu.Unlock()

	// Wait for the goroutine to finish so status is correctly set to stopped
	if oldDone != nil {
		select {
		case <-oldDone:
		case <-time.After(5 * time.Second):
		}
	}

	if hadLoop && s.State.GetStatus() != daemon.StatusStopped {
		s.State.SetStatus(daemon.StatusStopped)
	}
}

func (s *Server) handleWebSocket() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.WSManager.HandleWebSocket(w, r)
	}
}

func (s *Server) Stop(ctx context.Context) error {
	logger.Logger.Info().Msg("Stopping API server")

	// Close WebSocket connections
	if s.WSManager != nil {
		s.WSManager.Close()
	}

	return s.Shutdown(ctx)
}
