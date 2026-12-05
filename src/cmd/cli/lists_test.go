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

// Every `lists` edit reads the list and saves it whole (decisions/199).
func TestListsCommandsHitTheirEndpoints(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(body)))
		w.Header().Set("Content-Type", "application/json")
		var data any = map[string]string{"message": "ok"}
		switch {
		case r.Method == http.MethodGet:
			data = []api.AnimeList{{AnimeList: files.AnimeList{ID: "kids", Name: "Kids", Anime: []int{9},
				Sources: []files.ListSource{{AddedByHand: true}}}, Members: []int{7, 9}}}
		case r.Method == http.MethodPost:
			data = api.AnimeList{AnimeList: files.AnimeList{ID: "kids", Name: "Kids"}}
		case r.Method == http.MethodPut:
			var l files.AnimeList
			_ = json.Unmarshal(body, &l)
			data = api.AnimeList{AnimeList: l}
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
	if out := run("lists"); !strings.Contains(out, "kids  Kids  (1 source(s), 2 anime now)") {
		t.Errorf("list:\n%s", out)
	}
	if out := run("lists", "show", "kids"); !strings.Contains(out, "1. added by hand") || !strings.Contains(out, "Holds now (2): 7, 9") {
		t.Errorf("show:\n%s", out)
	}
	run("lists", "add", "Kids")
	run("lists", "source", "add", "kids", "--account", "anilist:me", "--status", "current")
	run("lists", "anime", "add", "kids", "21")
	run("lists", "except", "add", "kids", "7")
	run("lists", "source", "remove", "kids", "1")
	run("lists", "delete", "kids", "--yes")
	want := []string{
		`GET /api/v1/lists `,
		`GET /api/v1/lists `,
		`POST /api/v1/lists {"name":"Kids"}`,
		`GET /api/v1/lists `,
		`PUT /api/v1/lists/kids {"id":"kids","name":"Kids","sources":[{"added_by_hand":true},{"account":"anilist:me","status":"CURRENT"}],"anime":[9]}`,
		`GET /api/v1/lists `,
		`PUT /api/v1/lists/kids {"id":"kids","name":"Kids","sources":[{"added_by_hand":true}],"anime":[9,21]}`,
		`GET /api/v1/lists `,
		`PUT /api/v1/lists/kids {"id":"kids","name":"Kids","sources":[{"added_by_hand":true}],"anime":[9],"except":[7]}`,
		`GET /api/v1/lists `,
		`PUT /api/v1/lists/kids {"id":"kids","name":"Kids","anime":[9]}`,
		`DELETE /api/v1/lists/kids `,
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %q", calls)
	}
	for i := range want {
		if strings.TrimSpace(calls[i]) != strings.TrimSpace(want[i]) {
			t.Errorf("call %d = %q, want %q", i, calls[i], want[i])
		}
	}
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "lists", "source", "add", "kids", "--account", "mal:me", "--custom-list", "X"); err == nil {
		t.Error("a MAL custom list must be refused before any write")
	}
}
