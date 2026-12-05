package env

import "testing"

func TestGet_NewNameFirstThenOld(t *testing.T) {
	t.Setenv("NYAANCHIVER_X", "")
	t.Setenv("AAD_X", "old")
	if got := Get("X"); got != "old" {
		t.Errorf("only the old name set: got %q, want old", got)
	}
	t.Setenv("NYAANCHIVER_X", "new")
	if got := Get("X"); got != "new" {
		t.Errorf("both set: got %q, want new", got)
	}
}
