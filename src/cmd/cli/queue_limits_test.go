package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/api"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// `queues limits set` keeps the limits its flags don't name (decisions/197); `global` clears them.
func TestQueueLimitsCommandsHitTheirEndpoint(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(body)))
		w.Header().Set("Content-Type", "application/json")
		var data any = map[string]string{"message": "ok"}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/queues":
			seeders := 1
			data = []api.Queue{
				{ID: "default", Name: "Default", Default: true, Animes: []int{}},
				{ID: "bd", Name: "BD", Animes: []int{}, Limits: &files.QueueLimits{MinSeeders: &seeders}},
			}
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/config":
			data = files.Config{MaxBatchTorrentSizeGB: 100, MaxEpisodeTorrentSizeGB: 5, MinSeeders: 3}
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
	run("queues", "limits", "set", "bd", "--pack-gb", "300")
	run("queues", "limits", "global", "bd")
	if out := run("queues", "limits", "get", "bd"); !strings.Contains(out, "Pack ceiling:    100 GiB (global)") || !strings.Contains(out, "Min seeders:     1 (its own)") {
		t.Errorf("get:\n%s", out)
	}
	want := []string{
		`GET /api/v1/queues `,
		`PUT /api/v1/queues/bd/limits {"max_batch_torrent_size_gb":300,"min_seeders":1}`,
		`DELETE /api/v1/queues/bd/limits `,
		`GET /api/v1/queues `,
		`GET /api/v1/config `,
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %q", calls)
	}
	for i := range want {
		if strings.TrimSpace(calls[i]) != strings.TrimSpace(want[i]) {
			t.Errorf("call %d = %q, want %q", i, calls[i], want[i])
		}
	}
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "queues", "limits", "set", "bd"); err == nil {
		t.Error("set with no limit named must be refused")
	}
}
