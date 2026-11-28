package torrents

import (
	"encoding/base32"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
)

// InfoHash is parseInfoHash for the daemon: the disk guard keys its reservations by the hash a
// magnet will get BEFORE adding it, so the N episodes of one pack reserve its size once, and a
// placement is registered under it before the add.
func InfoHash(magnet string) (string, error) { return parseInfoHash(magnet) }

// parseInfoHash extracts the BitTorrent v1 info hash from a magnet link and returns it as
// lowercase hex (40 chars), the form qBittorrent lists torrents by.
//
// It scans every xt param and takes the first `urn:btih:`, so a hybrid v1/v2 magnet that lists
// `urn:btmh:` first still parses. Only `urn:btih:` (v1) is supported — a magnet with no btih xt is
// an error. A 32-character hash is base32, read uppercase only as base32.StdEncoding does.
func parseInfoHash(magnet string) (string, error) {
	u, err := url.Parse(magnet)
	if err != nil {
		return "", err
	}
	if u.Scheme != "magnet" {
		return "", fmt.Errorf("not a magnet link")
	}
	xts := u.Query()["xt"]
	if len(xts) == 0 {
		return "", fmt.Errorf("missing xt param")
	}

	const btihPrefix = "urn:btih:"
	raw := ""
	for _, xt := range xts {
		if strings.HasPrefix(xt, btihPrefix) {
			raw = xt[len(btihPrefix):]
			break
		}
	}
	if raw == "" {
		return "", fmt.Errorf("unsupported xt param(s): %s", strings.Join(xts, ", "))
	}

	var b []byte
	switch len(raw) {
	case 40:
		b, err = hex.DecodeString(raw)
	case 32:
		b, err = base32.StdEncoding.DecodeString(raw)
	default:
		return "", fmt.Errorf("info hash must be 32 or 40 characters, got %d", len(raw))
	}
	if err != nil {
		return "", err
	}
	if len(b) != 20 {
		return "", fmt.Errorf("invalid info hash length %d", len(b))
	}
	return hex.EncodeToString(b), nil
}
