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
