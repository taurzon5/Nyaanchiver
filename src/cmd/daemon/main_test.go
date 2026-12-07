package main

import (
	"github.com/taurzon5/Nyaanchiver/src/internal/datadir"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A second daemon on the same data folder (the menu entry while the service runs) is refused before
// it writes anything: the running daemon's PID file stays as it is (decisions/255).
func TestSecondDaemonLeavesTheRunningOnesPIDFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	dir, err := datadir.Path()
	if err != nil {
		t.Fatal(err)
	}
	pidPath := filepath.Join(dir, pidFileName)

	release, pidErr, err := claimDataDir()
	if err != nil || pidErr != nil {
		t.Fatalf("first claim: %v, %v", err, pidErr)
	}
	if pid, _ := os.ReadFile(pidPath); string(pid) != strconv.Itoa(os.Getpid()) {
		t.Errorf("daemon.pid = %q, want this process", pid)
	}
	// Stands for the running daemon's own pid.
	if err := os.WriteFile(pidPath, []byte("4242"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, _, err := claimDataDir(); err == nil || !strings.Contains(err.Error(), "already running") || !strings.Contains(err.Error(), "4242") {
		t.Errorf("second claim = %v, want already running with the running pid", err)
	}
	if pid, _ := os.ReadFile(pidPath); string(pid) != "4242" {
		t.Errorf("the second daemon rewrote daemon.pid: %q", pid)
	}

	release()
	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Errorf("release left daemon.pid: %v", err)
	}
	again, _, err := claimDataDir()
	if err != nil {
		t.Fatalf("claim after the release: %v", err)
	}
	again()
}

// PORT is a bare port or a host and port: "127.0.0.1:8091" listens on that address only, and used
// to become ":127.0.0.1:8091", which no listener takes.
func TestGetPortTakesABarePortOrAHostAndPort(t *testing.T) {
	for port, want := range map[string]string{
		"":               ":8091",
		"8091":           ":8091",
		":9000":          ":9000",
		"127.0.0.1:8091": "127.0.0.1:8091",
		"[::1]:8091":     "[::1]:8091",
		" 8092 ":         ":8092",
	} {
		t.Setenv("PORT", port)
		if got := getPort(); got != want {
			t.Errorf("PORT=%q: getPort() = %q, want %q", port, got, want)
		}
	}
}
