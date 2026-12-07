package browser

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// KasmVNC access modes (the in-app browser spec, step 5). Every mode listens on 127.0.0.1 and is
// reached through the app's page; the LAN switch adds the machine's other addresses.
const (
	// AccessRandom: a password made at each start, known only to the app's proxy. The default.
	AccessRandom = "random"
	// AccessPassword: the user's own password (Settings.Password). The LAN switch needs it.
	AccessPassword = "password"
	// AccessNone: no password; anything local can attach while it runs.
	AccessNone = "none"
)

// idleUnit is what IdleStopMinutes counts. A var for tests.
var idleUnit = time.Minute

// kasmUser is the KasmVNC account the password belongs to; the web client never shows it.
const kasmUser = "aad"

// Settings are the browser's settings from config.json, read at each start.
type Settings struct {
	// IdleStopMinutes stops the browser that long after the last viewer left; 0 never.
	IdleStopMinutes int
	Access          string
	Password        string
	LAN             bool
	LANPort         int
	// Quality is browser_quality, for the page's frame (KasmVNC's client reads it from the
	// address).
	Quality string
}

// Status is what GET /api/v1/browser answers.
type Status struct {
	// Supported is false on Windows and macOS, where there is no KasmVNC.
	Supported bool `json:"supported"`
	// Installed: KasmVNC and Firefox were found, so the browser can start.
	Installed bool `json:"installed"`
	// Missing names what wasn't found: kasmvnc, firefox, window_manager (optional: without one
	// Firefox doesn't fill the page).
	Missing []string `json:"missing"`
	// FirefoxESR is false for a regular Firefox, which refuses the unsigned gathering add-on.
	FirefoxESR bool `json:"firefox_esr"`
	Running    bool `json:"running"`
	// Starting is true while a start is under way.
	Starting  bool       `json:"starting"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	// Viewers is how many web clients are attached through the app.
	Viewers int `json:"viewers"`
	// GPU is the render node Firefox draws with; empty is software drawing.
	GPU string `json:"gpu,omitempty"`
	// Sandboxed: Firefox runs inside bubblewrap. SandboxNote says why not when it doesn't.
	Sandboxed   bool   `json:"sandboxed"`
	SandboxNote string `json:"sandbox_note,omitempty"`
	// UBlock is uBlock Origin's version once Firefox installed it; UBlockError why it isn't there.
	UBlock      string `json:"ublock,omitempty"`
	UBlockError string `json:"ublock_error,omitempty"`
	// Access, LAN, LANPort and IdleStopMinutes echo the settings (they apply at the next start).
	Access          string `json:"access"`
	LAN             bool   `json:"lan"`
	LANPort         int    `json:"lan_port,omitempty"`
	IdleStopMinutes int    `json:"idle_stop_minutes"`
	// Scale is the pixel ratio Firefox draws at, set by the viewer that started it (1 = 1x).
	Scale float64 `json:"scale,omitempty"`
	// Quality is browser_quality: the picture the page's frame asks KasmVNC for.
	Quality string `json:"quality"`
	// LastError is why the last start failed or the browser stopped on its own.
	LastError string `json:"last_error,omitempty"`
}

// ErrUnsupported is a start on a system without KasmVNC.
var ErrUnsupported = errors.New("the in-app browser runs on Linux only")

// ErrLANNeedsPassword is a start with the LAN switch on and no password of the user's own.
var ErrLANNeedsPassword = errors.New("opening the browser on the LAN needs your own password (browser_access \"password\")")

// MissingError is a start without KasmVNC or Firefox installed.
type MissingError struct{ Parts []string }

func (e *MissingError) Error() string {
	return "the in-app browser isn't installed: missing " + strings.Join(e.Parts, ", ")
}

// Target is where the app's proxy reaches KasmVNC's web client.
type Target struct {
	Port int
	TLS  bool
	// User and Password go in the proxy's Authorization header; empty with AccessNone.
	User, Password string
}

// Manager starts and stops the browser on demand and keeps its status. Zero or one browser runs.
type Manager struct {
	dir      string
	appURL   string
	settings func() Settings
	find     func() install
	launch   func(ctx context.Context, m *Manager, in install, s Settings) (*instance, error)

	mu        sync.Mutex
	onChange  func(Status)
	inst      *instance
	starting  bool
	viewers   int
	idle      *time.Timer
	lastErr   string
	uBlockErr string

	tokenMu    sync.Mutex
	addonToken string
}

// NewManager makes the manager. dir holds the profile and the run files (<data dir>/browser);
// appURL is where the gathering add-on posts (http://127.0.0.1:<the app's port>).
func NewManager(dir, appURL string, settings func() Settings) *Manager {
	return &Manager{dir: dir, appURL: appURL, settings: settings, find: findInstall, launch: launchInstance}
}

// addonTokenFile keeps the gathering add-on's token from one start to the next, so the add-on's
// bytes stay the same and writeIfChanged leaves it alone.
const addonTokenFile = "addon-token"

// AddonToken is the gathering add-on's key: the only thing it may do with it is
// POST /api/v1/browser/pages (decisions/234). Made at the first browser start, in <dir>/addon-token.
func (m *Manager) AddonToken() (string, error) {
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	if m.addonToken != "" {
		return m.addonToken, nil
	}
	path := filepath.Join(m.dir, addonTokenFile)
	if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) >= 32 {
		m.addonToken = strings.TrimSpace(string(data))
		return m.addonToken, nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		return "", err
	}
	m.addonToken = token
	return token, nil
}

// CheckAddonToken says whether token is the add-on's. It never makes one: before the browser's
// first start there is none, and nothing passes.
func (m *Manager) CheckAddonToken(token string) bool {
	if m == nil || len(token) < 32 {
		return false
	}
	m.tokenMu.Lock()
	want := m.addonToken
	m.tokenMu.Unlock()
	if want == "" {
		data, err := os.ReadFile(filepath.Join(m.dir, addonTokenFile))
		if err != nil {
			return false
		}
		want = strings.TrimSpace(string(data))
		if len(want) < 32 {
			return false
		}
		m.tokenMu.Lock()
		m.addonToken = want
		m.tokenMu.Unlock()
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(want)) == 1
}

// SetOnChange registers what runs after every change of status (the WebSocket broadcast).
func (m *Manager) SetOnChange(f func(Status)) {
	m.mu.Lock()
	m.onChange = f
	m.mu.Unlock()
}

func (m *Manager) profileDir() string { return filepath.Join(m.dir, "profile") }
func (m *Manager) homeDir() string    { return filepath.Join(m.dir, "home") }
func (m *Manager) runDir() string     { return filepath.Join(m.dir, "run") }

// Status answers the browser's state; it looks for the installed parts again each time, so
// installing KasmVNC while the app runs needs no restart.
func (m *Manager) Status() Status {
	in := m.find()
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked(in)
}

func (m *Manager) statusLocked(in install) Status {
	s := m.settings()
	st := Status{
		Supported:       supported,
		Installed:       supported && in.runnable(),
		Missing:         in.missing(),
		FirefoxESR:      in.esr,
		Starting:        m.starting,
		Viewers:         m.viewers,
		UBlockError:     m.uBlockErr,
		Access:          s.Access,
		LAN:             s.LAN,
		IdleStopMinutes: s.IdleStopMinutes,
		Quality:         s.Quality,
		LastError:       m.lastErr,
		UBlock:          installedUBlockVersion(m.profileDir()),
	}
	if st.Missing == nil {
		st.Missing = []string{}
	}
	if s.LAN {
		st.LANPort = s.LANPort
	}
	if m.inst != nil {
		st.Running = true
		started := m.inst.startedAt
		st.StartedAt = &started
		st.GPU = m.inst.gpu
		st.Sandboxed = m.inst.sandboxed
		st.SandboxNote = m.inst.sandboxNote
		m.inst.mu.Lock()
		st.Scale = m.inst.scale
		m.inst.mu.Unlock()
	}
	return st
}

// notify sends the current status to onChange, outside the lock.
func (m *Manager) notify() {
	m.mu.Lock()
	f := m.onChange
	m.mu.Unlock()
	if f != nil {
		f(m.Status())
	}
}

// Start starts the browser, or does nothing when it runs. It returns once Firefox was started
// (about a second; the first start also downloads uBlock Origin). scale is the viewer screen's
// pixel ratio: Firefox draws at it, and a running Firefox at another scale is restarted at this one
// (its tabs come back), since it reads the scale only when it starts.
func (m *Manager) Start(ctx context.Context, scale float64) (Status, error) {
	scale = NormalizeScale(scale)
	if !supported {
		return m.Status(), ErrUnsupported
	}
	in := m.find()
	if !in.runnable() {
		var parts []string
		for _, p := range in.missing() {
			if p != PartWindowManager {
				parts = append(parts, p)
			}
		}
		return m.Status(), &MissingError{Parts: parts}
	}
	s := m.settings()
	if s.LAN && (s.Access != AccessPassword || s.Password == "") {
		return m.Status(), ErrLANNeedsPassword
	}
	m.mu.Lock()
	if inst := m.inst; inst != nil {
		m.mu.Unlock()
		if err := m.rescale(inst, scale); err != nil {
			return m.Status(), err
		}
		return m.Status(), nil
	}
	if m.starting {
		m.mu.Unlock()
		return m.Status(), nil
	}
	m.starting = true
	m.mu.Unlock()
	m.notify()

	for _, d := range []string{m.dir, m.profileDir(), m.homeDir(), m.runDir()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return m.failStart(fmt.Errorf("creating %s: %w", d, err))
		}
	}
	token, err := m.AddonToken()
	if err != nil {
		return m.failStart(fmt.Errorf("making the gathering add-on's token: %w", err))
	}
	ublockErr, err := writeProfile(ctx, m.profileDir(), m.appURL, token, scale)
	if err != nil {
		return m.failStart(fmt.Errorf("preparing the Firefox profile: %w", err))
	}
	if ublockErr != nil {
		logger.Logger.Warn().Err(ublockErr).Msg("Browser: starting without uBlock Origin; the next start tries again")
	}
	inst, err := m.launch(ctx, m, in, s)
	if err != nil {
		return m.failStart(err)
	}
	inst.scale = scale

	m.mu.Lock()
	m.starting = false
	m.inst = inst
	m.lastErr = ""
	m.uBlockErr = ""
	if ublockErr != nil {
		m.uBlockErr = ublockErr.Error()
	}
	m.armIdleLocked()
	m.mu.Unlock()
	logger.Logger.Info().Int("display", inst.display).Str("gpu", inst.gpu).Bool("sandboxed", inst.sandboxed).
		Msg("Browser started")
	m.notify()
	return m.Status(), nil
}

// rescale restarts a running Firefox at another scale (decisions/187): user.js gets the new devPixelsPerPx and the
// watcher starts Firefox again once it closed, as it does after any close.
func (m *Manager) rescale(inst *instance, scale float64) error {
	inst.mu.Lock()
	same := inst.scale == scale
	ff := inst.firefox
	inst.mu.Unlock()
	if same {
		return nil
	}
	if err := writeUserJS(m.profileDir(), scale); err != nil {
		return err
	}
	inst.mu.Lock()
	inst.scale = scale
	inst.rescaling = true
	inst.mu.Unlock()
	logger.Logger.Info().Float64("scale", scale).Msg("Browser: restarting Firefox at the viewer's scale")
	ff.end(10 * time.Second)
	m.notify()
	return nil
}

func (m *Manager) failStart(err error) (Status, error) {
	m.mu.Lock()
	m.starting = false
	m.lastErr = err.Error()
	m.mu.Unlock()
	logger.Logger.Warn().Err(err).Msg("Browser: start failed")
	m.notify()
	return m.Status(), err
}

// Stop stops the browser; the profile (cookies, tabs) stays for the next start.
func (m *Manager) Stop() Status {
	m.stopWith("")
	return m.Status()
}

// Close stops the browser at the app's shutdown.
func (m *Manager) Close() { m.stopWith("") }

// stopWith stops the running browser, recording reason as LastError when it isn't a plain stop.
func (m *Manager) stopWith(reason string) {
	m.mu.Lock()
	inst := m.inst
	m.inst = nil
	if m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	if reason != "" {
		m.lastErr = reason
	}
	m.mu.Unlock()
	if inst == nil {
		return
	}
	inst.stop()
	logger.Logger.Info().Str("reason", reason).Msg("Browser stopped")
	m.notify()
}

// exited is an instance reporting that it ended on its own (KasmVNC died, or Firefox kept
// crashing). Ignored when that instance was already replaced or stopped.
func (m *Manager) exited(inst *instance, reason string) {
	m.mu.Lock()
	current := m.inst == inst
	m.mu.Unlock()
	if current {
		logger.Logger.Warn().Str("reason", reason).Msg("Browser: ended on its own")
		m.stopWith(reason)
	}
}

// Target is where the proxy sends a viewer; false when the browser isn't running.
func (m *Manager) Target() (Target, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inst == nil {
		return Target{}, false
	}
	return m.inst.target, true
}

// ViewerJoined and ViewerLeft count the web clients attached through the proxy; the idle stop
// waits for the count to reach zero.
func (m *Manager) ViewerJoined() {
	m.mu.Lock()
	m.viewers++
	if m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) ViewerLeft() {
	m.mu.Lock()
	if m.viewers > 0 {
		m.viewers--
	}
	m.armIdleLocked()
	m.mu.Unlock()
	m.notify()
}

// armIdleLocked starts the idle countdown when the browser runs with no viewer.
func (m *Manager) armIdleLocked() {
	if m.inst == nil || m.viewers > 0 {
		return
	}
	minutes := m.settings().IdleStopMinutes
	if minutes <= 0 {
		return
	}
	if m.idle != nil {
		m.idle.Stop()
	}
	inst := m.inst
	m.idle = time.AfterFunc(time.Duration(minutes)*idleUnit, func() {
		m.mu.Lock()
		still := m.inst == inst && m.viewers == 0
		m.mu.Unlock()
		if still {
			logger.Logger.Info().Int("minutes", minutes).Msg("Browser: no viewer for the idle time, stopping")
			m.stopWith("")
		}
	})
}

// AppURL is where Firefox reaches the app from the same machine, for the gathering add-on: the
// listen address, with a missing or every-address host made 127.0.0.1.
func AppURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://127.0.0.1" + addr
	}
	switch host {
	case "", "0.0.0.0", "::", "localhost":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}
