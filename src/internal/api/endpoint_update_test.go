package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/updates"
)

// updateServer is a Server whose updater lives in a temp folder: version installed, latest the
// check "found", and a system path unit watching its request when withUnit.
func updateServer(t *testing.T, installed, latest string, withUnit bool) (*Server, *updates.Installer, *mockFileManager) {
	t.Helper()
	root := t.TempDir()
	in := &updates.Installer{
		DataDir:       filepath.Join(root, "data"),
		Version:       installed,
		GOOS:          "linux",
		SystemUnitDir: filepath.Join(root, "etc"),
		UserUnitDir:   filepath.Join(root, "user"),
		SystemResult:  filepath.Join(root, "var", "update-result"),
		Latest: func() (string, string) {
			if latest == "" {
				return "", ""
			}
			return latest, "https://example.invalid/v" + latest
		},
	}
	for _, d := range []string{in.DataDir, in.SystemUnitDir, filepath.Dir(in.SystemResult)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if withUnit {
		unit := "[Path]\nPathExists=" + in.RequestPath() + "\n"
		if err := os.WriteFile(filepath.Join(in.SystemUnitDir, updates.PathUnitName), []byte(unit), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fm := &mockFileManager{configs: &files.Config{CompletedAnimePath: "/nonexistent", CheckForUpdates: true}}
	return &Server{State: daemon.NewState(), FileManager: fm, Updater: in}, in, fm
}

func updateData[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var resp struct {
		Success bool `json:"success"`
		Data    T    `json:"data"`
		Error   *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unreadable response %q: %v", w.Body.String(), err)
	}
	return resp.Data
}

func callUpdate(s *Server, method, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, "/api/v1/update", nil)
	} else {
		r = httptest.NewRequest(method, "/api/v1/update", strings.NewReader(body))
	}
	handleUpdate(s)(w, r)
	return w
}

func TestGetUpdateSaysWhatIsInstalledAndNewer(t *testing.T) {
	s, _, fm := updateServer(t, "0.2.2-rc.1", "0.2.2-rc.2", true)
	fm.configs.AutoUpdate = true
	w := callUpdate(s, http.MethodGet, "")
	if w.Code != http.StatusOK {
		t.Fatalf("got %d: %s", w.Code, w.Body.String())
	}
	got := updateData[UpdateStatusResponse](t, w)
	if got.Current != "0.2.2-rc.1" || got.Latest != "0.2.2-rc.2" || got.LatestURL == "" ||
		got.Channel != updates.ChannelPreRelease || got.ChannelSetting != "" || !got.AutoUpdate ||
		!got.CanUpdate || got.Mode != updates.ModeSystem || got.State != updates.StateIdle || got.LastResult != nil {
		t.Errorf("GET /update = %+v", got)
	}

	none, _, _ := updateServer(t, "0.2.2", "", false)
	got = updateData[UpdateStatusResponse](t, callUpdate(none, http.MethodGet, ""))
	if got.CanUpdate || got.WhyNotCode != updates.WhyNoUpdater || !strings.Contains(got.WhyNot, "install.sh") || got.Channel != updates.ChannelStable {
		t.Errorf("without the updater: %+v", got)
	}
}

func TestRequestUpdate(t *testing.T) {
	t.Run("the newest on the channel by default", func(t *testing.T) {
		s, in, _ := updateServer(t, "0.2.2", "0.3.0", true)
		w := callUpdate(s, http.MethodPost, "")
		if w.Code != http.StatusAccepted {
			t.Fatalf("got %d: %s", w.Code, w.Body.String())
		}
		got := updateData[UpdateRequestResponse](t, w)
		if got.Tag != "v0.3.0" || got.State != updates.StateRequested || got.ReleaseURL != "https://github.com/taurzon5/Nyaanchiver/releases/tag/v0.3.0" {
			t.Errorf("POST /update = %+v", got)
		}
		if data, _ := os.ReadFile(in.RequestPath()); string(data) != "v0.3.0\n" {
			t.Errorf("request file = %q", data)
		}
		st := updateData[UpdateStatusResponse](t, callUpdate(s, http.MethodGet, ""))
		if st.State != updates.StateRequested || st.Requested != "v0.3.0" {
			t.Errorf("GET after the request: %+v", st)
		}
	})
	t.Run("a version given, without the v", func(t *testing.T) {
		s, in, _ := updateServer(t, "0.2.2", "", true)
		if w := callUpdate(s, http.MethodPost, `{"version":"0.2.3-rc.1"}`); w.Code != http.StatusAccepted {
			t.Fatalf("got %d: %s", w.Code, w.Body.String())
		}
		if data, _ := os.ReadFile(in.RequestPath()); string(data) != "v0.2.3-rc.1\n" {
			t.Errorf("request file = %q", data)
		}
	})

	refusals := []struct {
		name, installed, latest, body string
		withUnit                      bool
		status                        int
		code                          string
	}{
		{"no updater", "0.2.2", "0.3.0", "", false, http.StatusConflict, "UPDATE_UNSUPPORTED"},
		{"nothing newer known", "0.2.2", "", "", true, http.StatusConflict, "NO_UPDATE_KNOWN"},
		{"the same version", "0.2.2", "", `{"version":"v0.2.2"}`, true, http.StatusConflict, "NOT_NEWER"},
		{"a downgrade", "0.2.2", "", `{"version":"v0.2.1"}`, true, http.StatusConflict, "NOT_NEWER"},
		{"an older rc", "0.2.2-rc.2", "", `{"version":"v0.2.2-rc.1"}`, true, http.StatusConflict, "NOT_NEWER"},
		{"not a tag", "0.2.2", "", `{"version":"master"}`, true, http.StatusBadRequest, "INVALID_VERSION"},
		{"a branch-like tag", "0.2.2", "", `{"version":"v0.3.0;reboot"}`, true, http.StatusBadRequest, "INVALID_VERSION"},
		{"not JSON", "0.2.2", "0.3.0", `{`, true, http.StatusBadRequest, "INVALID_JSON"},
		{"a dev build", "dev", "0.3.0", "", true, http.StatusConflict, "UPDATE_UNSUPPORTED"},
	}
	for _, c := range refusals {
		t.Run(c.name, func(t *testing.T) {
			s, in, _ := updateServer(t, c.installed, c.latest, c.withUnit)
			w := callUpdate(s, http.MethodPost, c.body)
			if w.Code != c.status || authErrorCode(t, w) != c.code {
				t.Errorf("got %d %s, want %d %s: %s", w.Code, authErrorCode(t, w), c.status, c.code, w.Body.String())
			}
			if _, err := os.Stat(in.RequestPath()); err == nil {
				t.Error("a refused request was written")
			}
		})
	}

	t.Run("while an update runs", func(t *testing.T) {
		s, in, _ := updateServer(t, "0.2.2", "0.3.0", true)
		result := "tag=v0.3.0\nstatus=running\nstarted_at=2999-01-01T00:00:00Z\nmessage=installing\n\n"
		if err := os.WriteFile(in.SystemResult, []byte(result), 0o644); err != nil {
			t.Fatal(err)
		}
		if w := callUpdate(s, http.MethodPost, ""); w.Code != http.StatusConflict || authErrorCode(t, w) != "UPDATE_RUNNING" {
			t.Errorf("got %d: %s", w.Code, w.Body.String())
		}
	})
	t.Run("only GET and POST", func(t *testing.T) {
		s, _, _ := updateServer(t, "0.2.2", "", true)
		if w := callUpdate(s, http.MethodDelete, ""); w.Code != http.StatusMethodNotAllowed {
			t.Errorf("got %d", w.Code)
		}
	})
	t.Run("no updater wired", func(t *testing.T) {
		w := httptest.NewRecorder()
		handleUpdate(&Server{State: daemon.NewState(), FileManager: &mockFileManager{}})(w, httptest.NewRequest(http.MethodGet, "/api/v1/update", nil))
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("got %d", w.Code)
		}
	})
}

func TestUpdateSettingsSaveOnlyTheirPart(t *testing.T) {
	s, _, fm := updateServer(t, "0.2.2", "", true)
	fm.configs.MinSeeders = 7
	put := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handleUpdateSettings(s)(w, httptest.NewRequest(http.MethodPut, "/api/v1/config/updates", strings.NewReader(body)))
		return w
	}
	if w := put(`{"update_channel":"pre-release"}`); w.Code != http.StatusOK {
		t.Fatalf("got %d: %s", w.Code, w.Body.String())
	}
	if fm.configs.UpdateChannel != "pre-release" || fm.configs.AutoUpdate || fm.configs.MinSeeders != 7 {
		t.Errorf("saved %+v", fm.configs)
	}
	// auto_update alone keeps the channel.
	if w := put(`{"auto_update":true}`); w.Code != http.StatusOK || fm.configs.UpdateChannel != "pre-release" || !fm.configs.AutoUpdate {
		t.Errorf("got %d, saved channel %q auto %v", w.Code, fm.configs.UpdateChannel, fm.configs.AutoUpdate)
	}
	if w := put(`{"update_channel":"nightly"}`); w.Code != http.StatusBadRequest || fm.configs.UpdateChannel != "pre-release" {
		t.Errorf("an unknown channel: got %d, saved %q", w.Code, fm.configs.UpdateChannel)
	}
	if w := put(`{"update_channel":""}`); w.Code != http.StatusOK || fm.configs.UpdateChannel != "" {
		t.Errorf("back to automatic: got %d, saved %q", w.Code, fm.configs.UpdateChannel)
	}
}

// The full save checks the channel too, and a tab older than the settings keeps them.
func TestSaveConfigKeepsOrChecksTheUpdateSettings(t *testing.T) {
	library := t.TempDir()
	fm := &mockFileManager{configs: &files.Config{CompletedAnimePath: library, CheckInterval: 10, EpisodeRetryLimit: 3,
		UpdateChannel: "pre-release", AutoUpdate: true}}
	s := &Server{State: daemon.NewState(), FileManager: fm}
	save := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handleUpdateConfig(s)(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", strings.NewReader(body)))
		return w
	}
	base := `"completed_anime_path":` + jsonString(library) + `,"check_interval":10,"episode_retry_limit":3`
	if w := save(`{` + base + `}`); w.Code != http.StatusOK {
		t.Fatalf("got %d: %s", w.Code, w.Body.String())
	}
	if fm.configs.UpdateChannel != "pre-release" || !fm.configs.AutoUpdate {
		t.Errorf("a body without the update settings dropped them: %q %v", fm.configs.UpdateChannel, fm.configs.AutoUpdate)
	}
	if w := save(`{` + base + `,"update_channel":"weekly"}`); w.Code != http.StatusBadRequest {
		t.Errorf("an unknown channel was saved: %d", w.Code)
	}
	if w := save(`{` + base + `,"update_channel":"stable","auto_update":false}`); w.Code != http.StatusOK ||
		fm.configs.UpdateChannel != "stable" || fm.configs.AutoUpdate {
		t.Errorf("got %d, saved %q %v", w.Code, fm.configs.UpdateChannel, fm.configs.AutoUpdate)
	}
}

// Both routes are behind the login like every other (decisions/234).
func TestUpdateRoutesNeedTheLogin(t *testing.T) {
	s, h := authServer(t)
	setupAccount(t, s)
	for _, r := range []*http.Request{
		authRequest(http.MethodGet, "/api/v1/update", "", nil),
		authRequest(http.MethodPost, "/api/v1/update", `{}`, func(r *http.Request) { r.Header.Set("Origin", "http://nas.lan:8091") }),
		authRequest(http.MethodPut, "/api/v1/config/updates", `{"auto_update":true}`, func(r *http.Request) { r.Header.Set("Origin", "http://nas.lan:8091") }),
	} {
		if w := serve(h, r); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a sign-in: got %d", r.Method, r.URL.Path, w.Code)
		}
	}
}
