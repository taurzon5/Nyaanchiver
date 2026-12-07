package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSetupThenVerify(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.HasAccount() || s.SetupCode() == "" || s.Mode() != ModeEnabled {
		t.Fatalf("fresh store: account %v, code %q, mode %q", s.HasAccount(), s.SetupCode(), s.Mode())
	}
	if err := s.Setup("owner", "correct horse"); err != nil {
		t.Fatal(err)
	}
	if !s.HasAccount() || s.SetupCode() != "" || s.APIKey() == "" {
		t.Fatalf("after setup: account %v, code %q, key %q", s.HasAccount(), s.SetupCode(), s.APIKey())
	}
	if !s.VerifyPassword("owner", "correct horse") {
		t.Error("right password refused")
	}
	if s.VerifyPassword("owner", "wrong horse") || s.VerifyPassword("other", "correct horse") {
		t.Error("wrong name or password accepted")
	}
	if err := s.Setup("again", "another password"); err != ErrAccountExists {
		t.Errorf("second setup: %v, want ErrAccountExists", err)
	}

	// A restart reads the same account and keeps the sessions it signed.
	token, _, err := s.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !again.HasAccount() || !again.VerifyPassword("owner", "correct horse") || again.APIKey() != s.APIKey() {
		t.Error("restart lost the account")
	}
	if _, ok := again.CheckSession(token); !ok {
		t.Error("restart signed the session out")
	}
	if again.SetupCode() != "" {
		t.Error("setup code made although the account exists")
	}
}

// auth.json holds the password hash, the API key and the session secret: only the daemon's user
// reads it, and the password itself is never in it.
func TestFileIsPrivateAndHoldsNoPassword(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	if err := s.Setup("owner", "correct horse"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("auth.json mode %o, want 600", perm)
	}
	data, _ := os.ReadFile(filepath.Join(dir, FileName))
	if strings.Contains(string(data), "correct horse") {
		t.Error("auth.json holds the password in clear")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".auth-*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestBrokenFileStopsTheStart(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Error("a broken auth.json opened as if there were no account")
	}
}

func TestValidation(t *testing.T) {
	s, _ := Open(t.TempDir())
	for _, c := range []struct{ user, pass string }{
		{"", "long enough"},
		{" owner", "long enough"},
		{strings.Repeat("a", MaxUsernameLength+1), "long enough"},
		{"owner", "short"},
		{"owner", strings.Repeat("p", MaxPasswordLength+1)},
	} {
		if err := s.Setup(c.user, c.pass); err == nil {
			t.Errorf("Setup(%q, %d chars) accepted", c.user, len(c.pass))
		}
	}
	if s.HasAccount() {
		t.Error("a refused setup made the account")
	}
}

func TestSessions(t *testing.T) {
	s, _ := Open(t.TempDir())
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if _, _, err := s.NewSession(); err != ErrNoAccount {
		t.Errorf("session before setup: %v", err)
	}
	_ = s.Setup("owner", "correct horse")
	token, expires, err := s.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := s.CheckSession(token); !ok || !got.Equal(expires) {
		t.Fatalf("fresh session: %v %v", got, ok)
	}
	if s.NeedsRefresh(expires) {
		t.Error("a fresh session asks for a refresh")
	}

	// Tampered, forged or expired sessions are refused.
	for name, bad := range map[string]string{
		"empty":     "",
		"no mac":    strings.Split(token, ".")[0],
		"other mac": token[:len(token)-2] + "xx",
		"other name": func() string {
			parts := strings.Split(token, ".")
			parts[1] = "b3RoZXI" // "other"
			return strings.Join(parts, ".")
		}(),
	} {
		if _, ok := s.CheckSession(bad); ok {
			t.Errorf("%s session accepted", name)
		}
	}
	now = now.Add(SessionLifetime/2 + time.Hour)
	if _, ok := s.CheckSession(token); !ok || !s.NeedsRefresh(expires) {
		t.Error("a session in its second half isn't valid and due for refresh")
	}
	now = expires
	if _, ok := s.CheckSession(token); ok {
		t.Error("an expired session accepted")
	}
}

// Changing the password signs everyone out.
func TestPasswordChangeSignsOut(t *testing.T) {
	s, _ := Open(t.TempDir())
	_ = s.Setup("owner", "correct horse")
	token, _, _ := s.NewSession()
	if err := s.SetPassword("battery staple"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.CheckSession(token); ok {
		t.Error("a session from before the change still works")
	}
	if s.VerifyPassword("owner", "correct horse") || !s.VerifyPassword("owner", "battery staple") {
		t.Error("the new password isn't the one checked")
	}
}

func TestAPIKey(t *testing.T) {
	s, _ := Open(t.TempDir())
	if s.CheckAPIKey("") || s.CheckAPIKey("anything") {
		t.Error("a key works before setup")
	}
	if _, err := s.RegenerateAPIKey(); err != ErrNoAccount {
		t.Errorf("regenerate before setup: %v", err)
	}
	_ = s.Setup("owner", "correct horse")
	old := s.APIKey()
	if !s.CheckAPIKey(old) || s.CheckAPIKey("") {
		t.Error("the key isn't checked right")
	}
	key, err := s.RegenerateAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	if key == old || s.CheckAPIKey(old) || !s.CheckAPIKey(key) {
		t.Error("the old key still works or the new one doesn't")
	}
}

func TestSetupCodeAndMode(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	code := s.SetupCode()
	if len(code) != 9 || code[4] != '-' {
		t.Errorf("setup code %q", code)
	}
	if !s.CheckSetupCode(strings.ToLower(strings.ReplaceAll(code, "-", " "))) || s.CheckSetupCode("") || s.CheckSetupCode("AAAA-AAAA") && code != "AAAA-AAAA" {
		t.Error("setup code check")
	}
	if err := s.SetMode("sometimes"); err != ErrBadMode {
		t.Errorf("bad mode: %v", err)
	}
	if err := s.SetMode(ModeDisabledForLocal); err != nil {
		t.Fatal(err)
	}
	again, _ := Open(dir)
	if again.Mode() != ModeDisabledForLocal {
		t.Errorf("mode after restart %q", again.Mode())
	}
}

func TestInternalToken(t *testing.T) {
	s, _ := Open(t.TempDir())
	if !s.CheckInternalToken(s.InternalToken()) || s.CheckInternalToken("") || s.CheckInternalToken("x") {
		t.Error("internal token check")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }
	for i := 0; i < freeAttempts-1; i++ {
		l.Failed("1.2.3.4")
	}
	if w := l.Wait("1.2.3.4"); w != 0 {
		t.Fatalf("waiting after %d misses: %v", freeAttempts-1, w)
	}
	l.Failed("1.2.3.4")
	if w := l.Wait("1.2.3.4"); w != firstWait {
		t.Errorf("after %d misses wait %v, want %v", freeAttempts, w, firstWait)
	}
	if w := l.Wait("5.6.7.8"); w != 0 {
		t.Error("another client waits too")
	}
	l.Failed("1.2.3.4")
	if w := l.Wait("1.2.3.4"); w != 2*firstWait {
		t.Errorf("next miss wait %v, want %v", w, 2*firstWait)
	}
	for i := 0; i < 20; i++ {
		l.Failed("1.2.3.4")
	}
	if w := l.Wait("1.2.3.4"); w != maxWait {
		t.Errorf("wait capped at %v, got %v", maxWait, w)
	}
	l.Succeeded("1.2.3.4")
	if w := l.Wait("1.2.3.4"); w != 0 {
		t.Error("a right answer didn't clear the count")
	}
	l.Failed("9.9.9.9")
	now = now.Add(forgetAfter + time.Minute)
	if w := l.Wait("9.9.9.9"); w != 0 || len(l.clients) != 0 {
		t.Error("an old miss isn't forgotten")
	}
}
