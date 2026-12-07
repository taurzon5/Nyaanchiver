package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/taurzon5/Nyaanchiver/src/internal/backup"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// BackupsResponse is GET /api/v1/backups.
type BackupsResponse struct {
	Enabled       bool          `json:"enabled"`
	IntervalHours int           `json:"interval_hours"`
	Keep          int           `json:"keep"`
	Folder        string        `json:"folder"`
	Backups       []backup.Info `json:"backups"`
}

func (s *Server) backupSettings() (backup.Settings, error) {
	cfg, err := s.FileManager.LoadConfigs()
	if err != nil {
		return backup.Settings{}, err
	}
	return cfg.BackupSettings(), nil
}

func backupsUnavailable(w http.ResponseWriter) {
	JSONError(w, http.StatusServiceUnavailable, "BACKUPS_UNAVAILABLE", "Backups are not available in this run.")
}

// handleBackups: GET lists the backups, newest first; POST makes one now (decisions/261).
func handleBackups(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Backups == nil {
			backupsUnavailable(w)
			return
		}
		settings, err := s.backupSettings()
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		switch r.Method {
		case http.MethodGet:
			list, err := s.Backups.List(settings)
			if err != nil {
				JSONInternalError(w, err)
				return
			}
			if list == nil {
				list = []backup.Info{}
			}
			JSONSuccess(w, http.StatusOK, BackupsResponse{
				Enabled: settings.Enabled, IntervalHours: settings.IntervalHours, Keep: settings.Keep,
				Folder: s.Backups.Folder(settings), Backups: list,
			})
		case http.MethodPost:
			info, err := s.Backups.Create(settings, backup.ReasonManual)
			if err != nil {
				JSONError(w, http.StatusInternalServerError, "BACKUP_FAILED", err.Error())
				return
			}
			logger.Logger.Info().Str("backup", info.Path()).Msg("Backed up by hand")
			JSONSuccess(w, http.StatusCreated, info)
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST are allowed")
		}
	}
}

func (s *Server) findBackup(w http.ResponseWriter, r *http.Request) (backup.Info, backup.Settings, bool) {
	settings, err := s.backupSettings()
	if err != nil {
		JSONInternalError(w, err)
		return backup.Info{}, settings, false
	}
	b, err := s.Backups.Find(settings, r.PathValue("name"))
	switch {
	case errors.Is(err, backup.ErrBadName), errors.Is(err, backup.ErrNotFound):
		JSONError(w, http.StatusNotFound, "NOT_FOUND", "No such backup.")
		return b, settings, false
	case err != nil:
		JSONInternalError(w, err)
		return b, settings, false
	}
	return b, settings, true
}

// handleBackupDownload serves a backup's zip, to keep it elsewhere or move the app to another
// machine.
func handleBackupDownload(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET is allowed")
			return
		}
		if s.Backups == nil {
			backupsUnavailable(w)
			return
		}
		b, _, ok := s.findBackup(w, r)
		if !ok {
			return
		}
		f, err := os.Open(b.Path())
		if err != nil {
			JSONInternalError(w, err)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+b.Name+`"`)
		w.Header().Set("Content-Length", strconv.FormatInt(b.Size, 10))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, f)
	}
}

// RestoreSettingsResponse is POST /api/v1/backups/{name}/restore-settings.
type RestoreSettingsResponse struct {
	Restored string `json:"restored"`
	// SafetyBackup is the backup made of what was there just before.
	SafetyBackup string `json:"safety_backup"`
}

// restoreMu keeps two restores apart.
var restoreMu sync.Mutex

// handleBackupRestoreSettings puts a backup's config.json back while the daemon runs, after a
// safety backup of the current state. The login and the records are restored with the daemon
// stopped (`nyaanchiver backup restore`): the daemon holds them open (decisions/261).
func handleBackupRestoreSettings(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if s.Backups == nil {
			backupsUnavailable(w)
			return
		}
		restoreMu.Lock()
		defer restoreMu.Unlock()
		s.configMu.Lock()
		defer s.configMu.Unlock()
		b, settings, ok := s.findBackup(w, r)
		if !ok {
			return
		}
		if !b.Has(backup.PartConfig) {
			JSONError(w, http.StatusConflict, "NO_SETTINGS", "This backup holds no config.json.")
			return
		}
		safety, err := s.Backups.Create(settings, backup.ReasonBeforeRestore)
		if err != nil {
			JSONError(w, http.StatusInternalServerError, "BACKUP_FAILED", "The safety backup before the restore failed, nothing was restored: "+err.Error())
			return
		}
		if err := s.Backups.RestoreConfig(b, "replaced"); err != nil {
			JSONError(w, http.StatusInternalServerError, "RESTORE_FAILED", err.Error())
			return
		}
		logger.Logger.Warn().Str("backup", b.Name).Str("safety_backup", safety.Name).Msg("Settings restored from a backup")
		JSONSuccess(w, http.StatusOK, RestoreSettingsResponse{Restored: b.Name, SafetyBackup: safety.Name})
	}
}

// RecoveryStatus is GET /api/v1/recovery: whether config.json can't be read, why, and the backups
// that can give it back (decisions/261).
type RecoveryStatus struct {
	Active  bool          `json:"active"`
	Path    string        `json:"path,omitempty"`
	Problem string        `json:"problem,omitempty"`
	Empty   bool          `json:"empty,omitempty"`
	Missing bool          `json:"missing,omitempty"`
	Line    int           `json:"line,omitempty"`
	Column  int           `json:"column,omitempty"`
	Backups []backup.Info `json:"backups,omitempty"`
}

// RecoveryChoice is POST /api/v1/recovery.
type RecoveryChoice struct {
	// Action is RecoveryRestore or RecoveryFresh.
	Action string `json:"action"`
	// Backup is the backup whose config.json to restore.
	Backup string `json:"backup,omitempty"`
}

// The two ways out of recovery.
const (
	RecoveryRestore = "restore"
	RecoveryFresh   = "fresh"
)

// Recovery is the daemon's state while config.json can't be read.
type Recovery struct {
	problem *files.UnreadableConfigError
	backups *backup.Manager
	done    chan string
	once    sync.Once
}

// NewRecovery opens recovery for problem.
func NewRecovery(problem *files.UnreadableConfigError, backups *backup.Manager) *Recovery {
	return &Recovery{problem: problem, backups: backups, done: make(chan string, 1)}
}

// Wait blocks until the user restores a backup or starts fresh, and returns which.
func (rec *Recovery) Wait() string { return <-rec.done }

func (rec *Recovery) status() RecoveryStatus {
	st := RecoveryStatus{Active: true, Path: rec.problem.Path, Problem: rec.problem.Error(), Empty: rec.problem.Empty, Missing: rec.problem.Missing,
		Line: rec.problem.Line, Column: rec.problem.Column, Backups: []backup.Info{}}
	if rec.backups != nil {
		list, _ := rec.backups.List(backup.Settings{})
		for _, b := range list {
			if b.Has(backup.PartConfig) {
				st.Backups = append(st.Backups, b)
			}
		}
	}
	return st
}

func handleRecoveryInactive() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusConflict, "NOT_IN_RECOVERY", "config.json reads fine: there is nothing to recover.")
			return
		}
		JSONSuccess(w, http.StatusOK, RecoveryStatus{Active: false})
	}
}

func handleRecovery(rec *Recovery) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			JSONSuccess(w, http.StatusOK, rec.status())
		case http.MethodPost:
			var body RecoveryChoice
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON format")
				return
			}
			switch body.Action {
			case RecoveryRestore:
				if rec.backups == nil {
					backupsUnavailable(w)
					return
				}
				b, err := rec.backups.Find(backup.Settings{}, body.Backup)
				if err != nil || !b.Has(backup.PartConfig) {
					JSONError(w, http.StatusNotFound, "NOT_FOUND", "No backup of the settings by that name.")
					return
				}
				if err := rec.backups.RestoreConfig(b, "broken"); err != nil {
					JSONError(w, http.StatusInternalServerError, "RESTORE_FAILED", err.Error())
					return
				}
				logger.Logger.Warn().Str("backup", b.Name).Msg("Recovery: config.json restored from a backup; the broken one was set aside")
			case RecoveryFresh:
				var aside string
				var err error
				if rec.backups != nil {
					aside, err = rec.backups.CopyAside(backup.PartConfig, "broken")
				} else {
					err = errors.New("backups are not available in this run")
				}
				if err == nil {
					err = writeFreshConfig(rec.problem.Path)
				}
				if err != nil {
					JSONError(w, http.StatusInternalServerError, "RESTORE_FAILED", err.Error())
					return
				}
				logger.Logger.Warn().Str("set_aside", aside).Msg("Recovery: starting with fresh settings; the broken config.json was set aside")
			default:
				JSONError(w, http.StatusBadRequest, "INVALID_ACTION", `The action must be "restore" or "fresh".`)
				return
			}
			JSONSuccess(w, http.StatusOK, map[string]string{"action": body.Action})
			rec.once.Do(func() { rec.done <- body.Action })
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST are allowed")
		}
	}
}

// writeFreshConfig puts the default settings in place of the broken file, with no library: the
// default one (~/Animes) would let the first connection mark a library swap and clear every
// record's library paths (decisions/034). The app then asks for the library like on a first run.
// With records next to it, the anime ids are already media ids: the migration from entry ids must
// not run again on them, which would move every record to another anime (decisions/263). The
// migration then only runs its repair, which drops nothing it can't prove.
func writeFreshConfig(path string) error {
	fresh := files.DefaultConfig()
	fresh.CompletedAnimePath = ""
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "state.db")); err == nil {
		fresh.AnimeIDsAreMediaIDs = true
	}
	data, err := json.MarshalIndent(fresh, "", "  ")
	if err != nil {
		return err
	}
	return backup.WriteFileAtomic(path, data)
}

// RecoveryRoutes is the whole app while config.json can't be read: the sign-in, the recovery
// endpoints and the web UI's files. Everything else answers 503 RECOVERY_REQUIRED.
func (s *Server) RecoveryRoutes(rec *Recovery) *http.ServeMux {
	mux := http.NewServeMux()
	apiMux := http.NewServeMux()
	apiMux.HandleFunc("/api/v1/health", handleHealth(s))
	apiMux.HandleFunc("/api/v1/auth/status", handleAuthStatus(s))
	apiMux.HandleFunc("/api/v1/auth/login", handleAuthLogin(s))
	apiMux.HandleFunc("/api/v1/auth/logout", handleAuthLogout(s))
	apiMux.HandleFunc("/api/v1/auth/setup", handleAuthSetup(s))
	apiMux.HandleFunc("/api/v1/recovery", handleRecovery(rec))
	apiMux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		JSONError(w, http.StatusServiceUnavailable, "RECOVERY_REQUIRED", "config.json can't be read: restore a backup of it or start fresh first.")
	})
	mux.Handle("/api/", ApplyMiddlewares(s.guard(apiMux)))
	mux.Handle("/", loggingMiddleware(s.handleStaticFiles()))
	return mux
}
