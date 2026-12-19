// Package vpncheck keeps the live tests and live debug tools (the ones that reach Nyaa, AniList or
// MyAnimeList on purpose) behind a VPN tunnel (decisions/293): Guard checks the hosts first and
// installs a transport that checks every connection, so a VPN that drops, or a route that changes,
// mid-run refuses the request instead of sending it from the home address. The app never calls it.
package vpncheck

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	appenv "github.com/taurzon5/Nyaanchiver/src/internal/env"
)

// The hosts the live tests and debug tools reach, but Nyaa's: nyaa.BaseHost says which mirror.
const (
	AniList     = "graphql.anilist.co"
	MyAnimeList = "myanimelist.net"
)

// TunnelEnv names extra tunnel interfaces, comma-separated, for a VPN whose interface isn't
// point-to-point (most are: WireGuard, OpenVPN's tun, ProtonVPN's proton0). Read through env.Get, so
// AAD_VPN_INTERFACES works too (decisions/227).
const TunnelEnv = "NYAANCHIVER_VPN_INTERFACES"

// ErrNoVPN is Require's answer when a host's traffic would leave outside a tunnel.
var ErrNoVPN = errors.New("not behind a VPN")

// lookupIP and route are swapped by the tests.
var (
	lookupIP = net.LookupIP
	route    = sourceInterface
)

// Require checks every address of every host: the interface the kernel would send its traffic
// through must be a tunnel. An address with no route at all (IPv6 on an IPv4-only network) carries
// no traffic and is passed over; a host none of whose addresses has a route is an error.
func Require(hosts ...string) error {
	for _, host := range hosts {
		ips, err := lookupIP(host)
		if err != nil {
			return fmt.Errorf("%w: can't resolve %s: %v", ErrNoVPN, host, err)
		}
		routed := 0
		for _, ip := range ips {
			iface, err := route(ip)
			if err != nil {
				continue
			}
			routed++
			if !iface.tunnel {
				return fmt.Errorf("%w: traffic to %s (%s) leaves through %s; connect the VPN first", ErrNoVPN, host, ip, iface.name)
			}
		}
		if routed == 0 {
			return fmt.Errorf("%w: no route to %s", ErrNoVPN, host)
		}
	}
	return nil
}

// outgoing is the interface traffic to an address leaves through, and whether it is a tunnel.
type outgoing struct {
	name   string
	tunnel bool
}

// sourceInterface asks the kernel which source address it would use for ip (a UDP "connection"
// sends nothing), then finds the interface that holds it. Policy routing (a VPN's own table and
// fwmark, as WireGuard sets up) is taken into account, unlike the main table's default route.
func sourceInterface(ip net.IP) (outgoing, error) {
	conn, err := net.Dial("udp", net.JoinHostPort(ip.String(), "443"))
	if err != nil {
		return outgoing{}, err
	}
	local := conn.LocalAddr().(*net.UDPAddr).IP
	conn.Close()
	return interfaceOf(local)
}

// interfaceOf is the interface holding a local address, and whether it is a tunnel.
func interfaceOf(local net.IP) (outgoing, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return outgoing{}, err
	}
	extra := strings.Split(appenv.Get(strings.TrimPrefix(TunnelEnv, appenv.Prefix)), ",")
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(local) {
				tunnel := iface.Flags&net.FlagPointToPoint != 0 || slices.Contains(extra, iface.Name)
				return outgoing{name: iface.Name, tunnel: tunnel}, nil
			}
		}
	}
	return outgoing{}, fmt.Errorf("no interface holds %s", local)
}

// Guard is what a live test or debug tool calls first: Require for its hosts, then the guarded
// transport for every HTTP request of the process until restore. With it, a route that leaves the
// tunnel mid-run refuses the connection rather than sending the request from the home address.
func Guard(hosts ...string) (restore func(), err error) {
	if err := Require(hosts...); err != nil {
		return func() {}, err
	}
	prev := http.DefaultTransport
	http.DefaultTransport = Transport()
	return func() { http.DefaultTransport = prev }, nil
}

// Transport is http.DefaultTransport with a dialer that checks each connection: the route to the
// address must be a tunnel before anything is sent, and the connected socket's own address must be
// on one. Keep-alives are off, so every request is a new, checked connection. A refused connection
// is ErrNoVPN.
func Transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableKeepAlives = true
	dialer := &net.Dialer{Timeout: 30 * time.Second}
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		var lastErr error = fmt.Errorf("%w: no route to %s", ErrNoVPN, host)
		for _, ip := range ips {
			out, err := route(ip)
			if err != nil {
				continue
			}
			if !out.tunnel {
				return nil, fmt.Errorf("%w: a connection to %s (%s) would leave through %s", ErrNoVPN, host, ip, out.name)
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err != nil {
				lastErr = err
				continue
			}
			local := conn.LocalAddr().(*net.TCPAddr).IP
			if got, err := interfaceOf(local); err != nil || !got.tunnel {
				conn.Close()
				return nil, fmt.Errorf("%w: the connection to %s left from %s, outside the tunnel", ErrNoVPN, host, local)
			}
			return conn, nil
		}
		return nil, lastErr
	}
	return t
}
