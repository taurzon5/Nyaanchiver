package browser

import (
	"bufio"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ProxyHandler serves KasmVNC's web client, and tunnels its WebSocket, under prefix on the app's
// own port: the viewer never needs KasmVNC's port, which stays on 127.0.0.1 (the in-app browser
// spec, step 1). The proxy adds KasmVNC's password itself, so the viewer is never asked for it.
// Each tunnelled WebSocket counts as a viewer for the idle stop (decisions/187). The app's guard
// sits in front: the login, and a WebSocket opened by another site's page refused (decisions/234).
func (m *Manager) ProxyHandler(prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t, ok := m.Target()
		if !ok {
			http.Error(w, "The browser isn't running.", http.StatusServiceUnavailable)
			return
		}
		rest := "/" + strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, prefix), "/")
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			m.tunnel(w, r, t, rest)
			return
		}
		proxy := &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.Out.URL.Scheme = t.scheme()
				pr.Out.URL.Host = t.host()
				pr.Out.URL.Path = rest
				pr.Out.URL.RawPath = ""
				pr.Out.Host = t.host()
				pr.Out.Header.Del("Cookie")
				t.authorize(pr.Out.Header)
			},
			Transport: t.transport(),
			ModifyResponse: func(resp *http.Response) error {
				// The client is shown in a frame of the app's own page, and only there: another
				// site can't frame it to trick clicks into it (decisions/234).
				resp.Header.Set("X-Frame-Options", "SAMEORIGIN")
				resp.Header.Set("Content-Security-Policy", "frame-ancestors 'self'")
				return nil
			},
		}
		proxy.ServeHTTP(w, r)
	})
}

func (t Target) scheme() string {
	if t.TLS {
		return "https"
	}
	return "http"
}

func (t Target) host() string { return "127.0.0.1:" + strconv.Itoa(t.Port) }

func (t Target) authorize(h http.Header) {
	h.Del("Authorization")
	if t.User != "" {
		r := http.Request{Header: h}
		r.SetBasicAuth(t.User, t.Password)
	}
}

// tlsConfig trusts KasmVNC's self-signed LAN certificate: the app reaches it on 127.0.0.1 only.
func (t Target) tlsConfig() *tls.Config {
	return &tls.Config{InsecureSkipVerify: true} //nolint:gosec // loopback to our own child process
}

func (t Target) transport() http.RoundTripper {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if t.TLS {
		tr.TLSClientConfig = t.tlsConfig()
	}
	return tr
}

func (t Target) dial() (net.Conn, error) {
	d := &net.Dialer{Timeout: 5 * time.Second}
	if t.TLS {
		return tls.DialWithDialer(d, "tcp", t.host(), t.tlsConfig())
	}
	return d.Dial("tcp", t.host())
}

// tunnel forwards a WebSocket upgrade to KasmVNC, then copies bytes both ways until either side
// closes.
func (m *Manager) tunnel(w http.ResponseWriter, r *http.Request, t Target, path string) {
	backend, err := t.dial()
	if err != nil {
		http.Error(w, "The browser's display isn't answering.", http.StatusBadGateway)
		return
	}
	defer backend.Close()

	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.URL.Scheme, out.URL.Host, out.URL.Path, out.URL.RawPath = t.scheme(), t.host(), path, ""
	out.Host = t.host()
	out.Header.Del("Cookie")
	out.Header.Set("Origin", t.scheme()+"://"+t.host())
	t.authorize(out.Header)
	if err := out.Write(backend); err != nil {
		http.Error(w, "The browser's display isn't answering.", http.StatusBadGateway)
		return
	}
	br := bufio.NewReader(backend)
	resp, err := http.ReadResponse(br, out)
	if err != nil {
		http.Error(w, "The browser's display isn't answering.", http.StatusBadGateway)
		return
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
		return
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "WebSocket not supported here.", http.StatusInternalServerError)
		return
	}
	client, cbuf, err := hj.Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	if err := resp.Write(client); err != nil {
		return
	}

	m.ViewerJoined()
	defer m.ViewerLeft()
	var once sync.Once
	closeBoth := func() { once.Do(func() { client.Close(); backend.Close() }) }
	done := make(chan struct{}, 2)
	go func() {
		// What the client sent after the upgrade request may already sit in cbuf.
		_, _ = io.Copy(backend, cbuf)
		closeBoth()
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, br)
		closeBoth()
		done <- struct{}{}
	}()
	<-done
	<-done
}
