package main

import (
	"os"
	"path/filepath"
	"testing"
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
