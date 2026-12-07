package api

import (
	"encoding/json"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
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
