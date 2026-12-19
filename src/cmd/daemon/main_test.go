package main

import (
	"errors"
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

// A start from the menu entry that another daemon refused opens the running one's web UI, and only
// that: not a start from a script or the CLI (no --from-menu), not without a display, and not for
// another error (decisions/255).
func TestOpenRunningUI(t *testing.T) {
	t.Setenv("PORT", ":8093")
	held := daemonRunningError{dir: "/data", running: " (pid 4242)"}
	for _, tt := range []struct {
		name              string
		err               error
		fromMenu, hasDisp bool
		want              bool
	}{
		{"menu entry, display, daemon running", held, true, true, true},
		{"script or nyaanchiver start", held, false, true, false},
		{"no display", held, true, false, false},
		{"another error", errors.New("permission denied"), true, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var opened string
			got := openRunningUI(tt.err, tt.fromMenu, tt.hasDisp, func(url string) error { opened = url; return nil })
			if got != tt.want || (opened != "") != tt.want {
				t.Fatalf("opened %v (%q), want %v", got, opened, tt.want)
			}
			if tt.want && opened != "http://localhost:8093/" {
				t.Errorf("opened %q, want the running daemon's address from PORT", opened)
			}
		})
	}
	if openRunningUI(held, true, true, func(string) error { return errors.New("no browser") }) {
		t.Error("a browser that failed to open must report false, so the refusal is printed")
	}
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
