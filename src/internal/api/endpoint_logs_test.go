package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/diagnostics"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// A daemon.log line over bufio.Scanner's 64 KiB (a stack trace, a response body) is served whole:
// it used to fail the Logs page until the log rotated.
func TestLogsServeALineLongerThan64KiB(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	path, err := logger.GetExpectedLogFilePath()
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 100*1024)
	if err := os.WriteFile(path, []byte("first\n"+long+"\nlast\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	handleLogs(&Server{})(w, httptest.NewRequest(http.MethodGet, "/api/v1/logs?lines=2", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("got %d: %.200s", w.Code, w.Body.String())
	}
	var resp struct {
		Data LogsResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if got := resp.Data.Lines; len(got) != 2 || got[0] != long || got[1] != "last" {
		t.Errorf("got %d lines, want the long one whole and the last", len(got))
	}
}

// The log viewer's older files: /logs/files lists them (daemon.log first), /logs?file= reads one,
// decompressed, and a name that is not a log file is 404 with nothing read.
func TestLogs_TheViewerReadsAnOlderFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	path, err := logger.GetExpectedLogFilePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("now\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rotated := "daemon-2026-12-06T09-30-00.000.log.gz"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write([]byte("old 1\nold 2\n"))
	_ = gz.Close()
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), rotated), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	handleLogFiles(&Server{})(w, httptest.NewRequest(http.MethodGet, "/api/v1/logs/files", nil))
	var list struct {
		Data []diagnostics.LogFile `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != http.StatusOK {
		t.Fatalf("files: %d %v: %.200s", w.Code, err, w.Body.String())
	}
	if len(list.Data) != 2 || list.Data[0].Name != "daemon.log" || !list.Data[0].Current || list.Data[1].Name != rotated {
		t.Fatalf("files = %+v, want daemon.log then %s", list.Data, rotated)
	}

	w = httptest.NewRecorder()
	handleLogs(&Server{})(w, httptest.NewRequest(http.MethodGet, "/api/v1/logs?lines=1&file="+rotated, nil))
	var resp struct {
		Data LogsResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || w.Code != http.StatusOK {
		t.Fatalf("file: %d %v: %.200s", w.Code, err, w.Body.String())
	}
	if got := resp.Data.Lines; len(got) != 1 || got[0] != "old 2" {
		t.Errorf("lines = %q, want the rotated file's last line", got)
	}

	w = httptest.NewRecorder()
	handleLogs(&Server{})(w, httptest.NewRequest(http.MethodGet, "/api/v1/logs?file=..%2Fconfig.json", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("a name that is not a log file answered %d, want 404", w.Code)
	}
}
