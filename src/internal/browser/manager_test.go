package browser

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testManager(t *testing.T, s Settings, in install) *Manager {
	t.Helper()
	m := NewManager(t.TempDir(), "http://127.0.0.1:8091", func() Settings { return s })
	m.find = func() install { return in }
	m.launch = func(context.Context, *Manager, install, Settings) (*instance, error) {
		return &instance{startedAt: time.Now()}, nil
	}
	return m
}

var fullInstall = install{xvnc: "/x", passwd: "/p", www: "/w", firefox: "/f", esr: true, wm: "/m"}

func TestStart_MissingParts(t *testing.T) {
	if !supported {
		t.Skip("the browser runs on Linux only")
	}
	m := testManager(t, Settings{Access: AccessRandom}, install{firefox: "/f"})
	_, err := m.Start(context.Background(), 1)
	var missing *MissingError
	if !errors.As(err, &missing) || len(missing.Parts) != 1 || missing.Parts[0] != PartKasmVNC {
		t.Fatalf("err = %v, want KasmVNC missing (the window manager is optional)", err)
	}
	if st := m.Status(); st.Installed || st.Running {
		t.Errorf("status = %+v", st)
	}
}

func TestStart_LANNeedsOwnPassword(t *testing.T) {
	if !supported {
		t.Skip("the browser runs on Linux only")
	}
	for _, s := range []Settings{
		{Access: AccessRandom, LAN: true, LANPort: 6901},
		{Access: AccessPassword, LAN: true, LANPort: 6901},
		{Access: AccessNone, LAN: true, LANPort: 6901},
	} {
		m := testManager(t, s, fullInstall)
		m.find = func() install { return fullInstall }
		if _, err := m.Start(context.Background(), 1); !errors.Is(err, ErrLANNeedsPassword) {
			t.Errorf("%+v: err = %v", s, err)
		}
	}
}

// With no viewer the browser stops after the idle time; a viewer holds it.
func TestIdleStop(t *testing.T) {
	if !supported {
		t.Skip("the browser runs on Linux only")
	}
	old := idleUnit
	idleUnit = 20 * time.Millisecond
	defer func() { idleUnit = old }()
	_, done := fakeAMO(t, []byte("x"), sha([]byte("x")))
	defer done()

	m := testManager(t, Settings{Access: AccessRandom, IdleStopMinutes: 1}, fullInstall)
	if _, err := m.Start(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	m.ViewerJoined()
	time.Sleep(80 * time.Millisecond)
	if !m.Status().Running {
		t.Fatal("stopped with a viewer attached")
	}
	m.ViewerLeft()
	deadline := time.Now().Add(2 * time.Second)
	for m.Status().Running && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.Status().Running {
		t.Error("still running after the idle time with no viewer")
	}
}

// fakeKasm answers the web client's files when the proxy sends the password, and echoes bytes back
// after a WebSocket upgrade.
func fakeKasm(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != kasmUser || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Upgrade") == "websocket" {
			conn, buf, _ := w.(http.Hijacker).Hijack()
			defer conn.Close()
			_, _ = buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
			_ = buf.Flush()
			_, _ = io.Copy(conn, buf)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		_, _ = w.Write([]byte("kasm " + r.URL.Path))
	}))
}

func runningWith(t *testing.T, backend *httptest.Server) *Manager {
	t.Helper()
	port, _ := strconv.Atoi(backend.URL[strings.LastIndex(backend.URL, ":")+1:])
	m := testManager(t, Settings{Access: AccessRandom}, fullInstall)
	m.inst = &instance{target: Target{Port: port, User: kasmUser, Password: "secret"}}
	return m
}

// The proxy adds the password, strips the prefix and lets the app's own page frame the client, and
// no other site's (decisions/234).
func TestProxy_ServesTheClient(t *testing.T) {
	backend := fakeKasm(t)
	defer backend.Close()
	m := runningWith(t, backend)
	front := httptest.NewServer(m.ProxyHandler("/browser/vnc/"))
	defer front.Close()

	resp, err := http.Get(front.URL + "/browser/vnc/index.html")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "kasm /index.html" || resp.Header.Get("X-Frame-Options") != "SAMEORIGIN" ||
		resp.Header.Get("Content-Security-Policy") != "frame-ancestors 'self'" {
		t.Errorf("got %d %q, frame headers %q / %q", resp.StatusCode, body, resp.Header.Get("X-Frame-Options"), resp.Header.Get("Content-Security-Policy"))
	}

	m.inst = nil
	resp, _ = http.Get(front.URL + "/browser/vnc/index.html")
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("not running: %d", resp.StatusCode)
	}
	resp.Body.Close()
}

// A WebSocket is tunnelled both ways and counts as a viewer while open.
func TestProxy_TunnelsTheWebSocket(t *testing.T) {
	backend := fakeKasm(t)
	defer backend.Close()
	m := runningWith(t, backend)
	front := httptest.NewServer(m.ProxyHandler("/browser/vnc/"))
	defer front.Close()

	conn, err := net.Dial("tcp", strings.TrimPrefix(front.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write([]byte("GET /browser/vnc/websockify HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"))
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade: %v %v", resp, err)
	}
	_, _ = conn.Write([]byte("hello"))
	got := make([]byte, 5)
	if _, err := io.ReadFull(br, got); err != nil || string(got) != "hello" {
		t.Fatalf("echo %q, %v", got, err)
	}
	if v := m.Status().Viewers; v != 1 {
		t.Errorf("viewers while open = %d", v)
	}
	conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for m.Status().Viewers != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if v := m.Status().Viewers; v != 0 {
		t.Errorf("viewers after close = %d", v)
	}
}

// Firefox draws at the viewer's pixel ratio: user.js carries it from the first start, and a
// running Firefox at another scale is restarted with the new user.js.
func TestStart_Scale(t *testing.T) {
	if !supported {
		t.Skip("the browser runs on Linux only")
	}
	_, done := fakeAMO(t, []byte("x"), sha([]byte("x")))
	defer done()
	m := testManager(t, Settings{Access: AccessRandom}, fullInstall)
	st, err := m.Start(context.Background(), 2)
	if err != nil || st.Scale != 2 {
		t.Fatalf("start: %v, scale %v", err, st.Scale)
	}
	js, _ := os.ReadFile(filepath.Join(m.profileDir(), "user.js"))
	if !strings.Contains(string(js), `"layout.css.devPixelsPerPx", "2.00"`) {
		t.Errorf("user.js = %s", js)
	}
	st, err = m.Start(context.Background(), 1.25)
	if err != nil || st.Scale != 1.25 || !st.Running {
		t.Fatalf("rescale: %v, %+v", err, st)
	}
	js, _ = os.ReadFile(filepath.Join(m.profileDir(), "user.js"))
	if !strings.Contains(string(js), `"layout.css.devPixelsPerPx", "1.25"`) {
		t.Errorf("user.js after rescale = %s", js)
	}
	if st, _ := m.Start(context.Background(), 0); st.Scale != 1 {
		t.Errorf("no ratio = 1x, got %v", st.Scale)
	}
	js, _ = os.ReadFile(filepath.Join(m.profileDir(), "user.js"))
	if !strings.Contains(string(js), `"layout.css.devPixelsPerPx", "-1.0"`) {
		t.Errorf("user.js at 1x = %s", js)
	}
}

func TestNormalizeScale(t *testing.T) {
	for in, want := range map[float64]float64{0: 1, 1: 1, 1.333333: 1.33, 2: 2, 9: 4, -3: 1} {
		if got := NormalizeScale(in); got != want {
			t.Errorf("NormalizeScale(%v) = %v, want %v", in, got, want)
		}
	}
}
