package files

import (
	"net"
	"strings"
)

// WithScheme puts a scheme on an address typed without one: http:// for a service on this machine
// or the local network (localhost, an IP address, a name with no dot or a .local, .lan, .home,
// .internal or .home.arpa one, or one given with a port), https:// for a public name. A value with a
// scheme, or empty, is left as it is. "192.168.1.5:8080" was refused as an address, and a qBittorrent
// or Shoko URL typed that way left the app unable to reach them. The page has the same rule in
// lib/domain/url.ts: change both (decisions/223).
func WithScheme(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.Contains(s, "://") {
		return s
	}
	if isLocalHost(s) {
		return "http://" + s
	}
	return "https://" + s
}

func isLocalHost(s string) bool {
	hostport, _, _ := strings.Cut(s, "/")
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.Trim(hostport, "[]")
	}
	host = strings.ToLower(host)
	if port != "" || host == "localhost" || net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".local", ".lan", ".home", ".internal", ".home.arpa", ".localhost"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

// NormalizeURLs puts the missing scheme on every address of the config (WithScheme): qBittorrent's,
// Shoko's and each webhook's (decisions/223).
func (c *Config) NormalizeURLs() {
	c.QBittorrentURL = WithScheme(c.QBittorrentURL)
	c.ShokoURL = WithScheme(c.ShokoURL)
	for i := range c.Notifications.Webhooks {
		c.Notifications.Webhooks[i].URL = WithScheme(c.Notifications.Webhooks[i].URL)
	}
}
