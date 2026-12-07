package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/backup"
	"github.com/taurzon5/Nyaanchiver/src/internal/instance"
)

// The CLI sends --api-key when given; else, for a daemon on this machine, the key in its auth.json;
// never this machine's key to another machine's daemon (decisions/234).
func TestResolveAPIKey(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NYAANCHIVER_DATA_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"username":"owner","api_key":"from-file"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	oldEndpoint, oldFlag := apiEndpoint, apiKeyFlag
	t.Cleanup(func() { apiEndpoint, apiKeyFlag = oldEndpoint, oldFlag })

	for _, c := range []struct {
		endpoint, flag, want string
	}{
		{"http://localhost:8091", "", "from-file"},
		{"http://127.0.0.1:8091", "", "from-file"},
		{"http://[::1]:8091", "", "from-file"},
		{"http://nas.lan:8091", "", ""},
		{"http://localhost.evil.example:8091", "", ""},
		{"http://nas.lan:8091", "given", "given"},
		{"http://localhost:8091", "given", "given"},
	} {
		apiEndpoint, apiKeyFlag = c.endpoint, c.flag
		if got := resolveAPIKey(); got != c.want {
			t.Errorf("%s flag=%q: %q, want %q", c.endpoint, c.flag, got, c.want)
		}
	}

	apiEndpoint, apiKeyFlag = "http://localhost:8091", ""
	t.Setenv("NYAANCHIVER_DATA_DIR", t.TempDir())
	if got := resolveAPIKey(); got != "" {
		t.Errorf("no auth.json: %q", got)
	}
}

// `backup restore` with the daemon stopped puts the chosen parts back, after a safety backup of
// what was there, and refuses while a daemon holds the data folder (decisions/261).
func TestBackupRestoreOffline(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NYAANCHIVER_DATA_DIR", dir)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("config.json", `{"check_interval": 30}`)
	write("auth.json", `{"username": "owner"}`)
	made, err := backup.New(dir, "v1", nil).Create(backup.Settings{}, backup.ReasonManual)
	if err != nil {
		t.Fatal(err)
	}
	write("config.json", `{"check_interval": 99}`)
	write("auth.json", `{"username": "other"}`)

	if _, _, err := runCLI(t, "backup", "restore", made.Name, "--parts", "config", "--yes"); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "config.json")); string(got) != `{"check_interval": 30}` {
		t.Errorf("config.json %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "auth.json")); string(got) != `{"username": "other"}` {
		t.Errorf("auth.json was not left alone: %q", got)
	}
	list, _ := backup.New(dir, "v1", nil).List(backup.Settings{})
	if len(list) != 2 || list[0].Reason != backup.ReasonBeforeRestore {
		t.Errorf("no safety backup: %v", list)
	}

	release, err := instance.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, _, err = runCLI(t, "backup", "restore", made.Name, "--yes")
	if code, _ := cliCode(err); code != "DAEMON_RUNNING" {
		t.Errorf("restore with the daemon running: %v", err)
	}
}
