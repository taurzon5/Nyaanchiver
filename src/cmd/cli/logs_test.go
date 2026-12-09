package main

import (
	"bytes"
	"compress/gzip"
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

// `logs files` lists daemon.log and the rotated files; `logs --file NAME` reads one of them.
func TestLogsFilesAndAnOlderFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NYAANCHIVER_DATA_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "daemon.log"), []byte(`{"level":"info","message":"now"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rotated := "daemon-2026-12-06T09-30-00.000.log.gz"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write([]byte(`{"level":"warn","message":"old"}` + "\n"))
	_ = gz.Close()
	if err := os.WriteFile(filepath.Join(dir, rotated), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, _, err := runCLI(t, "--json", "logs", "files")
	if err != nil {
		t.Fatal(err)
	}
	var files []struct {
		Name    string `json:"name"`
		Current bool   `json:"current"`
	}
	if err := json.Unmarshal([]byte(stdout), &files); err != nil {
		t.Fatalf("%v: %.200s", err, stdout)
	}
	if len(files) != 2 || files[0].Name != "daemon.log" || !files[0].Current || files[1].Name != rotated {
		t.Fatalf("files = %+v, want daemon.log then %s", files, rotated)
	}

	stdout, _, err = runCLI(t, "--json", "logs", "--file", rotated)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Lines []string `json:"lines"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("%v: %.200s", err, stdout)
	}
	if len(got.Lines) != 1 || !strings.Contains(got.Lines[0], `"old"`) {
		t.Errorf("lines = %q, want the rotated file's line", got.Lines)
	}
	if _, _, err := runCLI(t, "logs", "--file", "config.json"); err == nil {
		t.Error("`logs --file config.json` read a file that is not a log")
	}
}
