// Package auth keeps the app's login: one account (a name and a password hash), the API key the
// CLI and scripts send, the secret that signs the session cookies, and who may skip the login
// (decisions/234). All of it lives in auth.json in the data folder, readable by the daemon's user
// only. Sessions are signed, not stored: signing in writes nothing, and a restart keeps everyone
// signed in. Changing the password changes the secret, which signs everyone out.
package auth

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Who has to sign in (the auth_required setting).
const (
	// ModeEnabled: every request signs in, from this machine too. The CLI and the tray send the
	// API key. The default: a request through Docker or a reverse proxy can't be told apart from a
	// stranger's.
	ModeEnabled = "enabled"
	// ModeDisabledForLocal: a request from this machine (127.0.0.1, addressed to a loopback name,
	// not forwarded by a proxy) skips the login; anything from the network signs in.
	ModeDisabledForLocal = "disabled_for_local"
)

// FileName is the store's file in the data folder.
const FileName = "auth.json"

const (
	// SessionLifetime is how long a sign-in lasts. A session used in its second half gets a fresh
	// cookie, so someone who opens the app every few weeks never signs in again.
	SessionLifetime = 30 * 24 * time.Hour

	pbkdf2Iterations = 600_000 // OWASP's figure for PBKDF2-HMAC-SHA256 (2023)
	saltBytes        = 16
	keyBytes         = 32

	// MinPasswordLength and MaxPasswordLength bound a new password. The maximum keeps a hash from
	// being asked to chew on megabytes.
	MinPasswordLength = 8
	MaxPasswordLength = 256
	// MaxUsernameLength bounds the account name.
	MaxUsernameLength = 64
)

var (
	ErrAccountExists  = errors.New("an account already exists")
	ErrNoAccount      = errors.New("no account has been created yet")
	ErrBadUsername    = fmt.Errorf("the username must be 1 to %d characters, with no spaces at either end", MaxUsernameLength)
	ErrBadPassword    = fmt.Errorf("the password must be %d to %d characters", MinPasswordLength, MaxPasswordLength)
	ErrBadMode        = fmt.Errorf("the mode must be %q or %q", ModeEnabled, ModeDisabledForLocal)
	ErrWrongSetupCode = errors.New("the setup code is wrong")
)

type passwordHash struct {
	Algorithm  string `json:"algorithm"`
	Iterations int    `json:"iterations"`
	Salt       string `json:"salt"`
	Hash       string `json:"hash"`
}

// record is auth.json.
type record struct {
	Username      string        `json:"username,omitempty"`
	Password      *passwordHash `json:"password,omitempty"`
	APIKey        string        `json:"api_key,omitempty"`
	SessionSecret string        `json:"session_secret,omitempty"`
	Mode          string        `json:"mode,omitempty"`
}

// Store is the login's state. Safe for concurrent use.
type Store struct {
	path string
	now  func() time.Time

	mu  sync.RWMutex
	rec record

	// setupCode lets the first account be made from another machine: printed in the daemon's log
	// at start while there is no account, never written to disk.
	setupCode string
	// internalToken signs in the daemon's own requests (the tray), made at each start and kept in
	// memory.
	internalToken string

	// hashing caps the password hashes running at once: a flood of sign-ins can't take every core.
	hashing chan struct{}

	Limiter *Limiter
}

// Open reads auth.json from dir, or starts empty when there is none. A file that can't be read or
// parsed is an error: starting without the account would offer the setup page to whoever comes
// first.
func Open(dir string) (*Store, error) {
	s := &Store{
		path:    filepath.Join(dir, FileName),
		now:     time.Now,
		hashing: make(chan struct{}, 2),
		Limiter: NewLimiter(),
	}
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("read %s: %w", s.path, err)
	default:
		if err := json.Unmarshal(data, &s.rec); err != nil {
			return nil, fmt.Errorf("parse %s: %w (fix or delete the file; deleting it removes the account)", s.path, err)
		}
	}
	if s.rec.Mode == "" {
		s.rec.Mode = ModeEnabled
	}
	if s.rec.Username == "" || s.rec.Password == nil {
		s.setupCode = newSetupCode()
	}
	s.internalToken = randomHex(32)
	return s, nil
}

// HasAccount says whether the account has been made.
func (s *Store) HasAccount() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rec.Username != "" && s.rec.Password != nil
}

// Username is the account's name, "" before setup.
func (s *Store) Username() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rec.Username
}

// Mode is who has to sign in.
func (s *Store) Mode() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rec.Mode
}

// SetMode changes who has to sign in.
func (s *Store) SetMode(mode string) error {
	if mode != ModeEnabled && mode != ModeDisabledForLocal {
		return ErrBadMode
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rec.Mode == mode {
		return nil
	}
	next := s.rec
	next.Mode = mode
	if err := s.save(next); err != nil {
		return err
	}
	s.rec = next
	return nil
}

// SetupCode is the one-time code that lets the account be made from another machine, "" once it
// exists.
func (s *Store) SetupCode() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.setupCode
}

// CheckSetupCode compares code with the setup code, ignoring case, spaces and dashes.
func (s *Store) CheckSetupCode(code string) bool {
	s.mu.RLock()
	want := s.setupCode
	s.mu.RUnlock()
	if want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(normalizeCode(code)), []byte(normalizeCode(want))) == 1
}

// Setup makes the account. It fails once one exists: the password is changed with SetPassword.
func (s *Store) Setup(username, password string) error {
	if err := validUsername(username); err != nil {
		return err
	}
	if err := validPassword(password); err != nil {
		return err
	}
	hash, err := s.hash(password)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rec.Username != "" && s.rec.Password != nil {
		return ErrAccountExists
	}
	next := s.rec
	next.Username = username
	next.Password = hash
	next.APIKey = randomHex(32)
	next.SessionSecret = randomBase64(32)
	if err := s.save(next); err != nil {
		return err
	}
	s.rec = next
	s.setupCode = ""
	return nil
}

// VerifyPassword checks a sign-in. The hash runs even for a wrong name, so the time taken doesn't
// tell whether the name is right.
func (s *Store) VerifyPassword(username, password string) bool {
	s.mu.RLock()
	rec := s.rec
	s.mu.RUnlock()
	if rec.Password == nil || len(password) > MaxPasswordLength {
		return false
	}
	ok, err := s.matches(rec.Password, password)
	if err != nil {
		return false
	}
	nameOK := subtle.ConstantTimeCompare([]byte(username), []byte(rec.Username)) == 1
	return ok && nameOK
}

// SetPassword replaces the password and the session secret: every session, this one included, is
// signed out, and the caller issues a new cookie for the request that changed it.
func (s *Store) SetPassword(password string) error {
	if err := validPassword(password); err != nil {
		return err
	}
	hash, err := s.hash(password)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rec.Username == "" || s.rec.Password == nil {
		return ErrNoAccount
	}
	next := s.rec
	next.Password = hash
	next.SessionSecret = randomBase64(32)
	if err := s.save(next); err != nil {
		return err
	}
	s.rec = next
	return nil
}

// APIKey is the key the CLI and scripts send, "" before setup.
func (s *Store) APIKey() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rec.APIKey
}

// RegenerateAPIKey replaces the API key; the old one stops working at once.
func (s *Store) RegenerateAPIKey() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rec.Username == "" || s.rec.Password == nil {
		return "", ErrNoAccount
	}
	next := s.rec
	next.APIKey = randomHex(32)
	if err := s.save(next); err != nil {
		return "", err
	}
	s.rec = next
	return next.APIKey, nil
}

// CheckAPIKey says whether key is the API key.
func (s *Store) CheckAPIKey(key string) bool {
	s.mu.RLock()
	want := s.rec.APIKey
	s.mu.RUnlock()
	return want != "" && key != "" && subtle.ConstantTimeCompare([]byte(key), []byte(want)) == 1
}

// InternalToken signs in the daemon's own requests.
func (s *Store) InternalToken() string { return s.internalToken }

// CheckInternalToken says whether token is the internal token.
func (s *Store) CheckInternalToken(token string) bool {
	return token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.internalToken)) == 1
}

// NewSession signs a session for the account: the cookie's value and when it expires.
func (s *Store) NewSession() (string, time.Time, error) {
	s.mu.RLock()
	rec := s.rec
	s.mu.RUnlock()
	if rec.Username == "" || rec.SessionSecret == "" {
		return "", time.Time{}, ErrNoAccount
	}
	expires := s.now().Add(SessionLifetime).Truncate(time.Second)
	payload := "1." + base64.RawURLEncoding.EncodeToString([]byte(rec.Username)) + "." + strconv.FormatInt(expires.Unix(), 10)
	return payload + "." + sign(rec.SessionSecret, payload), expires, nil
}

// CheckSession verifies a session cookie: signed with the current secret, for the current name,
// not expired. It returns when the session expires.
func (s *Store) CheckSession(token string) (time.Time, bool) {
	s.mu.RLock()
	rec := s.rec
	s.mu.RUnlock()
	if rec.SessionSecret == "" || len(token) > 512 {
		return time.Time{}, false
	}
	i := strings.LastIndexByte(token, '.')
	if i < 0 {
		return time.Time{}, false
	}
	payload, mac := token[:i], token[i+1:]
	if !hmac.Equal([]byte(mac), []byte(sign(rec.SessionSecret, payload))) {
		return time.Time{}, false
	}
	parts := strings.Split(payload, ".")
	if len(parts) != 3 || parts[0] != "1" {
		return time.Time{}, false
	}
	name, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || string(name) != rec.Username {
		return time.Time{}, false
	}
	unix, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	expires := time.Unix(unix, 0)
	if !s.now().Before(expires) {
		return time.Time{}, false
	}
	return expires, true
}

// NeedsRefresh says whether a session expiring at expires is in its second half.
func (s *Store) NeedsRefresh(expires time.Time) bool {
	return expires.Sub(s.now()) < SessionLifetime/2
}

func sign(secret, payload string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Store) hash(password string) (*passwordHash, error) {
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	s.hashing <- struct{}{}
	defer func() { <-s.hashing }()
	key, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, keyBytes)
	if err != nil {
		return nil, err
	}
	return &passwordHash{
		Algorithm:  "pbkdf2-sha256",
		Iterations: pbkdf2Iterations,
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Hash:       base64.StdEncoding.EncodeToString(key),
	}, nil
}

func (s *Store) matches(h *passwordHash, password string) (bool, error) {
	if h.Algorithm != "pbkdf2-sha256" || h.Iterations < 1 {
		return false, fmt.Errorf("unknown password hash %q", h.Algorithm)
	}
	salt, err := base64.StdEncoding.DecodeString(h.Salt)
	if err != nil {
		return false, err
	}
	want, err := base64.StdEncoding.DecodeString(h.Hash)
	if err != nil {
		return false, err
	}
	s.hashing <- struct{}{}
	defer func() { <-s.hashing }()
	got, err := pbkdf2.Key(sha256.New, password, salt, h.Iterations, len(want))
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// save writes next to auth.json through a temp file, readable by the daemon's user only.
func (s *Store) save(next record) error {
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".auth-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return err
	}
	return os.Chmod(s.path, 0o600)
}

func validUsername(name string) error {
	if name == "" || strings.TrimSpace(name) != name || utf8.RuneCountInString(name) > MaxUsernameLength || !utf8.ValidString(name) {
		return ErrBadUsername
	}
	return nil
}

func validPassword(password string) error {
	n := utf8.RuneCountInString(password)
	if n < MinPasswordLength || len(password) > MaxPasswordLength || !utf8.ValidString(password) {
		return ErrBadPassword
	}
	return nil
}

// The setup code's letters leave out 0/O and 1/I/L, which read alike in a log.
const codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func newSetupCode() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, 0, 9)
	for i, c := range b {
		if i == 4 {
			out = append(out, '-')
		}
		out = append(out, codeAlphabet[int(c)%len(codeAlphabet)])
	}
	return string(out)
}

func normalizeCode(code string) string {
	code = strings.ToUpper(code)
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, code)
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func randomBase64(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}
