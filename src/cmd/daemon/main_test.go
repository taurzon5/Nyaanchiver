package main

import "testing"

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
