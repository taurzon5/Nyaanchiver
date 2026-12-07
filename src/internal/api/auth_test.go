package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/auth"
	"github.com/taurzon5/Nyaanchiver/src/internal/browser"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
)

func authServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	store, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(":0", daemon.NewState(), nil, nil)
	s.Auth = store
	return s, s.SetupRoutes()
}

func authRequest(method, path, body string, edit func(*http.Request)) *http.Request {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	r.Host = "nas.lan:8091"
	r.RemoteAddr = "192.168.1.50:40000"
	if edit != nil {
		edit(r)
	}
	return r
}

func fromThisMachine(r *http.Request) {
	r.RemoteAddr = "127.0.0.1:40000"
	r.Host = "localhost:8091"
}

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func authErrorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var resp SuccessResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Error == nil {
		return ""
	}
	return resp.Error.Code
}

func setupAccount(t *testing.T, s *Server) {
	t.Helper()
	if err := s.Auth.Setup("owner", "correct horse"); err != nil {
		t.Fatal(err)
	}
}

func sessionCookieFrom(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == SessionCookie && c.Value != "" {
			return c
		}
	}
	t.Fatalf("no session cookie in %v", w.Result().Header["Set-Cookie"])
	return nil
}

// Every route but the sign-in's own and the health probe is closed until the request signs in:
// the API, its WebSocket and the in-app browser's proxy (decisions/234).
func TestGuard_ClosesEveryRoute(t *testing.T) {
	s, h := authServer(t)
	for _, path := range []string{"/api/v1/status", "/api/v1/config", "/api/v1/animes", "/api/v1/torrents", "/api/v1/logs", "/api/v1/ws", "/api/v1/auth/api-key", "/api/v1/auth/settings"} {
		w := serve(h, authRequest(http.MethodGet, path, "", nil))
		if w.Code != http.StatusUnauthorized || authErrorCode(t, w) != "SETUP_REQUIRED" {
			t.Errorf("before setup %s: %d %s", path, w.Code, authErrorCode(t, w))
		}
	}
	setupAccount(t, s)
	for _, path := range []string{"/api/v1/status", "/api/v1/config", "/api/v1/ws"} {
		w := serve(h, authRequest(http.MethodGet, path, "", nil))
		if w.Code != http.StatusUnauthorized || authErrorCode(t, w) != "AUTH_REQUIRED" {
			t.Errorf("after setup %s: %d %s", path, w.Code, authErrorCode(t, w))
		}
	}
	for _, path := range []string{"/api/v1/health", "/api/v1/auth/status"} {
		if w := serve(h, authRequest(http.MethodGet, path, "", nil)); w.Code != http.StatusOK {
			t.Errorf("open %s: %d", path, w.Code)
		}
	}
	// The web UI's files load, so the sign-in page can show.
	if w := serve(h, authRequest(http.MethodGet, "/", "", nil)); w.Code != http.StatusOK {
		t.Errorf("index: %d", w.Code)
	}
}

func TestSetup_FromThisMachineNeedsNoCode(t *testing.T) {
	s, h := authServer(t)
	w := serve(h, authRequest(http.MethodPost, "/api/v1/auth/setup", `{"username":"owner","password":"correct horse"}`, fromThisMachine))
	if w.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	c := sessionCookieFrom(t, w)
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie HttpOnly=%v SameSite=%v", c.HttpOnly, c.SameSite)
	}
	if !s.Auth.HasAccount() {
		t.Error("no account made")
	}
	w = serve(h, authRequest(http.MethodPost, "/api/v1/auth/setup", `{"username":"thief","password":"correct horse"}`, fromThisMachine))
	if w.Code != http.StatusConflict {
		t.Errorf("second setup: %d", w.Code)
	}
}

// From another machine (or through Docker) the setup needs the code from the log, and guessing it
// gets throttled.
func TestSetup_FromTheNetworkNeedsTheCode(t *testing.T) {
	s, h := authServer(t)
	w := serve(h, authRequest(http.MethodPost, "/api/v1/auth/setup", `{"username":"owner","password":"correct horse"}`, nil))
	if w.Code != http.StatusForbidden || authErrorCode(t, w) != "INVALID_SETUP_CODE" {
		t.Fatalf("no code: %d %s", w.Code, authErrorCode(t, w))
	}
	for i := 0; i < 5; i++ {
		serve(h, authRequest(http.MethodPost, "/api/v1/auth/setup", `{"username":"owner","password":"correct horse","setup_code":"WRONG-CODE"}`, nil))
	}
	body := `{"username":"owner","password":"correct horse","setup_code":"` + s.Auth.SetupCode() + `"}`
	if w := serve(h, authRequest(http.MethodPost, "/api/v1/auth/setup", body, nil)); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Errorf("after 6 wrong codes: %d", w.Code)
	}
	s.Auth.Limiter.Succeeded("192.168.1.50")
	if w := serve(h, authRequest(http.MethodPost, "/api/v1/auth/setup", body, nil)); w.Code != http.StatusCreated {
		t.Errorf("right code: %d %s", w.Code, w.Body)
	}
}

func TestLogin_SessionOpensTheAppAndLogoutClosesIt(t *testing.T) {
	s, h := authServer(t)
	setupAccount(t, s)
	w := serve(h, authRequest(http.MethodPost, "/api/v1/auth/login", `{"username":"owner","password":"wrong horse"}`, nil))
	if w.Code != http.StatusUnauthorized || authErrorCode(t, w) != "INVALID_CREDENTIALS" {
		t.Fatalf("wrong password: %d %s", w.Code, authErrorCode(t, w))
	}
	w = serve(h, authRequest(http.MethodPost, "/api/v1/auth/login", `{"username":"owner","password":"correct horse"}`, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	c := sessionCookieFrom(t, w)
	w = serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", func(r *http.Request) { r.AddCookie(c) }))
	if w.Code != http.StatusOK {
		t.Errorf("signed-in request: %d %s", w.Code, w.Body)
	}
	w = serve(h, authRequest(http.MethodPost, "/api/v1/auth/logout", "", func(r *http.Request) { r.AddCookie(c) }))
	var cleared bool
	for _, sc := range w.Result().Cookies() {
		cleared = cleared || (sc.Name == SessionCookie && sc.MaxAge < 0)
	}
	if w.Code != http.StatusOK || !cleared {
		t.Errorf("logout: %d, cookie cleared %v", w.Code, cleared)
	}
}

func TestLogin_IsThrottled(t *testing.T) {
	s, h := authServer(t)
	setupAccount(t, s)
	for i := 0; i < 5; i++ {
		serve(h, authRequest(http.MethodPost, "/api/v1/auth/login", `{"username":"owner","password":"guess"}`, nil))
	}
	w := serve(h, authRequest(http.MethodPost, "/api/v1/auth/login", `{"username":"owner","password":"correct horse"}`, nil))
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("sixth attempt: %d", w.Code)
	}
}

func TestAPIKey_OpensTheAppAndAWrongOneDoesNot(t *testing.T) {
	s, h := authServer(t)
	setupAccount(t, s)
	key := s.Auth.APIKey()
	for name, edit := range map[string]func(*http.Request){
		"header": func(r *http.Request) { r.Header.Set(APIKeyHeader, key) },
		"bearer": func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+key) },
	} {
		if w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", edit)); w.Code != http.StatusOK {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", func(r *http.Request) {
		r.Header.Set(APIKeyHeader, "nope")
		fromThisMachine(r)
	}))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("wrong key: %d", w.Code)
	}
	if w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", func(r *http.Request) { r.Header.Set(InternalTokenHeader, s.Auth.InternalToken()) })); w.Code != http.StatusOK {
		t.Errorf("internal token: %d", w.Code)
	}
}

// Before the account exists this machine is let in: it could make the account without a code
// anyway, and the installers configure the app through the CLI before anyone visits it.
func TestLocalBeforeSetup(t *testing.T) {
	s, h := authServer(t)
	if w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", fromThisMachine)); w.Code != http.StatusOK {
		t.Errorf("this machine before setup: %d", w.Code)
	}
	if w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", func(r *http.Request) {
		fromThisMachine(r)
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
	})); w.Code != http.StatusUnauthorized {
		t.Errorf("forwarded before setup: %d", w.Code)
	}
	setupAccount(t, s)
	if w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", fromThisMachine)); w.Code != http.StatusUnauthorized {
		t.Errorf("this machine after setup: %d", w.Code)
	}
}

// In "disabled_for_local" a request from this machine skips the login, but not one a reverse proxy
// forwarded, nor one addressed to another name (a page that rebinds its domain to 127.0.0.1).
func TestLocalMode(t *testing.T) {
	s, h := authServer(t)
	setupAccount(t, s)
	if w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", fromThisMachine)); w.Code != http.StatusUnauthorized {
		t.Errorf("local request in the default mode: %d", w.Code)
	}
	if err := s.Auth.SetMode(auth.ModeDisabledForLocal); err != nil {
		t.Fatal(err)
	}
	if w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", fromThisMachine)); w.Code != http.StatusOK {
		t.Errorf("local request: %d", w.Code)
	}
	for name, edit := range map[string]func(*http.Request){
		"forwarded": func(r *http.Request) { fromThisMachine(r); r.Header.Set("X-Forwarded-For", "203.0.113.9") },
		"rebinding": func(r *http.Request) { fromThisMachine(r); r.Host = "evil.example:8091" },
		"network":   nil,
	} {
		if w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", edit)); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
}

// A change sent from another site's page is refused, signed in or not, login or no login (S3);
// and no response tells another origin it may read it (S1).
func TestGuard_RefusesOtherSitesPages(t *testing.T) {
	s := NewServer(":0", daemon.NewState(), nil, nil) // no login
	h := s.SetupRoutes()
	for name, edit := range map[string]func(*http.Request){
		"other site":          func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"lookalike localhost": func(r *http.Request) { r.Header.Set("Origin", "http://localhost.evil.example:8091") },
		"other port":          func(r *http.Request) { r.Header.Set("Origin", "http://nas.lan:5173") },
		"null origin":         func(r *http.Request) { r.Header.Set("Origin", "null") },
		"fetch metadata":      func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
	} {
		w := serve(h, authRequest(http.MethodPost, "/api/v1/daemon/stop", "", edit))
		if w.Code != http.StatusForbidden || authErrorCode(t, w) != "CROSS_ORIGIN" {
			t.Errorf("%s: %d %s", name, w.Code, authErrorCode(t, w))
		}
	}
	ws := authRequest(http.MethodGet, "/api/v1/ws", "", func(r *http.Request) {
		r.Header.Set("Upgrade", "websocket")
		r.Header.Set("Connection", "Upgrade")
		r.Header.Set("Origin", "https://evil.example")
	})
	if w := serve(h, ws); w.Code != http.StatusForbidden {
		t.Errorf("WebSocket from another site: %d", w.Code)
	}
	w := serve(h, authRequest(http.MethodGet, "/api/v1/health", "", func(r *http.Request) { r.Header.Set("Origin", "http://localhost.evil.example") }))
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("CORS header %q", got)
	}
}

func TestSameOrigin(t *testing.T) {
	for _, c := range []struct {
		name   string
		method string
		edit   func(*http.Request)
		want   bool
	}{
		{"read from anywhere", http.MethodGet, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, true},
		{"same origin", http.MethodPost, func(r *http.Request) { r.Header.Set("Origin", "http://nas.lan:8091") }, true},
		{"reverse proxy on 443", http.MethodPost, func(r *http.Request) {
			r.Host = "anime.example.com"
			r.Header.Set("Origin", "https://anime.example.com")
		}, true},
		{"proxy that rewrites Host", http.MethodPost, func(r *http.Request) {
			r.Host = "127.0.0.1:8091"
			r.Header.Set("X-Forwarded-Host", "anime.example.com")
			r.Header.Set("Origin", "https://anime.example.com")
		}, true},
		{"no browser headers (CLI)", http.MethodDelete, nil, true},
		{"same-origin fetch metadata", http.MethodPost, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-origin") }, true},
		{"same-site but other port", http.MethodPost, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") }, false},
		{"other scheme", http.MethodPost, func(r *http.Request) { r.Header.Set("Origin", "moz-extension://abc") }, false},
	} {
		r := authRequest(c.method, "/api/v1/check", "", c.edit)
		if got := sameOrigin(r); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A session needs the current password to set a new one; the API key (the CLI on this machine,
// which reads it from the data folder) resets a forgotten one without it.
func TestPasswordChange(t *testing.T) {
	s, h := authServer(t)
	setupAccount(t, s)
	w := serve(h, authRequest(http.MethodPost, "/api/v1/auth/login", `{"username":"owner","password":"correct horse"}`, nil))
	c := sessionCookieFrom(t, w)
	withCookie := func(r *http.Request) { r.AddCookie(c) }
	w = serve(h, authRequest(http.MethodPut, "/api/v1/auth/password", `{"new_password":"battery staple"}`, withCookie))
	if w.Code != http.StatusForbidden {
		t.Errorf("session without the current password: %d", w.Code)
	}
	w = serve(h, authRequest(http.MethodPut, "/api/v1/auth/password", `{"current_password":"correct horse","new_password":"battery staple"}`, withCookie))
	if w.Code != http.StatusOK {
		t.Fatalf("session change: %d %s", w.Code, w.Body)
	}
	fresh := sessionCookieFrom(t, w)
	if w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", withCookie)); w.Code != http.StatusUnauthorized {
		t.Errorf("old session after the change: %d", w.Code)
	}
	if w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/settings", "", func(r *http.Request) { r.AddCookie(fresh) })); w.Code != http.StatusOK {
		t.Errorf("the changing tab was signed out: %d", w.Code)
	}
	w = serve(h, authRequest(http.MethodPut, "/api/v1/auth/password", `{"new_password":"forgot it again"}`, func(r *http.Request) { r.Header.Set(APIKeyHeader, s.Auth.APIKey()) }))
	if w.Code != http.StatusOK || !s.Auth.VerifyPassword("owner", "forgot it again") {
		t.Errorf("reset with the API key: %d %s", w.Code, w.Body)
	}
}

// The gathering add-on posts from its moz-extension:// page with its token, for that route only.
func TestAddonToken(t *testing.T) {
	s, h := authServer(t)
	setupAccount(t, s)
	if s.addonRequest(authRequest(http.MethodPost, "/api/v1/browser/pages", "{}", nil)) {
		t.Error("an add-on request without a browser")
	}
	s.Browser = browser.NewManager(t.TempDir(), "http://127.0.0.1:8091", nil)
	h = s.SetupRoutes()
	fromAddon := func(token string) func(*http.Request) {
		return func(r *http.Request) {
			r.Header.Set("Origin", "moz-extension://4d3c2b1a")
			r.Header.Set(AddonTokenHeader, token)
		}
	}
	// Before the browser's first start there is no token, and nothing passes.
	if w := serve(h, authRequest(http.MethodPost, "/api/v1/browser/pages", "{}", fromAddon(strings.Repeat("a", 64)))); w.Code != http.StatusForbidden {
		t.Errorf("made-up token: %d", w.Code)
	}
	token, err := s.Browser.AddonToken()
	if err != nil {
		t.Fatal(err)
	}
	if w := serve(h, authRequest(http.MethodPost, "/api/v1/browser/pages", "{}", fromAddon(token))); w.Code == http.StatusForbidden || w.Code == http.StatusUnauthorized {
		t.Errorf("add-on post: %d %s", w.Code, w.Body)
	}
	if w := serve(h, authRequest(http.MethodGet, "/api/v1/browser/gathered", "", fromAddon(token))); w.Code != http.StatusUnauthorized {
		t.Errorf("the token opened another route: %d", w.Code)
	}
}

func TestAuthStatus(t *testing.T) {
	s, h := authServer(t)
	read := func(edit func(*http.Request)) AuthStatus {
		w := serve(h, authRequest(http.MethodGet, "/api/v1/auth/status", "", edit))
		var resp struct {
			Data AuthStatus `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		return resp.Data
	}
	if st := read(nil); !st.Enabled || st.Account || st.Authorized || !st.SetupCodeRequired {
		t.Errorf("network before setup: %+v", st)
	}
	if st := read(fromThisMachine); st.SetupCodeRequired || !st.Local || !st.Authorized || st.Account {
		t.Errorf("this machine before setup: %+v", st)
	}
	setupAccount(t, s)
	if st := read(nil); !st.Account || st.Authorized || st.Username != "" {
		t.Errorf("network after setup: %+v", st)
	}
	key := s.Auth.APIKey()
	if st := read(func(r *http.Request) { r.Header.Set(APIKeyHeader, key) }); !st.Authorized || st.Via != "api_key" || st.Username != "owner" || st.Mode != auth.ModeEnabled {
		t.Errorf("with the key: %+v", st)
	}
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(AuthSettings{Mode: auth.ModeDisabledForLocal})
	if w := serve(h, authRequest(http.MethodPut, "/api/v1/auth/settings", buf.String(), func(r *http.Request) { r.Header.Set(APIKeyHeader, key) })); w.Code != http.StatusOK {
		t.Fatalf("set mode: %d %s", w.Code, w.Body)
	}
	if st := read(fromThisMachine); !st.Authorized || st.Via != "local" {
		t.Errorf("this machine in local mode: %+v", st)
	}
}
