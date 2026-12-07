package api

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/auth"
)

// How a request proves who it is (decisions/234).
const (
	// SessionCookie holds a signed session: the web UI after it signs in.
	SessionCookie = "nyaanchiver_session"
	// APIKeyHeader carries the API key: the CLI and scripts. "Authorization: Bearer <key>" works too.
	APIKeyHeader = "X-Api-Key"
	// InternalTokenHeader carries the daemon's own token: the tray, in the same process.
	InternalTokenHeader = "X-Nyaanchiver-Internal"
	// AddonTokenHeader carries the in-app browser's gathering add-on token, good for
	// POST /api/v1/browser/pages only.
	AddonTokenHeader = "X-Nyaanchiver-Addon"
)

// openPaths answer without a sign-in: the health probe and what the sign-in page itself needs.
var openPaths = map[string]bool{
	"/api/v1/health":      true,
	"/api/v1/auth/status": true,
	"/api/v1/auth/login":  true,
	"/api/v1/auth/logout": true,
	"/api/v1/auth/setup":  true,
}

type authResult int

const (
	authDenied authResult = iota
	authSetupRequired
	authSession
	authAPIKey
	authLocal
	authInternal
)

// guard sits in front of the API, its WebSocket and the in-app browser's proxy. It refuses a
// change sent from another site's page (sameOrigin), then a request that hasn't signed in. With no
// auth store (tests that don't set one) it only checks the origin.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.addonRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		if !sameOrigin(r) {
			JSONError(w, http.StatusForbidden, "CROSS_ORIGIN", "Refused: the request came from another site's page.")
			return
		}
		if s.Auth == nil || openPaths[r.URL.Path] {
			next.ServeHTTP(w, r)
			return
		}
		switch s.authorize(w, r) {
		case authDenied:
			JSONError(w, http.StatusUnauthorized, "AUTH_REQUIRED", "Sign in first.")
			return
		case authSetupRequired:
			JSONError(w, http.StatusUnauthorized, "SETUP_REQUIRED", "Create the account first: open the web UI, or run `nyaanchiver auth setup` on this machine.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// addonRequest says whether r is the gathering add-on posting a page with its token. The add-on
// posts from its own moz-extension:// origin, so the origin check would refuse it.
func (s *Server) addonRequest(r *http.Request) bool {
	if s.Browser == nil || r.URL.Path != "/api/v1/browser/pages" || r.Method != http.MethodPost {
		return false
	}
	return s.Browser.CheckAddonToken(r.Header.Get(AddonTokenHeader))
}

// authorize says how r is signed in. A session in its second half gets a fresh cookie on the way.
// A wrong API key or token is refused outright instead of falling through to the other ways.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) authResult {
	if t := r.Header.Get(InternalTokenHeader); t != "" {
		if s.Auth.CheckInternalToken(t) {
			return authInternal
		}
		return authDenied
	}
	if key := requestAPIKey(r); key != "" {
		if s.Auth.CheckAPIKey(key) {
			return authAPIKey
		}
		return authDenied
	}
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
		if expires, ok := s.Auth.CheckSession(c.Value); ok {
			if s.Auth.NeedsRefresh(expires) {
				s.setSessionCookie(w, r)
			}
			return authSession
		}
	}
	// This machine skips the login in disabled_for_local, and also while there is no account yet:
	// it could make the account without a code anyway, so the installers' and the tray's requests
	// work before the first visit (the web UI still shows the setup page).
	if isLocalRequest(r) && (s.Auth.Mode() == auth.ModeDisabledForLocal || !s.Auth.HasAccount()) {
		return authLocal
	}
	if !s.Auth.HasAccount() {
		return authSetupRequired
	}
	return authDenied
}

func requestAPIKey(r *http.Request) string {
	if k := strings.TrimSpace(r.Header.Get(APIKeyHeader)); k != "" {
		return k
	}
	if a := r.Header.Get("Authorization"); len(a) > 7 && strings.EqualFold(a[:7], "Bearer ") {
		return strings.TrimSpace(a[7:])
	}
	return ""
}

// setSessionCookie signs a new session and sends it. HttpOnly keeps it from scripts, SameSite
// Strict from other sites' requests; Secure when the page came over HTTPS (directly or through a
// proxy that says so).
func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request) bool {
	token, expires, err := s.Auth.NewSession()
	if err != nil {
		return false
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
	return true
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// sameOrigin refuses a change (any method but GET/HEAD/OPTIONS) or a WebSocket opened by another
// site's page: a browser always says where such a request comes from, in Origin or, failing that,
// Sec-Fetch-Site. A client that sends neither isn't a browser page (the CLI, curl) and passes.
// "Same origin" is the Origin's host against the request's Host, or the X-Forwarded-Host a reverse
// proxy set; a port missing on one side (a proxy on 443) doesn't count as a difference.
func sameOrigin(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			return true
		}
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		switch r.Header.Get("Sec-Fetch-Site") {
		case "", "same-origin", "none":
			return true
		}
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if hostsMatch(u.Host, r.Host) {
		return true
	}
	if fwd := r.Header.Get("X-Forwarded-Host"); fwd != "" {
		first, _, _ := strings.Cut(fwd, ",")
		return hostsMatch(u.Host, strings.TrimSpace(first))
	}
	return false
}

func hostsMatch(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if strings.EqualFold(a, b) {
		return true
	}
	ha, pa := splitHostPort(a)
	hb, pb := splitHostPort(b)
	return strings.EqualFold(ha, hb) && (pa == "" || pb == "")
}

func splitHostPort(hostport string) (string, string) {
	if h, p, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(h, "[]"), p
	}
	return strings.Trim(hostport, "[]"), ""
}

// isLocalRequest says whether r comes from this machine and was addressed to it by a loopback name:
// the connection is from a loopback address, the Host is localhost or a loopback address (a page
// that rebinds its own domain to 127.0.0.1 still sends its domain), and no proxy forwarded it
// (a reverse proxy on this machine connects from 127.0.0.1 for everyone).
func isLocalRequest(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "X-Forwarded-Host"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	remote, _ := splitHostPort(r.RemoteAddr)
	ip := net.ParseIP(remote)
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	host, _ := splitHostPort(r.Host)
	if strings.EqualFold(host, "localhost") {
		return true
	}
	hip := net.ParseIP(host)
	return hip != nil && hip.IsLoopback()
}

// clientAddress is who the sign-in throttle counts: the connection's address. A forwarded header
// isn't trusted, so behind a reverse proxy everyone shares the proxy's count.
func clientAddress(r *http.Request) string {
	host, _ := splitHostPort(r.RemoteAddr)
	return host
}
