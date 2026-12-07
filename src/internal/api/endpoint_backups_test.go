package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/backup"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

func backupServer(t *testing.T) (*Server, string) {
	t.Helper()
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, backup.PartConfig), []byte(`{"check_interval": 30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewServer(":0", nil, &mockFileManager{configs: &files.Config{BackupEnabled: true, BackupIntervalHours: 24, BackupKeep: 5}}, nil)
	s.Backups = backup.New(data, "v1.0.0", nil)
	return s, data
}

func decodeData(t *testing.T, w *httptest.ResponseRecorder, into any) {
	t.Helper()
	var resp struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body %s: %v", w.Body, err)
	}
	if err := json.Unmarshal(resp.Data, into); err != nil {
		t.Fatalf("data %s: %v", resp.Data, err)
	}
}

// Back up now, list, download (decisions/261).
func TestBackups_CreateListDownload(t *testing.T) {
	s, _ := backupServer(t)
	h := s.SetupRoutes()
	w := serve(h, httptest.NewRequest(http.MethodPost, "/api/v1/backups", nil))
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var made backup.Info
	decodeData(t, w, &made)

	w = serve(h, httptest.NewRequest(http.MethodGet, "/api/v1/backups", nil))
	var list BackupsResponse
	decodeData(t, w, &list)
	if !list.Enabled || len(list.Backups) != 1 || list.Backups[0].Name != made.Name || list.Backups[0].Reason != backup.ReasonManual {
		t.Fatalf("list %+v", list)
	}

	w = serve(h, httptest.NewRequest(http.MethodGet, "/api/v1/backups/"+made.Name+"/download", nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/zip" || !bytes.HasPrefix(w.Body.Bytes(), []byte("PK")) {
		t.Errorf("download: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if w := serve(h, httptest.NewRequest(http.MethodGet, "/api/v1/backups/..%2Fconfig.json/download", nil)); w.Code != http.StatusNotFound {
		t.Errorf("a path outside the folder: %d", w.Code)
	}
}

// Restoring the settings while running makes a safety backup first and sets the current file
// aside.
func TestBackups_RestoreSettings(t *testing.T) {
	s, data := backupServer(t)
	h := s.SetupRoutes()
	w := serve(h, httptest.NewRequest(http.MethodPost, "/api/v1/backups", nil))
	var made backup.Info
	decodeData(t, w, &made)
	_ = os.WriteFile(filepath.Join(data, backup.PartConfig), []byte(`{"check_interval": 99}`), 0o600)

	w = serve(h, httptest.NewRequest(http.MethodPost, "/api/v1/backups/"+made.Name+"/restore-settings", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	var out RestoreSettingsResponse
	decodeData(t, w, &out)
	if got, _ := os.ReadFile(filepath.Join(data, backup.PartConfig)); string(got) != `{"check_interval": 30}` {
		t.Errorf("config.json %q", got)
	}
	safety, err := backup.ReadInfo(filepath.Join(data, backup.DefaultFolderName, out.SafetyBackup))
	if err != nil || safety.Reason != backup.ReasonBeforeRestore {
		t.Errorf("safety backup %+v %v", safety, err)
	}
	if body, _ := backup.ReadPart(safety.Path(), backup.PartConfig); string(body) != `{"check_interval": 99}` {
		t.Errorf("the safety backup holds %q", body)
	}
}

func recoveryServer(t *testing.T) (*Server, *Recovery, string, http.Handler) {
	t.Helper()
	data := t.TempDir()
	good := backup.New(data, "v1.0.0", nil)
	_ = os.WriteFile(filepath.Join(data, backup.PartConfig), []byte(`{"check_interval": 30}`), 0o600)
	if _, err := good.Create(backup.Settings{Enabled: true}, backup.ReasonScheduled); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(data, backup.PartConfig), []byte(`{"check_interval": 30,}`), 0o600)
	problem := &files.UnreadableConfigError{Path: filepath.Join(data, backup.PartConfig), Line: 1, Column: 23}
	s := &Server{Backups: good}
	rec := NewRecovery(problem, good)
	return s, rec, data, s.RecoveryRoutes(rec)
}

// While config.json can't be read the app answers only the sign-in and recovery: the page says
// why, lists the backups of the settings, and restoring one ends recovery (decisions/261).
func TestRecovery_RestoreABackup(t *testing.T) {
	_, rec, data, h := recoveryServer(t)
	if w := serve(h, httptest.NewRequest(http.MethodGet, "/api/v1/animes", nil)); w.Code != http.StatusServiceUnavailable {
		t.Errorf("another route during recovery: %d", w.Code)
	}
	w := serve(h, httptest.NewRequest(http.MethodGet, "/api/v1/recovery", nil))
	var st RecoveryStatus
	decodeData(t, w, &st)
	if !st.Active || st.Line != 1 || st.Column != 23 || len(st.Backups) != 1 {
		t.Fatalf("status %+v", st)
	}
	body := `{"action":"restore","backup":"` + st.Backups[0].Name + `"}`
	w = serve(h, httptest.NewRequest(http.MethodPost, "/api/v1/recovery", strings.NewReader(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	if rec.Wait() != RecoveryRestore {
		t.Error("recovery didn't end with restore")
	}
	if got, _ := os.ReadFile(filepath.Join(data, backup.PartConfig)); string(got) != `{"check_interval": 30}` {
		t.Errorf("config.json %q", got)
	}
	if aside, _ := filepath.Glob(filepath.Join(data, "config.json.broken-*")); len(aside) != 1 {
		t.Errorf("broken file not kept: %v", aside)
	}
}

// Starting fresh keeps the broken file and writes the defaults with no library, so nothing can take
// the default folder for a library swap (decisions/034).
func TestRecovery_StartFresh(t *testing.T) {
	_, rec, data, h := recoveryServer(t)
	w := serve(h, httptest.NewRequest(http.MethodPost, "/api/v1/recovery", strings.NewReader(`{"action":"fresh"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("fresh: %d %s", w.Code, w.Body)
	}
	if rec.Wait() != RecoveryFresh {
		t.Error("recovery didn't end fresh")
	}
	var fresh files.Config
	body, err := os.ReadFile(filepath.Join(data, backup.PartConfig))
	if err != nil || json.Unmarshal(body, &fresh) != nil {
		t.Fatalf("fresh config.json %q %v", body, err)
	}
	if fresh.CompletedAnimePath != "" || fresh.CheckInterval == 0 {
		t.Errorf("fresh config: library %q, interval %d", fresh.CompletedAnimePath, fresh.CheckInterval)
	}
	if aside, _ := filepath.Glob(filepath.Join(data, "config.json.broken-*")); len(aside) != 1 {
		t.Errorf("broken file not kept: %v", aside)
	}
}

// Recovery is behind the login like everything else.
func TestRecovery_NeedsTheSignIn(t *testing.T) {
	s, _, _, _ := recoveryServer(t)
	authed, _ := authServer(t)
	setupAccount(t, authed)
	s.Auth = authed.Auth
	h := s.RecoveryRoutes(NewRecovery(&files.UnreadableConfigError{Path: "x", Empty: true}, s.Backups))
	if w := serve(h, authRequest(http.MethodPost, "/api/v1/recovery", `{"action":"fresh"}`, nil)); w.Code != http.StatusUnauthorized {
		t.Errorf("recovery without signing in: %d", w.Code)
	}
}

func TestRecovery_InactiveInANormalRun(t *testing.T) {
	s, _ := backupServer(t)
	w := serve(s.SetupRoutes(), httptest.NewRequest(http.MethodGet, "/api/v1/recovery", nil))
	var st RecoveryStatus
	decodeData(t, w, &st)
	if st.Active {
		t.Error("recovery active in a normal run")
	}
	// A choice sent to a daemon that isn't in recovery is refused, not taken as done.
	w = serve(s.SetupRoutes(), httptest.NewRequest(http.MethodPost, "/api/v1/recovery", strings.NewReader(`{"action":"fresh"}`)))
	if w.Code != http.StatusConflict {
		t.Errorf("a fresh start in a normal run: %d", w.Code)
	}
}

// Starting fresh next to existing records keeps the mark that their anime ids are media ids: the
// migration from entry ids must never run on them again (decisions/263).
func TestRecovery_StartFreshKeepsTheMediaIDMarkWithRecords(t *testing.T) {
	_, rec, data, h := recoveryServer(t)
	if err := os.WriteFile(filepath.Join(data, "state.db"), []byte("records"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := serve(h, httptest.NewRequest(http.MethodPost, "/api/v1/recovery", strings.NewReader(`{"action":"fresh"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("fresh: %d %s", w.Code, w.Body)
	}
	rec.Wait()
	var fresh files.Config
	body, _ := os.ReadFile(filepath.Join(data, backup.PartConfig))
	if err := json.Unmarshal(body, &fresh); err != nil || !fresh.AnimeIDsAreMediaIDs {
		t.Errorf("fresh config next to records: media-id mark %v (%v)", fresh.AnimeIDsAreMediaIDs, err)
	}
}

// A config.json deleted while the daemon was stopped opens recovery with "missing".
func TestRecovery_MissingConfig(t *testing.T) {
	data := t.TempDir()
	rec := NewRecovery(&files.UnreadableConfigError{Path: filepath.Join(data, "config.json"), Missing: true}, backup.New(data, "v1", nil))
	h := (&Server{}).RecoveryRoutes(rec)
	w := serve(h, httptest.NewRequest(http.MethodGet, "/api/v1/recovery", nil))
	var st RecoveryStatus
	decodeData(t, w, &st)
	if !st.Active || !st.Missing || !strings.Contains(st.Problem, "missing") {
		t.Errorf("status %+v", st)
	}
}
