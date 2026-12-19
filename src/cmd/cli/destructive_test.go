package main

import (
	"strings"
	"testing"
)

func TestDestructiveCommandsRequireYes(t *testing.T) {
	commands := []struct {
		args    []string
		message string
	}{
		{[]string{"animes", "remove", "1"}, "pass --yes (optional: --delete-episodes --blacklist)"},
		{[]string{"books", "remove", "1"}, "pass --yes"},
		{[]string{"animes", "redownload", "1", "2"}, "pass --yes"},
		{[]string{"animes", "find-again", "1"}, "pass --yes"},
		{[]string{"animes", "delete", "1", "2"}, "pass --yes"},
		{[]string{"animes", "replace", "1", "--magnet", "magnet:?xt=urn:btih:abc"}, "pass --yes"},
		{[]string{"animes", "replace-episode", "1", "2", "--magnet", "magnet:?xt=urn:btih:abc"}, "pass --yes"},
		{[]string{"torrents", "delete", "deadbeef"}, "pass --yes (optional: --keep-data --block)"},
		{[]string{"torrents", "skip", "deadbeef", "1"}, "pass --yes (optional: --block)"},
		{[]string{"auth", "api-key", "--regenerate"}, "pass --yes"},
		{[]string{"backup", "restore-settings", "nyaanchiver-20261207-120000-manual.zip"}, "pass --yes"},
		{[]string{"backup", "restore", "nyaanchiver-20261207-120000-manual.zip"}, "pass --yes (optional: --parts)"},
		{[]string{"recovery", "restore", "nyaanchiver-20261207-120000-manual.zip"}, "pass --yes"},
		{[]string{"recovery", "fresh"}, "pass --yes"},
		{[]string{"update", "install"}, "pass --yes (optional: --version)"},
		{[]string{"library", "adopt"}, "pass --yes"},
	}

	for _, tt := range commands {
		t.Run(strings.Join(tt.args[:2], " "), func(t *testing.T) {
			_, _, err := runCLI(t, append([]string{"--endpoint", "http://127.0.0.1:1"}, tt.args...)...)
			if err == nil {
				t.Fatal("expected CONFIRMATION_REQUIRED, got nil")
			}
			code, exit := cliCode(err)
			if code != "CONFIRMATION_REQUIRED" {
				t.Errorf("code = %q (%v), want CONFIRMATION_REQUIRED", code, err)
			}
			if exit != 2 {
				t.Errorf("exit = %d, want 2", exit)
			}
			if err.Error() != tt.message {
				t.Errorf("message = %q, want %q", err.Error(), tt.message)
			}
			if strings.HasPrefix(err.Error(), "pass --yes --") {
				t.Errorf("optional flags must not look required: %q", err.Error())
			}
		})
	}
}
