package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/api"
	"github.com/taurzon5/Nyaanchiver/src/internal/auth"
	"github.com/taurzon5/Nyaanchiver/src/internal/backup"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// stateSnapshotter copies the data folder's state.db for a backup; with no database yet (a fresh
// install) the backup goes without it.
func stateSnapshotter(dataDir string) backup.Snapshotter {
	return func(dest string) error {
		db, ok, err := state.Existing(dataDir)
		if err != nil {
			return err
		}
		if !ok {
			return backup.ErrNoState
		}
		return db.SnapshotTo(dest)
	}
}

// volatileTables change without the user doing anything (the AniList cache, Nyaa's stored sweeps
// and file lists, the found files' Nyaa candidates, the search queue's counters, the job queue,
// what the alerts said): a backup's fingerprint leaves them out, or nearly every day would count as
// a change (decisions/261).
var volatileTables = []string{"anilist_cache", "sweeps", "nyaa_files", "found_candidates", "search_queue", "pending_jobs", "notification_state"}

// stateHasher sums the records for the backup fingerprint, caches left out.
func stateHasher(dataDir string) func() (string, error) {
	return func() (string, error) {
		db, ok, err := state.Existing(dataDir)
		if err != nil || !ok {
			return "", err
		}
		return db.ContentHash(volatileTables)
	}
}

// missingConfigWithRecords says whether the data folder has the app's records (state.db) but no
// config.json: a settings file deleted while the daemon was stopped, not a first run.
func missingConfigWithRecords(dataDir string) bool {
	if _, err := os.Stat(filepath.Join(dataDir, backup.PartConfig)); err == nil {
		return false
	}
	_, err := os.Stat(filepath.Join(dataDir, state.FileName))
	return err == nil
}

// backupSettingsFromFile reads only the backup_* fields of config.json, before LoadConfigs runs its
// migrations. ok is false when the file can't be read: the recovery page handles that.
func backupSettingsFromFile(path string) (backup.Settings, bool) {
	defaults := files.DefaultConfig()
	settings := backup.Settings{Enabled: defaults.BackupEnabled, IntervalHours: defaults.BackupIntervalHours, Keep: defaults.BackupKeep}
	data, err := os.ReadFile(path)
	if err != nil {
		return settings, false
	}
	var fields struct {
		Enabled  *bool   `json:"backup_enabled"`
		Interval *int    `json:"backup_interval_hours"`
		Keep     *int    `json:"backup_keep"`
		Folder   *string `json:"backup_folder"`
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return settings, false
	}
	if fields.Enabled != nil {
		settings.Enabled = *fields.Enabled
	}
	if fields.Interval != nil {
		settings.IntervalHours = *fields.Interval
	}
	if fields.Keep != nil {
		settings.Keep = *fields.Keep
	}
	if fields.Folder != nil {
		settings.Folder = *fields.Folder
	}
	return settings, true
}

// runBackupSchedule asks every half hour whether a scheduled backup is due: backups on, the newest
// older than the interval, and something changed since (decisions/261).
func runBackupSchedule(ctx context.Context, backups *backup.Manager, fileManager *files.FileManager) {
	tick := time.NewTicker(30 * time.Minute)
	defer tick.Stop()
	for {
		if cfg, err := fileManager.LoadConfigs(); err == nil {
			if b, err := backups.RunScheduled(cfg.BackupSettings()); err != nil {
				logger.Logger.Warn().Err(err).Msg("Scheduled backup failed")
			} else if b != nil {
				logger.Logger.Info().Str("backup", b.Path()).Msg("Backed up")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// runRecovery serves the recovery page on the app's port until the user restores a backup's
// settings or starts fresh, then gives the port back for the normal start (decisions/261).
func runRecovery(port string, authStore *auth.Store, backups *backup.Manager, problem *files.UnreadableConfigError) string {
	logger.Logger.Warn().Err(problem).
		Msg("config.json can't be read: open the web UI to restore a backup of it or start fresh, or run `nyaanchiver recovery`. The daemon waits until then")
	rec := api.NewRecovery(problem, backups)
	srv := &api.Server{Auth: authStore, Backups: backups}
	httpSrv := &http.Server{Addr: port, Handler: srv.RecoveryRoutes(rec)}
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Logger.Fatal().Err(err).Msg("Recovery page failed")
		}
	}()
	choice := rec.Wait()
	// The answer to the choice is written before the port closes.
	time.Sleep(500 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	logger.Logger.Info().Str("choice", choice).Msg("Recovered: starting")
	return choice
}
