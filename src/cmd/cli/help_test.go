package main

import (
	"strings"
	"testing"
)

// v3 makes flags persistent; here a flag belongs only to the command that declares it, as in v2.
func TestParentFlagsAreNotAcceptedBySubcommands(t *testing.T) {
	_, _, err := runCLI(t, "--endpoint", "http://127.0.0.1:1", "animes", "add", "5", "--type", "airing")
	if err == nil || err.Error() != "flag provided but not defined: -type" {
		t.Fatalf("err = %v, want flag provided but not defined: -type", err)
	}
	stdout, _, err := runCLI(t, "logs", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout, "GLOBAL OPTIONS") || strings.Contains(stdout, "--endpoint") {
		t.Errorf("a command's help lists the root's flags:\n%s", stdout)
	}
}

func TestHelpKeepsV2Format(t *testing.T) {
	root, _, err := runCLI(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"nyaanchiver [global options] command [command options]",
		"--endpoint value, --url value  API endpoint URL (default: \"http://localhost:8091\") [$NYAANCHIVER_API_ENDPOINT, $AAD_API_ENDPOINT]",
		"Output the API data value as JSON (default: false)",
		"--version                      print the version (default: false)",
	} {
		if !strings.Contains(root, want) {
			t.Errorf("root help is missing %q:\n%s", want, root)
		}
	}

	sub, _, err := runCLI(t, "queues", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"nyaanchiver queues [command options]", "help, h"} {
		if !strings.Contains(sub, want) {
			t.Errorf("queues help is missing %q:\n%s", want, sub)
		}
	}

	leaf, _, err := runCLI(t, "logs", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(leaf, "--lines value, -n value   Number of lines to load (default: 1000)") {
		t.Errorf("logs help lost v2's flag line:\n%s", leaf)
	}
}

// A flag-parse error prints "Incorrect Usage" and the command's help on stdout, worded as v2 (Go's
// flag package) worded it.
func TestUsageErrorIsWordedAsV2(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"logs", "-n", "abc"}, `invalid value "abc" for flag -n: parse error`},
		{[]string{"logs", "-n", "99999999999999999999"}, `invalid value "99999999999999999999" for flag -n: value out of range`},
		{[]string{"animes", "remove", "1", "--yes=maybe"}, `invalid boolean value "maybe" for -yes: parse error`},
		{[]string{"logs", "--lines"}, "flag needs an argument: -lines"},
	}
	for _, tt := range tests {
		stdout, stderr, err := runCLI(t, append([]string{"--endpoint", "http://127.0.0.1:1"}, tt.args...)...)
		if err == nil || err.Error() != tt.want {
			t.Errorf("%v: err = %v, want %s", tt.args, err, tt.want)
			continue
		}
		if !strings.HasPrefix(stdout, "Incorrect Usage: "+tt.want+"\n\nNAME:") {
			t.Errorf("%v: stdout =\n%s", tt.args, stdout)
		}
		if stderr != "" {
			t.Errorf("%v: stderr = %q", tt.args, stderr)
		}
	}

	// A leaf's usage error lists the help command, as v2's did. (logs is no leaf since logs export.)
	stdout, _, _ := runCLI(t, "--endpoint", "http://127.0.0.1:1", "animes", "remove", "1", "--yes=maybe")
	if !strings.Contains(stdout, "COMMANDS:\n   help, h") {
		t.Errorf("leaf usage error lost its COMMANDS section:\n%s", stdout)
	}
}
