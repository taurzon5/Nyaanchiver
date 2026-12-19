// Nyaanchiver - Daemon
// Copyright (C) 2024 AutoAnimeDownloader Contributors
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/api"
	"github.com/taurzon5/Nyaanchiver/src/internal/auth"
	"github.com/taurzon5/Nyaanchiver/src/internal/backup"
	"github.com/taurzon5/Nyaanchiver/src/internal/browser"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/datadir"
	"github.com/taurzon5/Nyaanchiver/src/internal/diagnostics"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/instance"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/notifications"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"github.com/taurzon5/Nyaanchiver/src/internal/tray"
	"github.com/taurzon5/Nyaanchiver/src/internal/updates"
	"github.com/taurzon5/Nyaanchiver/src/internal/version"
	"github.com/taurzon5/Nyaanchiver/src/internal/vpncheck"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
)

func getEnvironment() string {
	env := os.Getenv("ENVIRONMENT")
	if env == "" {
		return "dev"
	}
	return env
}

// getPort is the API's listen address from PORT: a bare port ("8091") listens on every address, a
// host and port ("127.0.0.1:8091") on that host only.
func getPort() string {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		return ":8091"
	}
	if !strings.Contains(port, ":") {
		return ":" + port
	}
	return port
}

const pidFileName = "daemon.pid"

func getPIDFilePath() (string, error) {
	dir, err := datadir.Path()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, pidFileName), nil
}

// startCrashCapture makes the runtime write a fatal panic to <data dir>/crash.log as well as stderr:
// stderr alone never reaches daemon.log, and on Windows it goes nowhere. The previous run's crash
// becomes the pending one the report screen offers; promoted says there was one.
func startCrashCapture() (promoted bool, err error) {
	dir, err := datadir.Path()
	if err != nil {
		return false, err
	}
	f, promoted, err := diagnostics.StartCrashCapture(dir)
	if err != nil {
		return promoted, err
	}
	// SetCrashOutput duplicates the descriptor, so the file can be closed here.
	defer f.Close()
	return promoted, debug.SetCrashOutput(f, debug.CrashOptions{})
}

func createPIDFile() error {
	pidPath, err := getPIDFilePath()
	if err != nil {
		return err
	}

	pid := os.Getpid()
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d", pid)), 0644); err != nil {
		return fmt.Errorf("failed to write PID file: %w", err)
	}

	return nil
}

func removePIDFile() error {
	pidPath, err := getPIDFilePath()
	if err != nil {
		return err
	}

	if err := os.Remove(pidPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove PID file: %w", err)
	}

	return nil
}

// daemonRunningError is claimDataDir's refusal: another daemon holds the data folder. It is
// instance.ErrHeld to errors.Is.
type daemonRunningError struct{ dir, running string }

func (e daemonRunningError) Error() string {
	return fmt.Sprintf("another daemon is already running on %s%s: stop it first, or open its web UI", e.dir, e.running)
}

func (daemonRunningError) Is(target error) bool { return target == instance.ErrHeld }

// openRunningUI opens the running daemon's web UI for a start from the desktop menu entry that
// another daemon refused: the menu entry is how a desktop user opens the app, and a refused start
// used to show nothing at all. Only with --from-menu (never a script, `nyaanchiver start` or a
// service) and a display. The address follows PORT as every other part of the app does (the
// menu entry and the service both default to :8091). It reports whether it opened it (decisions/255).
func openRunningUI(err error, fromMenu, hasDisplay bool, open func(string) error) bool {
	if !fromMenu || !hasDisplay || !errors.Is(err, instance.ErrHeld) {
		return false
	}
	url := daemon.WebUIURL(os.Getenv("PORT"), "/")
	if openErr := open(url); openErr != nil {
		fmt.Fprintf(os.Stderr, "A daemon is already running; could not open its web UI at %s: %v\n", url, openErr)
		return false
	}
	fmt.Printf("A daemon is already running on this data folder; opened its web UI at %s\n", url)
	return true
}

// claimDataDir makes this process the data folder's daemon: it takes the folder's lock, then writes
// daemon.pid right away, since the CLI signals the PID that file names while the lock is held. A
// second daemon (the menu entry while the service runs) is refused before it writes anything, the
// PID file included (decisions/255). release removes the PID file, then drops the lock.
//
// warnErr is not fatal: a PID file that couldn't be written, or a folder the system can't lock (a
// network file system without locks), where the daemon runs as it did before the lock existed.
func claimDataDir() (release func(), warnErr error, err error) {
	dir, err := datadir.Path()
	if err != nil {
		return nil, nil, err
	}
	unlock, lockErr := instance.Lock(dir)
	if errors.Is(lockErr, instance.ErrHeld) {
		running := ""
		if pid, readErr := os.ReadFile(filepath.Join(dir, pidFileName)); readErr == nil {
			running = fmt.Sprintf(" (pid %s)", strings.TrimSpace(string(pid)))
		}
		return nil, nil, daemonRunningError{dir: dir, running: running}
	}
	if lockErr != nil {
		unlock = func() {}
		lockErr = fmt.Errorf("a second daemon on this data folder won't be noticed: %w", lockErr)
	}
	pidErr := createPIDFile()
	release = func() {
		if err := removePIDFile(); err != nil {
			logger.Logger.Warn().Err(err).Msg("Failed to remove PID file")
		}
		unlock()
	}
	return release, errors.Join(lockErr, pidErr), nil
}

// shouldShowTray: the tray needs a desktop, the same test the browser opens use (daemon.HasDisplay).
func shouldShowTray() bool {
	return daemon.HasDisplay()
}

// runDebugAnime runs a one-shot debug pass for a single anime (AniList
// media ID) and exits. Skips the PID file, API server, tray, and loop
// entirely — this is a read-only diagnostic, not a daemon startup path.
// Output goes to a new .debug_<animeId>_<N>/ directory in the current
// working directory (debug.jsonl trace + summary.json) — nothing is written
// to ~/.nyaanchiver.
func runDebugAnime(animeId int) {
	// A debug pass reaches the live AniList and Nyaa on purpose: only through the VPN
	// (decisions/293). The daemon itself never checks.
	if _, err := vpncheck.Guard(nyaa.BaseHost(), vpncheck.AniList); err != nil {
		fmt.Fprintf(os.Stderr, "debug-anime: %v\n", err)
		os.Exit(1)
	}
	debugDir, err := daemon.NextDebugDir(".", animeId)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to determine debug directory: %v\n", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(debugDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "failed to create debug directory %s: %v\n", debugDir, err)
		os.Exit(1)
	}

	closeLog, err := logger.InitDebug(filepath.Join(debugDir, "debug.jsonl"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize debug logger: %v\n", err)
		os.Exit(1)
	}
	defer closeLog()

	// The real data folder, beside a daemon that may be of another version: read state.db or the
	// JSON files as they are, never import them (decisions/218), and never move the folder from
	// before the rename to Nyaanchiver nor create the new one (decisions/227).
	state.SetReadOnly()
	datadir.SetReadOnly()

	fileManager, err := files.NewDefaultFileManager()
	if err != nil {
		logger.Logger.Fatal().Err(err).Msg("Failed to initialize files manager")
	}

	configs, err := fileManager.LoadConfigs()
	if err != nil {
		logger.Logger.Fatal().Err(err).Msg("Failed to load configs")
	}

	// The last Shoko sync on disk, read-only (OwnedFromLastSync: no request to Shoko, no write, as this
	// process may run beside the daemon): the dry run marks what is in Shoko as the pass would.
	var inShoko *daemon.ShokoService
	if dir, err := datadir.Path(); err == nil {
		inShoko = daemon.NewShokoService(dir)
	}
	summary, err := daemon.RunAnimeDebug(animeId, configs, fileManager, inShoko)
	if err != nil {
		logger.Logger.Error().Err(err).Msg("Debug run failed")
		os.Exit(1)
	}

	if err := daemon.WriteDebugSummary(debugDir, summary); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to write summary.json")
	}

	logger.Logger.Info().Str("debug_dir", debugDir).Msg("Debug run complete")
	os.Exit(0)
}

// newTorrentBackend is the user's own qBittorrent, the app's only torrent client (decisions/021).
// It reads its connection settings on every Ensure, so a changed URL or password applies on the
// next pass.
func newTorrentBackend(dataDir string, fileManager *files.FileManager) torrents.TorrentBackend {
	return torrents.NewQBitBackend(dataDir, func() (torrents.QBitSettings, error) {
		configs, err := fileManager.LoadConfigs()
		if err != nil {
			return torrents.QBitSettings{}, err
		}
		return daemon.QBitSettingsFrom(configs), nil
	})
}

// ensureStartupSession connects to qBittorrent at boot when a library is already configured, so
// the completion events flow from the start instead of waiting for the first verification pass.
// An incomplete config, or a qBittorrent not reachable yet, is not an error here: the
// verification pass connects once it can.
func ensureStartupSession(manager torrents.TorrentBackend, fileManager *files.FileManager) {
	configs, err := fileManager.LoadConfigs()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to load configs at startup; torrent session will be created on the first verification pass")
		return
	}
	if configs == nil || configs.CompletedAnimePath == "" {
		logger.Logger.Info().Msg("Completed anime path not configured; torrent session will be created once the configuration is saved")
		return
	}
	// Before Ensure: qBittorrent's managed queue and disable_seeding's upload floor are applied when
	// it connects.
	manager.SetMaxActiveDownloads(configs.MaxConcurrentDownloads)
	manager.SetUploadDisabled(configs.DisableSeeding)
	downloadPath := configs.CompletedAnimePath
	if _, err := manager.Ensure(downloadPath); err != nil {
		logger.Logger.Error().Err(err).Str("download_path", downloadPath).Msg("Failed to connect to qBittorrent at startup; the verification pass will retry")
		return
	}
	logger.Logger.Info().Str("download_path", downloadPath).Msg("Connected to qBittorrent")
}

func main() {
	debugAnimeID := flag.Int("debug-anime", 0, "Run a one-shot debug pass for this AniList media ID and exit (no daemon, no downloads)")
	// The updater's runner asks the installed binary its version, as root, to refuse a downgrade
	// (decisions/281): before anything touches the data folder.
	printVersion := flag.Bool("version", false, "Print the version and exit")
	// The desktop menu entry passes it: a start refused because a daemon already runs opens that
	// daemon's web UI instead of doing nothing (decisions/255).
	fromMenu := flag.Bool("from-menu", false, "Started from the desktop menu: if a daemon already runs on this data folder, open its web UI")
	flag.Parse()

	if *printVersion {
		fmt.Println(version.Version)
		return
	}

	if *debugAnimeID > 0 {
		runDebugAnime(*debugAnimeID)
		return
	}

	// One daemon per data folder (decisions/255). First of all: a second daemon, such as the menu
	// entry while the service runs, leaves before it touches the crash file, the log or daemon.pid.
	// After the --debug-anime branch, which runs beside a daemon and takes no lock.
	releaseDataDir, claimWarning, err := claimDataDir()
	if err != nil {
		if openRunningUI(err, *fromMenu, daemon.HasDisplay(), daemon.OpenBrowser) {
			return
		}
		fmt.Fprintf(os.Stderr, "Not starting: %v\n", err)
		os.Exit(1)
	}
	defer releaseDataDir()

	// Before anything else that can panic. After the --debug-anime branch, which promises not to
	// touch the data dir.
	crashPromoted, crashCaptureErr := startCrashCapture()

	environment := getEnvironment()
	isDevelopment := environment == "dev"
	logger.Init(isDevelopment)
	logger.Logger.Info().
		Str("environment", environment).
		Msg("Starting Nyaanchiver...")
	if crashCaptureErr != nil {
		logger.Logger.Warn().Err(crashCaptureErr).Msg("Crash capture is off; a panic will only reach stderr")
	}
	if claimWarning != nil {
		logger.Logger.Warn().Err(claimWarning).Msg("Failed to lock the data folder or write the PID file, continuing anyway")
	}

	fileManager, err := files.NewDefaultFileManager()
	if err != nil {
		logger.Logger.Fatal().Err(err).Msg("Failed to initialize files manager")
	}

	// Before any LoadConfigs: it's what creates config.json with the defaults, which would erase the
	// first-run signal.
	firstBoot := !fileManager.ConfigExists()
	// Before anything can rewrite config.json without the key: which client an install ran before
	// rain was dropped decides what RetireRain does with its records.
	legacyClient := fileManager.LegacyTorrentClient()
	dataDir, err := datadir.Path()
	if err != nil {
		logger.Logger.Fatal().Err(err).Msg("Failed to determine the data directory")
	}
	apiPort := getPort()

	// The login (decisions/234), before config.json: the recovery page below needs it. A file that
	// can't be read stops the start: running without the account would offer the setup page to
	// whoever comes first.
	authStore, err := auth.Open(dataDir)
	if err != nil {
		logger.Logger.Fatal().Err(err).Msg("Failed to read the login")
	}
	// Warn, not Info: in production only warnings reach journalctl and docker logs (decisions/225),
	// which is where the setup page sends the user for the code.
	if code := authStore.SetupCode(); code != "" {
		logger.Logger.Warn().Str("setup_code", code).
			Msg("No login account yet: open the web UI to create it. From another machine (or through Docker) it asks for this setup code")
	}

	// Backups (decisions/261). This version's first start backs up first: the migrations below,
	// config.json's and the records', come right after.
	backups := backup.New(dataDir, version.Version, stateSnapshotter(dataDir))
	backups.SetStateHasher(stateHasher(dataDir))
	// upgradeBackedUp: whether that backup was asked for. A start through the recovery page reads
	// no settings here, so it asks again once recovery wrote them, still before the migrations.
	upgradeBackedUp := false
	upgradeBackup := func() {
		settings, ok := backupSettingsFromFile(filepath.Join(dataDir, backup.PartConfig))
		if !ok {
			return
		}
		upgradeBackedUp = true
		if b, err := backups.BeforeUpgrade(settings); err != nil {
			logger.Logger.Warn().Err(err).Msg("Backup before this version's first run failed; starting anyway")
		} else if b != nil {
			logger.Logger.Info().Str("backup", b.Path()).Msg("Backed up before this version's first run")
		}
	}
	if !firstBoot {
		upgradeBackup()
	}

	// An unreadable config.json never runs on the defaults in its place (decisions/254): the daemon
	// opens the recovery page, where the user restores a backup or starts fresh (decisions/261).
	// Starting fresh leaves the loop stopped, so nothing runs before the new settings are saved.
	autoStartLoop := true
	// No config.json but the app's records are there: deleted while the daemon was stopped, not a
	// first run. Starting on the defaults would put a library at ~/Animes and could clear every
	// record's library paths, so the recovery page asks first (decisions/261).
	if firstBoot && missingConfigWithRecords(dataDir) {
		missing := &files.UnreadableConfigError{Path: filepath.Join(dataDir, backup.PartConfig), Missing: true}
		if runRecovery(apiPort, authStore, backups, missing) == api.RecoveryFresh {
			autoStartLoop = false
		}
		firstBoot = false
	}
	if _, err := fileManager.LoadConfigs(); err != nil {
		var unreadable *files.UnreadableConfigError
		if !errors.As(err, &unreadable) {
			logger.Logger.Fatal().Err(err).Msg("Not starting: config.json can't be read")
		}
		choice := runRecovery(apiPort, authStore, backups, unreadable)
		if choice == api.RecoveryFresh {
			autoStartLoop = false
		}
		if _, err := fileManager.LoadConfigs(); err != nil {
			logger.Logger.Fatal().Err(err).Msg("Not starting: config.json still can't be read")
		}
	}
	// After the recovery page, the backup before this version's first run (decisions/264): the
	// migration's repair comes next.
	if !upgradeBackedUp && !firstBoot {
		upgradeBackup()
	}

	// AniList cache on disk. Before anything that talks to AniList: it's what keeps the screens and
	// the pass standing while it's down, restart included.
	anilist.EnablePersistence(fileManager.LoadAnilistCache, fileManager.SaveAnilistCache)

	// Per-webhook source filter: which accounts (or standalone) an anime belongs to is answered by
	// the daemon at fire time — the notifications package knows neither AniList nor the files.
	notifications.SetSourceResolver(daemon.NotificationSources(fileManager))

	// What the alert notifications already said, so a restart neither repeats them nor forgets a
	// recovery. Before anything that can fire one.
	notifications.OpenState(filepath.Join(dataDir, notifications.StateFileName))

	// The previous run crashed: tell whoever subscribed daemon_crashed. Here and not in
	// startCrashCapture, which runs before the logger and the config exist.
	if crashPromoted {
		if at := diagnostics.PendingCrashAt(dataDir); at != nil {
			daemon.NotifyPreviousCrash(fileManager, *at)
		}
	}
	// The first start without the built-in client: its torrents are forgotten and their files kept
	// (decisions/021). Before the job queue and the first pass, which would read its records as lost
	// downloads; a failure is retried by the pass, which refuses to run until it worked.
	if err := daemon.RetireRain(fileManager, dataDir, legacyClient); err != nil {
		logger.Logger.Error().Err(err).Msg("Failed to retire the built-in torrent client's records; the verification pass will retry")
	}
	// These stores, like the file manager's state and the notification state above, keep their
	// records in the data dir's state.db; the path each one takes is the JSON file it used to write,
	// imported once and kept as <name>.migrated (decisions/218).
	jobQueue := daemon.NewJobQueue(fileManager, filepath.Join(dataDir, "pending_jobs.json"))
	// What each added torrent was (the anime page's torrent cards), written at every add.
	daemon.SetReleaseStore(files.NewReleaseStore(filepath.Join(dataDir, daemon.ReleasesFileName)))
	// The releases held for review and the remembered rejections (decisions/172).
	daemon.SetReviewStore(daemon.NewReviewStore(filepath.Join(dataDir, daemon.ReviewsFileName)))
	// The download queues: their order, rankings and members (decisions/164).
	daemon.SetQueueStore(files.NewQueueStore(filepath.Join(dataDir, files.QueuesFileName)))
	// The lists made in the app, which the filters apply to (decisions/199).
	daemon.SetListStore(files.NewListStore(filepath.Join(dataDir, files.ListsFileName)))
	// The filters on those lists (decisions/200).
	daemon.SetFilterStore(files.NewFilterStore(filepath.Join(dataDir, files.FiltersFileName)))
	// The anime added by hand, for the lists' "added by hand" source.
	daemon.SetStandaloneSource(fileManager.LoadStandaloneAnimes)
	// The daily sweeps and the search queue: a check matches the stored sweeps, the queue searches
	// Nyaa (decisions/190, decisions/191).
	daemon.SetSweepStore(files.NewSweepStore(filepath.Join(dataDir, files.SweepsDirName)))
	daemon.SetSearchQueueStore(files.NewSearchQueueStore(filepath.Join(dataDir, files.SearchQueueFileName)))
	daemon.SetOPEDStore(files.NewOPEDStore(filepath.Join(dataDir, files.OPEDFileName)))
	daemon.SetBookStore(files.NewBookStore(filepath.Join(dataDir, files.BookTitlesFileName)))
	daemon.SetBookDownloadStore(files.NewBookDownloadStore(filepath.Join(dataDir, files.BookDownloadsFileName)))
	daemon.SetBookScanStore(files.NewBookScanStore(filepath.Join(dataDir, files.BookScanFileName)))
	// Find again's pending replacements: an old release stays until the new one is in the library
	// (decisions/208).
	daemon.SetReplacementStore(files.NewReplacementStore(filepath.Join(dataDir, files.ReplacementsFileName)))
	// Files already on disk to match to their Nyaa torrents and adopt (decisions/215).
	daemon.SetFoundStore(files.NewFoundStore(filepath.Join(dataDir, files.FoundFilesFileName)))
	// Torrent file lists never change: each is read from Nyaa once and kept (decisions/163).
	nyaa.SetFileListCacheDir(filepath.Join(dataDir, nyaa.FileListCacheFolder))

	// The torrent client (the user's qBittorrent) and the library organizer. The connection is made
	// lazily once the library is known (config may be incomplete at startup).
	torrentManager := newTorrentBackend(dataDir, fileManager)
	librarian := files.NewLibrarian(files.NewOSFileSystem())

	// Completion events enqueue a durable JobOrganize; failures notify and drop the torrent
	// so the next verification pass re-adds it.
	torrentManager.SetCallbacks(
		func(hash string) { jobQueue.EnqueueOrganize(hash) },
		func(hash string, err error) {
			daemon.HandleTorrentFailure(hash, err, torrentManager, fileManager)
		},
	)
	jobQueue.SetOrchestration(torrentManager, librarian)
	// Created before the queue starts: a download that finishes in one of Shoko's import folders
	// asks Shoko to import it (decisions/152), from the first organize on.
	shokoService := daemon.NewShokoService(dataDir)
	jobQueue.SetShoko(shokoService)
	jobQueue.Start()
	// Converts the saved AnimeIDs from entry id to media id (decisions/043). Runs at boot, not
	// only in the verification pass, because the API starts serving /animes before the first tick —
	// and with ids in the old format the listing duplicates animes that are in more than one
	// account. Failing here isn't fatal: the verification pass retries and aborts if it still
	// hasn't worked.
	if err := daemon.MigrateAnimeIDsToMedia(fileManager); err != nil {
		logger.Logger.Error().Err(err).Msg("Failed to migrate anime IDs to AniList media IDs; the verification pass will retry")
	} else if saved, err := fileManager.LoadSavedEpisodes(); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to load saved episodes for the tvshow.nfo backfill")
	} else {
		// Only after the migration above succeeded: with an entry id the nfo would come out with the
		// wrong id, and it's never rewritten. Idempotent (doesn't overwrite), so it runs every boot.
		librarian.BackfillShowNFOs(saved)
	}
	// Defers run LIFO: register Close first so jobQueue.Stop() (which may run organize jobs
	// that use the backend) runs before the backend is closed.
	defer func() {
		if err := torrentManager.Close(); err != nil {
			logger.Logger.Warn().Err(err).Msg("Error closing the qBittorrent connection")
		}
	}()
	defer jobQueue.Stop()

	// Connect at startup when the config is already complete, so completion events flow with the
	// process and independently of the daemon loop. Runs after jobQueue.Start() because the first
	// poll can fire a completion immediately, and Start() reloads jobs from disk over whatever is
	// in memory. With no library configured the connection stays lazy: the Ensure in the
	// verification pass makes it once the config is saved. Startup reconciliation stays in the
	// verification pass (safety net) and runs on its first tick.
	// Not after a fresh start from the recovery page: nothing connects before the user saves the
	// settings (decisions/261).
	if autoStartLoop {
		ensureStartupSession(torrentManager, fileManager)
	}

	state := daemon.NewState()
	state.SetShoko(shokoService)
	// Shoko's changes as they happen, while Shoko and shoko_watch are on (decisions/148).
	go shokoService.Watch(context.Background(), fileManager.LoadConfigs)

	// The built-in updater's daemon side: the request it writes and what the runner reports
	// (decisions/280).
	updater := updates.NewInstaller(dataDir, version.Version)

	// GitHub's newest release on update_channel, once a day, unless check_for_updates is off (asked
	// before every check, so turning it off needs no restart). A "dev" build never asks. With
	// auto_update on, a newer one is requested once no check, queued search, book search or download
	// action holds the check lock (decisions/282).
	updates.Start(context.Background(), version.Version, func() updates.CheckSettings {
		cfg, err := fileManager.LoadConfigs()
		if err != nil {
			return updates.CheckSettings{}
		}
		return updates.CheckSettings{Enabled: cfg.CheckForUpdates, Channel: cfg.UpdateChannel}
	}, func(v, url string) {
		daemon.NotifyUpdate(fileManager, v, url)
		if cfg, err := fileManager.LoadConfigs(); err == nil && cfg.AutoUpdate {
			updater.AutoRequest(updates.TagOf(v), func() bool {
				return state.GetStatus() == daemon.StatusChecking || daemon.CheckLockBusy()
			})
		}
	})

	apiServer := api.NewServer(apiPort, state, fileManager, func(p daemon.StartLoopPayload) *daemon.LoopControl {
		return daemon.StartLoop(p)
	})
	apiServer.JobQueue = jobQueue
	apiServer.Torrents = torrentManager
	apiServer.Librarian = librarian
	apiServer.DataDir = dataDir

	apiServer.Auth = authStore
	apiServer.Backups = backups
	apiServer.Updater = updater
	// The scheduled backups: every half hour it asks whether one is due (decisions/261).
	go runBackupSchedule(context.Background(), backups, fileManager)

	// The in-app browser, started on demand from its page, and what its add-on gathers.
	browserDir := filepath.Join(dataDir, "browser")
	apiServer.Browser = browser.NewManager(browserDir, browser.AppURL(apiPort), func() browser.Settings {
		cfg, err := fileManager.LoadConfigs()
		if err != nil {
			cfg = files.DefaultConfig()
		}
		return browser.Settings{
			IdleStopMinutes: cfg.BrowserIdleStopMinutes, Access: cfg.BrowserAccess, Password: cfg.BrowserPassword,
			LAN: cfg.BrowserLAN, LANPort: cfg.BrowserLANPort, Quality: cfg.BrowserQuality,
		}
	})
	apiServer.Browser.SetOnChange(func(st browser.Status) { apiServer.WSManager.Broadcast("browser_status", st) })
	apiServer.Gathered = browser.NewStore(dataDir, func() int {
		cfg, err := fileManager.LoadConfigs()
		if err != nil {
			return files.DefaultConfig().BrowserGatheredDays
		}
		return cfg.BrowserGatheredDays
	})

	// Set WebSocket manager as state notifier
	state.SetNotifier(apiServer.WSManager)

	go func() {
		// ErrServerClosed is the normal shutdown below (apiServer.Stop): treating it as fatal ran
		// os.Exit(1) in the middle of the shutdown, skipping the deferred session Close and PID removal.
		if err := apiServer.Start(); err != nil && err != context.Canceled && !errors.Is(err, http.ErrServerClosed) {
			logger.Logger.Fatal().Err(err).Msg("API server failed")
		}
	}()

	logger.Logger.Info().
		Str("port", apiPort).
		Msg("API server started successfully")

	// First run: opens the UI on the status page. Doesn't depend on the config being complete — the
	// verification pass already opens /#/config when the library is missing, and this boot with new
	// defaults (see files.DefaultConfig) usually doesn't trigger that path.
	//
	// Waits for the port to accept connections before opening: Start() above runs in a goroutine
	// and the log right below it comes out BEFORE the socket is bound, so opening right away is a
	// race whose losing side is a tab with ERR_CONNECTION_REFUSED.
	// A headless machine (a server, an LXC container) has no browser to open: the address goes to
	// the log, for a browser on another machine.
	if firstBoot && !daemon.HasDisplay() {
		logger.Logger.Info().Str("url", daemon.WebUIURL(apiPort, "/#/status")).
			Msg("First start with no display: open the web UI from another machine, at this machine's address on the same port")
	}
	if firstBoot && daemon.HasDisplay() {
		go func() {
			if err := daemon.WaitForListener(apiPort, 10*time.Second); err != nil {
				logger.Logger.Warn().Err(err).Msg("Web UI did not come up in time; not opening the browser")
				return
			}
			if err := daemon.OpenBrowser(daemon.WebUIURL(apiPort, "/#/status")); err != nil {
				logger.Logger.Warn().Err(err).Msg("Failed to open the Web UI in the browser on first boot")
			}
		}()
	}

	if !autoStartLoop {
		logger.Logger.Warn().Msg("Started fresh from the recovery page: the loop stays stopped until the settings are saved and it is started")
	} else if err := apiServer.StartDaemonLoop(); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to start daemon loop automatically, daemon will start as stopped")
	} else {
		logger.Logger.Info().Msg("Daemon loop started automatically")
	}

	// Initialize tray icon if in graphical environment
	var trayManager *tray.TrayManager
	if shouldShowTray() {
		trayManager = tray.NewTrayManager(apiPort)
		trayManager.SetInternalToken(authStore.InternalToken())
		trayManager.Start()
		logger.Logger.Info().Msg("System tray icon started")
	}

	// Graceful shutdown - wait for either signal or tray quit
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	var trayShutdownChan <-chan struct{}
	if trayManager != nil {
		trayShutdownChan = trayManager.WaitForShutdown()
	} else {
		// If no tray, create a channel that never closes
		c := make(chan struct{})
		trayShutdownChan = c
	}

	select {
	case <-sigChan:
		logger.Logger.Info().Msg("Shutdown signal received")
	case <-trayShutdownChan:
		logger.Logger.Info().Msg("Shutdown requested from tray icon")
	}

	// Stop daemon loop if running
	if state.GetStatus() != daemon.StatusStopped {
		apiServer.StopDaemonLoop()
		logger.Logger.Info().Msg("Daemon loop stopped")
	}

	// After stopping the loop (which is what produces notifications) and before exiting: sends
	// whatever is still waiting for the batching window.
	notifications.Flush()

	// The browser goes before the API server: its status broadcasts need the WebSocket open.
	apiServer.Browser.Close()
	apiServer.Browser.SetOnChange(nil)
	apiServer.Gathered.Flush()

	// Stop API server with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := apiServer.Stop(ctx); err != nil {
		logger.Logger.Error().Err(err).Msg("Error stopping API server")
	} else {
		logger.Logger.Info().Msg("API server stopped gracefully")
	}
}
