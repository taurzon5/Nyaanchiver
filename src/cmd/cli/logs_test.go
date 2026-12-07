package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `logs` reads a daemon.log holding a line over bufio.Scanner's 64 KiB (a stack trace, a response
// body): it used to fail until the log rotated.
func TestLogsReadALineLongerThan64KiB(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NYAANCHIVER_DATA_DIR", dir)
	long := `{"level":"info","message":"` + strings.Repeat("x", 100*1024) + `"}`
	first := `{"level":"warn","message":"first"}`
	if err := os.WriteFile(filepath.Join(dir, "daemon.log"), []byte(first+"\n"+long+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The search keeps the long line out of the output, which a pipe couldn't hold, but it is read.
	stdout, _, err := runCLI(t, "--json", "logs", "--search", "first")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Lines []string `json:"lines"`
		Total int      `json:"total"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("%v: %.200s", err, stdout)
	}
	if got.Total != 2 || len(got.Lines) != 1 || got.Lines[0] != first {
		t.Errorf("got %d of %d lines: %q, want first of 2", len(got.Lines), got.Total, got.Lines)
	}
}
