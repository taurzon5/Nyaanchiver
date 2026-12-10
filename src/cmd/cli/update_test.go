package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/api"
	"github.com/taurzon5/Nyaanchiver/src/internal/updates"
)

// fakeUpdateDaemon answers GET/POST /update and PUT /config/updates, recording what it was sent.
type fakeUpdateDaemon struct {
	status      api.UpdateStatusResponse
	method      string
	path        string
	body        string
	refuse      string // an error code POST answers with
	refuseExtra string
}

func (f *fakeUpdateDaemon) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.method, f.path, f.body = r.Method, r.URL.Path, string(b)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/update":
			_ = json.NewEncoder(w).Encode(api.SuccessResponse{Success: true, Data: f.status})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/update" && f.refuse != "":
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(api.SuccessResponse{Success: false, Error: &api.ErrorInfo{Code: f.refuse, Message: f.refuseExtra}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/update":
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(api.SuccessResponse{Success: true, Data: api.UpdateRequestResponse{
				State: "requested", Tag: "v0.3.0", ReleaseURL: "https://github.com/taurzon5/Nyaanchiver/releases/tag/v0.3.0"}})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/config/updates":
			_ = json.NewEncoder(w).Encode(api.SuccessResponse{Success: true, Data: map[string]string{"message": "ok"}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestUpdateStatusSaysWhatItCanDo(t *testing.T) {
	f := &fakeUpdateDaemon{status: api.UpdateStatusResponse{
		Current: "0.2.2-rc.1", Latest: "0.2.2-rc.2", LatestURL: "https://example.invalid/rc2", Channel: "pre-release",
		CheckForUpdates: true, CanUpdate: true, Mode: "system", State: "failed",
		LastResult: &updates.Result{Tag: "v0.2.2-rc.2", Status: "failed", Message: "install.sh of v0.2.2-rc.2 failed (exit 1)", Output: "error: no zip"},
	}}
	srv := f.server(t)
	out, _, err := runCLI(t, "--endpoint", srv.URL, "update")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	for _, want := range []string{"Installed:    0.2.2-rc.1", "pre-release (automatic)", "v0.2.2-rc.2  https://example.invalid/rc2",
		"system install", "Last update:  v0.2.2-rc.2 failed", "error: no zip"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	f.status = api.UpdateStatusResponse{Current: "0.2.2", Channel: "stable", ChannelSetting: "stable", State: "idle",
		WhyNot: "This runs in a container: update its image instead.", WhyNotCode: "docker"}
	out, _, err = runCLI(t, "--endpoint", srv.URL, "update")
	if err != nil || !strings.Contains(out, "not available: This runs in a container") || strings.Contains(out, "(automatic)") ||
		!strings.Contains(out, "unknown: the update check is off") {
		t.Errorf("err %v, output:\n%s", err, out)
	}

	out, _, err = runCLI(t, "--endpoint", srv.URL, "--json", "update")
	if err != nil || decodeJSON(t, out).(map[string]any)["why_not_code"] != "docker" {
		t.Errorf("--json: err %v\n%s", err, out)
	}
}

func TestUpdateInstall(t *testing.T) {
	f := &fakeUpdateDaemon{}
	srv := f.server(t)
	out, _, err := runCLI(t, "--endpoint", srv.URL, "update", "install", "--version", "v0.3.0", "--yes")
	if err != nil {
		t.Fatalf("update install: %v", err)
	}
	if f.method != http.MethodPost || f.path != "/api/v1/update" || !strings.Contains(f.body, `"version":"v0.3.0"`) {
		t.Errorf("request = %s %s %s", f.method, f.path, f.body)
	}
	if !strings.Contains(out, "Update to v0.3.0 requested") || !strings.Contains(out, "releases/tag/v0.3.0") {
		t.Errorf("output:\n%s", out)
	}

	// No version: the body asks for none, the daemon picks the newest on the channel.
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "update", "install", "--yes"); err != nil || strings.Contains(f.body, "version") {
		t.Errorf("err %v, body %s", err, f.body)
	}

	f.refuse, f.refuseExtra = "NOT_NEWER", "v0.2.1 is not newer than the installed 0.2.2"
	_, _, err = runCLI(t, "--endpoint", srv.URL, "update", "install", "--version", "v0.2.1", "--yes")
	if code, _ := cliCode(err); code != "NOT_NEWER" || !strings.Contains(err.Error(), "not newer") {
		t.Errorf("a refusal: %v", err)
	}
}

func TestUpdateSettings(t *testing.T) {
	f := &fakeUpdateDaemon{}
	srv := f.server(t)
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "update", "settings", "--channel", "auto"); err != nil {
		t.Fatal(err)
	}
	if f.method != http.MethodPut || f.path != "/api/v1/config/updates" || f.body != `{"update_channel":""}` {
		t.Errorf("--channel auto sent %s %s %q", f.method, f.path, f.body)
	}
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "update", "settings", "--auto-update=false"); err != nil {
		t.Fatal(err)
	}
	if f.body != `{"auto_update":false}` {
		t.Errorf("--auto-update=false sent %q", f.body)
	}
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "update", "settings", "--channel", "pre-release", "--auto-update"); err != nil ||
		!strings.Contains(f.body, `"update_channel":"pre-release"`) || !strings.Contains(f.body, `"auto_update":true`) {
		t.Errorf("err %v, body %q", err, f.body)
	}
	for _, args := range [][]string{{"--channel", "nightly"}, {}} {
		_, _, err := runCLI(t, append([]string{"--endpoint", srv.URL, "update", "settings"}, args...)...)
		if code, exit := cliCode(err); code != "INVALID_ARGS" || exit != 2 {
			t.Errorf("%v: %v", args, err)
		}
	}
}
