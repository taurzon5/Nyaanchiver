package vpncheck

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func stub(t *testing.T, ips map[string][]net.IP, routes map[string]outgoing) {
	t.Helper()
	prevLookup, prevRoute := lookupIP, route
	lookupIP = func(host string) ([]net.IP, error) {
		if v, ok := ips[host]; ok {
			return v, nil
		}
		return nil, errors.New("no such host")
	}
	route = func(ip net.IP) (outgoing, error) {
		if r, ok := routes[ip.String()]; ok {
			return r, nil
		}
		return outgoing{}, errors.New("network is unreachable")
	}
	t.Cleanup(func() { lookupIP, route = prevLookup, prevRoute })
}

// Through a tunnel passes; through the LAN card fails and names it; an address with no route (IPv6
// on an IPv4-only network) is passed over; a host with no route or no address fails.
func TestRequire(t *testing.T) {
	v4, v6 := net.ParseIP("186.2.163.20"), net.ParseIP("2a00::1")
	stub(t, map[string][]net.IP{"nyaa.si": {v4, v6}, "lan.example": {net.ParseIP("10.0.0.9")}, "dead.example": {v6}},
		map[string]outgoing{"186.2.163.20": {name: "proton0", tunnel: true}, "10.0.0.9": {name: "enp17s0"}})
	if err := Require("nyaa.si"); err != nil {
		t.Errorf("through the tunnel: %v", err)
	}
	if err := Require("nyaa.si", "lan.example"); !errors.Is(err, ErrNoVPN) || !strings.Contains(err.Error(), "enp17s0") {
		t.Errorf("through the LAN card = %v, want ErrNoVPN naming enp17s0", err)
	}
	if err := Require("dead.example"); !errors.Is(err, ErrNoVPN) {
		t.Errorf("no route = %v, want ErrNoVPN", err)
	}
	if err := Require("unknown.example"); !errors.Is(err, ErrNoVPN) {
		t.Errorf("no address = %v, want ErrNoVPN", err)
	}
}

// The guarded transport refuses a connection whose route isn't a tunnel before sending anything,
// refuses one whose socket ends up outside a tunnel, and lets through one that leaves through a
// named tunnel interface.
func TestTransport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }))
	t.Cleanup(srv.Close)
	client := &http.Client{Transport: Transport()}

	// Loopback's route is lo, not a tunnel: refused before dialing.
	if _, err := client.Get(srv.URL); !errors.Is(err, ErrNoVPN) {
		t.Fatalf("through lo = %v, want ErrNoVPN", err)
	}
	// A route that claims a tunnel but a socket that lands on lo: refused after dialing.
	prev := route
	route = func(net.IP) (outgoing, error) { return outgoing{name: "proton0", tunnel: true}, nil }
	if _, err := client.Get(srv.URL); !errors.Is(err, ErrNoVPN) || !strings.Contains(err.Error(), "outside the tunnel") {
		t.Fatalf("socket on lo = %v, want ErrNoVPN after the dial", err)
	}
	route = prev
	// lo named as a tunnel: through.
	t.Setenv(TunnelEnv, "lo")
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("lo named as a tunnel: %v", err)
	}
	resp.Body.Close()
}

// Guard installs the transport for the process and gives the old one back.
func TestGuard(t *testing.T) {
	stub(t, map[string][]net.IP{"nyaa.si": {net.ParseIP("186.2.163.20")}}, map[string]outgoing{"186.2.163.20": {name: "proton0", tunnel: true}})
	prev := http.DefaultTransport
	restore, err := Guard("nyaa.si")
	if err != nil {
		t.Fatal(err)
	}
	if http.DefaultTransport == prev {
		t.Error("Guard didn't install its transport")
	}
	restore()
	if http.DefaultTransport != prev {
		t.Error("restore didn't give the old transport back")
	}
	if _, err := Guard("lan.example"); !errors.Is(err, ErrNoVPN) {
		t.Errorf("an unknown host = %v, want ErrNoVPN", err)
	}
}
