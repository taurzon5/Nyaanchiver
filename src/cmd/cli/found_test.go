package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/api"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// TestFoundCommands: every found subcommand hits its endpoint.
func TestFoundCommands(t *testing.T) {
	var calls []string
	var animeBody api.FoundAnimeRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/anime") {
			_ = json.NewDecoder(r.Body).Decode(&animeBody)
		}
		w.Header().Set("Content-Type", "application/json")
		var data any = files.FoundFile{ID: "abc", Path: "/media/old/a.mkv", AnimeName: "Frieren", NyaaID: 123}
		switch {
		case r.Method == http.MethodGet:
			data = api.FoundFilesResponse{Files: []files.FoundFile{{ID: "abc", State: files.FoundUnmatched, Path: "/media/old/a.mkv", Size: 350 << 20, AnimeName: "Frieren"}}}
		case strings.HasSuffix(r.URL.Path, "/scan"):
			data = map[string]any{"running": true, "folder": "/media/old"}
		}
		_ = json.NewEncoder(w).Encode(api.SuccessResponse{Success: true, Data: data})
	}))
	defer srv.Close()

	stdout, _, err := runCLI(t, "--endpoint", srv.URL, "found")
	if err != nil || !strings.Contains(stdout, "a.mkv") || !strings.Contains(stdout, "350.0 MiB") {
		t.Fatalf("found: %v, stdout %q", err, stdout)
	}
	for _, args := range [][]string{
		{"found", "scan", "/media/old"},
		{"found", "anime", "abc", "21", "--folder"},
		{"found", "torrent", "abc", "https://nyaa.si/view/123"},
		{"found", "retry", "abc"},
		{"found", "forget", "abc"},
	} {
		if _, _, err := runCLI(t, append([]string{"--endpoint", srv.URL}, args...)...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if animeBody.AnimeID != 21 || !animeBody.SameFolder {
		t.Errorf("anime body = %+v", animeBody)
	}
	want := []string{"GET /api/v1/found-files", "POST /api/v1/found-files/scan", "POST /api/v1/found-files/abc/anime",
		"POST /api/v1/found-files/abc/torrent", "POST /api/v1/found-files/abc/retry", "DELETE /api/v1/found-files/abc"}
	if strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Errorf("calls = %v, want %v", calls, want)
	}
}
