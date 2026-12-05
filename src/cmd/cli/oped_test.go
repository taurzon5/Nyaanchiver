package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/api"
)

// opedServer answers every request with data and records "METHOD path body".
func opedServer(t *testing.T, data any) (*httptest.Server, *[]string) {
	t.Helper()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(body)))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(api.SuccessResponse{Success: true, Data: data})
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestAnimesOPEDGet(t *testing.T) {
	srv, calls := opedServer(t, map[string]any{"found": true, "release": "[Grp] Show - Creditless OP & ED", "files": []string{"Show NC/NCOP1.mkv", "Show NC/NCED1.mkv"}})
	stdout, _, err := runCLI(t, "--endpoint", srv.URL, "animes", "op-ed", "get", "21")
	if err != nil {
		t.Fatalf("op-ed get: %v", err)
	}
	if !strings.Contains(stdout, "[Grp] Show - Creditless OP & ED") || !strings.Contains(stdout, "NCED1.mkv") {
		t.Errorf("want the release and its files:\n%s", stdout)
	}
	if want := "POST /api/v1/animes/21/op-ed"; strings.Join(*calls, "\n") != want {
		t.Errorf("requests: got %q, want %q", *calls, want)
	}
}

func TestAnimesOPEDStatus(t *testing.T) {
	srv, calls := opedServer(t, map[string]any{"enabled": true, "source": "queue", "queued": true, "next_search_at": "2026-12-08T10:00:00Z"})
	stdout, _, err := runCLI(t, "--endpoint", srv.URL, "animes", "op-ed", "status", "21")
	if err != nil {
		t.Fatalf("op-ed status: %v", err)
	}
	if !strings.Contains(stdout, "on (its queue's)") || !strings.Contains(stdout, "Queued: next search 2026-12-08") {
		t.Errorf("output:\n%s", stdout)
	}
	if want := "GET /api/v1/animes/21/op-ed"; strings.Join(*calls, "\n") != want {
		t.Errorf("requests: got %q", *calls)
	}
}

func TestAnimesSettingsOPED(t *testing.T) {
	srv, calls := opedServer(t, nil)
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "animes", "settings", "21", "op-ed", "default"); err != nil {
		t.Fatalf("settings op-ed: %v", err)
	}
	if want := `PUT /api/v1/animes/21/settings {"op_ed":"default"}`; strings.Join(*calls, "\n") != want {
		t.Errorf("requests: got %q, want %q", *calls, want)
	}
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "animes", "settings", "21", "op-ed", "maybe"); err == nil {
		t.Error("an unknown value must be refused before any request")
	}
}

func TestQueuesOPEDSetAndGlobal(t *testing.T) {
	srv, calls := opedServer(t, nil)
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "queues", "op-ed", "set", "finished", "on"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "queues", "op-ed", "global", "finished"); err != nil {
		t.Fatalf("global: %v", err)
	}
	want := `PUT /api/v1/queues/finished/op-ed {"on":true}` + "\n" + `DELETE /api/v1/queues/finished/op-ed`
	if got := strings.Join(*calls, "\n"); got != want {
		t.Errorf("requests:\n%s\nwant:\n%s", got, want)
	}
}
