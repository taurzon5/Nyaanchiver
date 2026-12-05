package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/api"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// Every `filters` edit reads the filter and saves it whole; `set` merges a file over it
// (decisions/200).
func TestFiltersCommandsHitTheirEndpoints(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(body)))
		w.Header().Set("Content-Type", "application/json")
		var data any = map[string]string{"message": "ok"}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/filters":
			data = []files.Filter{{ID: "dual", Name: "Dual", Enabled: true, Priority: 20, Lists: []string{"kids"}}}
		case r.Method == http.MethodGet:
			data = api.AnimeFilters{Lists: []string{"kids"}, Filters: []daemon.Filter{{ID: "dual", Name: "Dual", Priority: 20}}}
		case r.Method == http.MethodPost:
			data = files.Filter{ID: "dual", Name: "Dual", Enabled: true}
		case r.Method == http.MethodPut:
			var f files.Filter
			_ = json.Unmarshal(body, &f)
			data = f
		}
		_ = json.NewEncoder(w).Encode(api.SuccessResponse{Success: true, Data: data})
	}))
	defer srv.Close()

	run := func(args ...string) string {
		t.Helper()
		stdout, _, err := runCLI(t, append([]string{"--endpoint", srv.URL}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return stdout
	}
	if out := run("filters"); !strings.Contains(out, "dual  Dual  (priority 20, on, lists kids)") {
		t.Errorf("list:\n%s", out)
	}
	run("filters", "add", "Dual")
	run("filters", "priority", "dual", "30")
	run("filters", "disable", "dual")
	run("filters", "lists", "dual", "kids", "bd")
	file := filepath.Join(t.TempDir(), "f.json")
	if err := os.WriteFile(file, []byte(`{"id":"other","audio_languages":{"match":["en"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run("filters", "set", "dual", file)
	if out := run("filters", "for", "21"); !strings.Contains(out, "dual  Dual  (priority 20)") {
		t.Errorf("for:\n%s", out)
	}
	run("filters", "delete", "dual", "--yes")
	want := []string{
		`GET /api/v1/filters `,
		`POST /api/v1/filters {"name":"Dual"}`,
		`GET /api/v1/filters `,
		`PUT /api/v1/filters/dual {"id":"dual","name":"Dual","enabled":true,"lists":["kids"],"priority":30}`,
		`GET /api/v1/filters `,
		`PUT /api/v1/filters/dual {"id":"dual","name":"Dual","enabled":false,"lists":["kids"],"priority":20}`,
		`GET /api/v1/filters `,
		`PUT /api/v1/filters/dual {"id":"dual","name":"Dual","enabled":true,"lists":["kids","bd"],"priority":20}`,
		`GET /api/v1/filters `,
		`PUT /api/v1/filters/dual {"id":"dual","name":"Dual","enabled":true,"lists":["kids"],"priority":20,"audio_languages":{"match":["en"]}}`,
		`GET /api/v1/animes/21/filters `,
		`DELETE /api/v1/filters/dual `,
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %q", calls)
	}
	for i := range want {
		if strings.TrimSpace(calls[i]) != strings.TrimSpace(want[i]) {
			t.Errorf("call %d = %q, want %q", i, calls[i], want[i])
		}
	}
}
