package main

import (
	"strings"
	"testing"
)

// `books add` posts the id and says what it follows; `books settings root none` clears the folder.
func TestBooksAddAndSettings(t *testing.T) {
	srv, calls := opedServer(t, map[string]any{"media_id": 30013, "name": "One Piece", "kind": "manga", "by_hand": true, "auto_downloads": true})
	stdout, _, err := runCLI(t, "--endpoint", srv.URL, "books", "add", "30013")
	if err != nil {
		t.Fatalf("books add: %v", err)
	}
	if !strings.Contains(stdout, "Following One Piece (manga)") {
		t.Errorf("output:\n%s", stdout)
	}
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "books", "settings", "root", "30013", "none"); err != nil {
		t.Fatalf("books settings root: %v", err)
	}
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "books", "settings", "auto-download", "30013", "off"); err != nil {
		t.Fatalf("books settings auto-download: %v", err)
	}
	want := []string{
		`POST /api/v1/books {"media_id":30013}`,
		`PUT /api/v1/books/30013/settings {"root":""}`,
		`PUT /api/v1/books/30013/settings {"auto_download":"off"}`,
	}
	if got := strings.Join(*calls, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

// `books` lists the titles, and says when books are off.
func TestBooksList(t *testing.T) {
	srv, _ := opedServer(t, map[string]any{"enabled": false, "titles": []map[string]any{
		{"media_id": 85470, "name": "Shuumatsu", "kind": "light_novel", "by_hand": true, "auto_downloads": false},
	}})
	stdout, _, err := runCLI(t, "--endpoint", srv.URL, "books")
	if err != nil {
		t.Fatalf("books: %v", err)
	}
	for _, want := range []string{"Books are off", "Shuumatsu", "light novel", "fill order"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("want %q in:\n%s", want, stdout)
		}
	}
}

// `books --account alice --kind manga` keeps the manga on alice's list; the On column names where a
// title is followed from.
func TestBooksListFilters(t *testing.T) {
	srv, _ := opedServer(t, map[string]any{"enabled": true, "titles": []map[string]any{
		{"media_id": 1, "name": "On Alice", "kind": "manga", "lists": []map[string]any{{"account": "anilist:alice", "status": "CURRENT"}}, "auto_downloads": true},
		{"media_id": 2, "name": "On Bob", "kind": "manga", "lists": []map[string]any{{"account": "mal:bob", "status": "CURRENT"}}, "auto_downloads": true},
		{"media_id": 3, "name": "Alice Novel", "kind": "light_novel", "lists": []map[string]any{{"account": "anilist:alice", "status": "PLANNING"}}, "auto_downloads": true},
	}})
	stdout, _, err := runCLI(t, "--endpoint", srv.URL, "books", "--account", "alice", "--kind", "manga")
	if err != nil {
		t.Fatalf("books: %v", err)
	}
	if !strings.Contains(stdout, "On Alice") || strings.Contains(stdout, "On Bob") || strings.Contains(stdout, "Alice Novel") {
		t.Errorf("filtered list:\n%s", stdout)
	}
	if !strings.Contains(stdout, "anilist:alice") {
		t.Errorf("want the list named in the On column:\n%s", stdout)
	}
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "books", "--kind", "comic"); err == nil {
		t.Error("an unknown kind was accepted")
	}
}

// `search-queue` names a book entry as a book title and an OP/ED one as such: neither carries
// episodes, and neither is a missing episode (decisions/232).
func TestSearchQueueNamesBookAndOPEDEntries(t *testing.T) {
	srv, _ := opedServer(t, map[string]any{"budget": 200, "period": "day", "budget_left": 200, "open": true, "entries": []map[string]any{
		{"media_id": 30013, "name": "One Piece", "reason": "book", "episodes": nil, "joined_at": "2026-12-07T10:00:00Z"},
		{"media_id": 9, "name": "Some Show", "reason": "op_ed", "episodes": nil, "joined_at": "2026-12-07T10:00:00Z"},
	}})
	stdout, _, err := runCLI(t, "--endpoint", srv.URL, "search-queue")
	if err != nil {
		t.Fatalf("search-queue: %v", err)
	}
	for _, want := range []string{"book title", "openings and endings", "TITLE"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("want %q in:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "missing episode") {
		t.Errorf("an entry read as a missing episode:\n%s", stdout)
	}
}

// `books download` sends the Nyaa id and the files to leave out, and says what it took.
func TestBooksDownload(t *testing.T) {
	srv, calls := opedServer(t, map[string]any{"hash": "aa", "release": "One Piece v01-02", "files": []string{"a.cbz", "b.cbz"}, "size_bytes": 2 << 30, "volumes": []string{"1-2"}})
	stdout, _, err := runCLI(t, "--endpoint", srv.URL, "books", "download", "30013", "555", "--skip-file", "cover.jpg")
	if err != nil {
		t.Fatalf("books download: %v", err)
	}
	if !strings.Contains(stdout, "Downloading One Piece v01-02: 2 files") || !strings.Contains(stdout, "volumes 1-2") {
		t.Errorf("output:\n%s", stdout)
	}
	if want := `POST /api/v1/books/30013/download {"nyaa_id":555,"skip_files":["cover.jpg"]}`; strings.Join(*calls, "\n") != want {
		t.Errorf("requests: %q, want %q", *calls, want)
	}
}

// `books add --name` follows any series by its name, manga unless told otherwise; an id and a name
// together are refused before any request.
func TestBooksAddByName(t *testing.T) {
	srv, calls := opedServer(t, map[string]any{"media_id": 2000000005, "name": "My Series", "kind": "light_novel", "by_hand": true, "auto_downloads": true})
	stdout, _, err := runCLI(t, "--endpoint", srv.URL, "books", "add", "--name", "My Series", "--kind", "light-novel")
	if err != nil || !strings.Contains(stdout, "Following My Series (light novel)") {
		t.Fatalf("books add --name: %v\n%s", err, stdout)
	}
	if _, _, err := runCLI(t, "--endpoint", srv.URL, "books", "add", "--name", "My Series", "30013"); err == nil {
		t.Error("an id and --name together were accepted")
	}
	if got := strings.Join(*calls, "\n"); got != `POST /api/v1/books {"kind":"light_novel","name":"My Series"}` {
		t.Errorf("requests:\n%s", got)
	}
}
