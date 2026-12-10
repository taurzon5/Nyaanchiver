package daemon

import (
	"encoding/json"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// A job's failure and drop lines name the torrent: its hash from the payload and its name in
// qBittorrent, so a dropped organize can be found in Downloads.
func TestJobTorrent_NamesTheOrganizedTorrent(t *testing.T) {
	const hash = "c4aec31ba7cafa45690998da9f35ec1921938f27"
	backend := torrents.NewFakeBackend()
	backend.AddPaused(hash, "[SubsPlease] Choujun! Choujou-senpai - 05 (1080p) [792ACC64].mkv", 0, 10, false)
	payload, _ := json.Marshal(OrganizePayload{Hash: hash})

	gotHash, gotName := jobTorrent(&Job{Type: JobOrganize, Payload: payload}, backend)
	if gotHash != hash || gotName != "[SubsPlease] Choujun! Choujou-senpai - 05 (1080p) [792ACC64].mkv" {
		t.Fatalf("jobTorrent = (%q, %q), want the hash and the torrent's name", gotHash, gotName)
	}
	if h, n := jobTorrent(&Job{Type: JobOrganize, Payload: payload}, nil); h != hash || n != "" {
		t.Errorf("with no backend = (%q, %q), want the hash alone", h, n)
	}
	if h, n := jobTorrent(&Job{Type: JobOrganize, Payload: []byte("{")}, backend); h != "" || n != "" {
		t.Errorf("a payload that doesn't decode = (%q, %q), want nothing", h, n)
	}
}
