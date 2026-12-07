package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/auth"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// AuthStatus is what GET /api/v1/auth/status answers: enough for the web UI to pick the setup
// page, the sign-in page or the app.
type AuthStatus struct {
	// Enabled is false only on a daemon built without the login (tests).
	Enabled bool `json:"enabled"`
	// Account says whether the account has been made.
	Account bool `json:"account"`
	// Authorized says whether this request may use the app: signed in, an API key, or this machine
	// with the mode that lets it skip the login.
	Authorized bool `json:"authorized"`
	// Via says how: "session", "api_key", "local", "internal", or "" when not authorized.
	Via string `json:"via"`
	// Username is the account's name, for an authorized request only.
	Username string `json:"username,omitempty"`
	// Mode is who must sign in (auth.ModeEnabled or auth.ModeDisabledForLocal), for an authorized
	// request only.
	Mode string `json:"mode,omitempty"`
	// Local says whether this request comes from this machine (no setup code needed).
	Local bool `json:"local"`
	// SetupCodeRequired says whether making the account from here needs the code from the log.
	SetupCodeRequired bool `json:"setup_code_required"`
}

// AuthCredentials is the body of POST /auth/login and POST /auth/setup.
type AuthCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	// SetupCode is the code printed in the daemon's log, for a setup from another machine.
	SetupCode string `json:"setup_code,omitempty"`
}

// AuthPasswordChange is the body of PUT /auth/password. CurrentPassword is needed when the request
// is signed in with a session: a borrowed open tab can't lock the owner out. The API key, the
// internal token and a local request (in the mode that lets it skip) may set it without, which is
// how a forgotten password is reset from the machine itself.
type AuthPasswordChange struct {
	CurrentPassword string `json:"current_password,omitempty"`
	NewPassword     string `json:"new_password"`
}

// AuthSettings is GET/PUT /auth/settings.
type AuthSettings struct {
	Mode     string `json:"mode"`
	Username string `json:"username,omitempty"`
}

// AuthAPIKey is GET/POST /auth/api-key.
type AuthAPIKey struct {
	APIKey string `json:"api_key"`
}

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) AuthStatus {
	if s.Auth == nil {
		return AuthStatus{Authorized: true, Local: isLocalRequest(r)}
	}
	st := AuthStatus{Enabled: true, Account: s.Auth.HasAccount(), Local: isLocalRequest(r)}
	switch s.authorize(w, r) {
	case authSession:
		st.Via = "session"
	case authAPIKey:
		st.Via = "api_key"
	case authLocal:
		st.Via = "local"
	case authInternal:
		st.Via = "internal"
	}
	st.Authorized = st.Via != ""
	if st.Authorized {
		st.Username = s.Auth.Username()
		st.Mode = s.Auth.Mode()
	}
	st.SetupCodeRequired = !st.Account && !st.Local
	return st
}

// handleHealth is the open probe for Docker's and the installers' health checks: it says the
// daemon answers, nothing else.
func handleHealth(_ *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET is allowed")
			return
		}
		JSONSuccess(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func handleAuthStatus(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET is allowed")
			return
		}
		JSONSuccess(w, http.StatusOK, s.authStatus(w, r))
	}
}

// throttled answers 429 when the client got the password or the setup code wrong too often.
func (s *Server) throttled(w http.ResponseWriter, r *http.Request) bool {
	wait := s.Auth.Limiter.Wait(clientAddress(r))
	if wait <= 0 {
		return false
	}
	secs := int(math.Ceil(wait.Seconds()))
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	JSONError(w, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", fmt.Sprintf("Too many wrong attempts. Try again in %s.", (time.Duration(secs)*time.Second).String()))
	return true
}

func decodeCredentials(w http.ResponseWriter, r *http.Request) (AuthCredentials, bool) {
	var body AuthCredentials
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		JSONError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON format")
		return body, false
	}
	return body, true
}

func handleAuthLogin(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if s.Auth == nil {
			JSONError(w, http.StatusNotFound, "AUTH_DISABLED", "This daemon has no login.")
			return
		}
		if !s.Auth.HasAccount() {
			JSONError(w, http.StatusConflict, "SETUP_REQUIRED", "Create the account first.")
			return
		}
		if s.throttled(w, r) {
			return
		}
		body, ok := decodeCredentials(w, r)
		if !ok {
			return
		}
		client := clientAddress(r)
		if !s.Auth.VerifyPassword(body.Username, body.Password) {
			s.Auth.Limiter.Failed(client)
			logger.Logger.Warn().Str("remote_addr", r.RemoteAddr).Msg("Sign-in refused: wrong username or password")
			JSONError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Wrong username or password.")
			return
		}
		s.Auth.Limiter.Succeeded(client)
		if !s.setSessionCookie(w, r) {
			JSONError(w, http.StatusInternalServerError, "SESSION_FAILED", "Could not start the session.")
			return
		}
		logger.Logger.Info().Str("remote_addr", r.RemoteAddr).Msg("Signed in")
		st := s.authStatus(w, r)
		st.Authorized, st.Via, st.Username, st.Mode = true, "session", s.Auth.Username(), s.Auth.Mode()
		JSONSuccess(w, http.StatusOK, st)
	}
}

func handleAuthLogout(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		clearSessionCookie(w, r)
		JSONSuccess(w, http.StatusOK, map[string]bool{"signed_out": true})
	}
}

// handleAuthSetup makes the account. From this machine it needs nothing else; from another one it
// needs the setup code from the daemon's log, so a stranger on the network can't make it first.
func handleAuthSetup(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is allowed")
			return
		}
		if s.Auth == nil {
			JSONError(w, http.StatusNotFound, "AUTH_DISABLED", "This daemon has no login.")
			return
		}
		if s.Auth.HasAccount() {
			JSONError(w, http.StatusConflict, "ACCOUNT_EXISTS", "The account already exists. Sign in instead.")
			return
		}
		if s.throttled(w, r) {
			return
		}
		body, ok := decodeCredentials(w, r)
		if !ok {
			return
		}
		client := clientAddress(r)
		if !isLocalRequest(r) && !s.Auth.CheckSetupCode(body.SetupCode) {
			s.Auth.Limiter.Failed(client)
			logger.Logger.Warn().Str("remote_addr", r.RemoteAddr).Msg("Account setup refused: wrong setup code")
			JSONError(w, http.StatusForbidden, "INVALID_SETUP_CODE", "Wrong setup code. It is in the daemon's log, on the line that starts with \"No login account yet\".")
			return
		}
		if err := s.Auth.Setup(body.Username, body.Password); err != nil {
			if errors.Is(err, auth.ErrAccountExists) {
				JSONError(w, http.StatusConflict, "ACCOUNT_EXISTS", "The account already exists. Sign in instead.")
				return
			}
			if errors.Is(err, auth.ErrBadUsername) || errors.Is(err, auth.ErrBadPassword) {
				JSONError(w, http.StatusBadRequest, "INVALID_CREDENTIALS_FORMAT", capitalize(err.Error())+".")
				return
			}
			logger.Logger.Error().Err(err).Msg("Failed to save the login account")
			JSONError(w, http.StatusInternalServerError, "SAVE_FAILED", "Could not save the account: "+err.Error())
			return
		}
		s.Auth.Limiter.Succeeded(client)
		logger.Logger.Info().Str("remote_addr", r.RemoteAddr).Str("username", body.Username).Msg("Login account created")
		s.setSessionCookie(w, r)
		st := s.authStatus(w, r)
		st.Account, st.Authorized, st.Via, st.Username, st.Mode, st.SetupCodeRequired = true, true, "session", s.Auth.Username(), s.Auth.Mode(), false
		JSONSuccess(w, http.StatusCreated, st)
	}
}

func handleAuthPassword(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only PUT is allowed")
			return
		}
		if s.Auth == nil {
			JSONError(w, http.StatusNotFound, "AUTH_DISABLED", "This daemon has no login.")
			return
		}
		var body AuthPasswordChange
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			JSONError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON format")
			return
		}
		via := s.authorize(w, r)
		if via == authSession {
			if s.throttled(w, r) {
				return
			}
			if !s.Auth.VerifyPassword(s.Auth.Username(), body.CurrentPassword) {
				s.Auth.Limiter.Failed(clientAddress(r))
				JSONError(w, http.StatusForbidden, "INVALID_CREDENTIALS", "The current password is wrong.")
				return
			}
		}
		if err := s.Auth.SetPassword(body.NewPassword); err != nil {
			if errors.Is(err, auth.ErrBadPassword) {
				JSONError(w, http.StatusBadRequest, "INVALID_CREDENTIALS_FORMAT", capitalize(err.Error())+".")
				return
			}
			JSONError(w, http.StatusInternalServerError, "SAVE_FAILED", "Could not save the password: "+err.Error())
			return
		}
		logger.Logger.Info().Str("remote_addr", r.RemoteAddr).Msg("Login password changed: every session signed out")
		if via == authSession {
			s.setSessionCookie(w, r)
		}
		JSONSuccess(w, http.StatusOK, map[string]bool{"changed": true})
	}
}

func handleAuthSettings(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Auth == nil {
			JSONError(w, http.StatusNotFound, "AUTH_DISABLED", "This daemon has no login.")
			return
		}
		switch r.Method {
		case http.MethodGet:
			JSONSuccess(w, http.StatusOK, AuthSettings{Mode: s.Auth.Mode(), Username: s.Auth.Username()})
		case http.MethodPut:
			var body AuthSettings
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
				JSONError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON format")
				return
			}
			if err := s.Auth.SetMode(body.Mode); err != nil {
				if errors.Is(err, auth.ErrBadMode) {
					JSONError(w, http.StatusBadRequest, "INVALID_MODE", capitalize(err.Error())+".")
					return
				}
				JSONError(w, http.StatusInternalServerError, "SAVE_FAILED", "Could not save the setting: "+err.Error())
				return
			}
			logger.Logger.Info().Str("mode", body.Mode).Msg("Login mode changed")
			JSONSuccess(w, http.StatusOK, AuthSettings{Mode: s.Auth.Mode(), Username: s.Auth.Username()})
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and PUT are allowed")
		}
	}
}

func handleAuthAPIKey(s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Auth == nil {
			JSONError(w, http.StatusNotFound, "AUTH_DISABLED", "This daemon has no login.")
			return
		}
		switch r.Method {
		case http.MethodGet:
			key := s.Auth.APIKey()
			if key == "" {
				JSONError(w, http.StatusConflict, "SETUP_REQUIRED", "Create the account first: the API key comes with it.")
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			JSONSuccess(w, http.StatusOK, AuthAPIKey{APIKey: key})
		case http.MethodPost:
			key, err := s.Auth.RegenerateAPIKey()
			if err != nil {
				if errors.Is(err, auth.ErrNoAccount) {
					JSONError(w, http.StatusConflict, "SETUP_REQUIRED", "Create the account first: the API key comes with it.")
					return
				}
				JSONError(w, http.StatusInternalServerError, "SAVE_FAILED", "Could not save the new key: "+err.Error())
				return
			}
			logger.Logger.Info().Msg("API key regenerated: the old one no longer works")
			w.Header().Set("Cache-Control", "no-store")
			JSONSuccess(w, http.StatusOK, AuthAPIKey{APIKey: key})
		default:
			JSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET and POST are allowed")
		}
	}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
