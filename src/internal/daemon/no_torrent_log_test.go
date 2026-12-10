package daemon

import (
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// "No torrent found" is said once per episode per run, until a release turns up: it is waiting,
// not failure, and at Warn on every check it filled the log every 10 minutes.
func TestNoTorrentFirstTime_OncePerEpisodeUntilFound(t *testing.T) {
	key := files.EpisodeKey{AnimeID: 990001, Episode: 10}
	other := files.EpisodeKey{AnimeID: 990001, Episode: 11}
	t.Cleanup(func() { noTorrentSaid.Delete(key); noTorrentSaid.Delete(other) })

	if !noTorrentFirstTime(key) {
		t.Fatal("the first miss wasn't the first")
	}
	if noTorrentFirstTime(key) {
		t.Error("the second check said it again")
	}
	if !noTorrentFirstTime(other) {
		t.Error("another episode's first miss was taken as said")
	}
	noTorrentSaid.Delete(key) // a release turned up
	if !noTorrentFirstTime(key) {
		t.Error("a later miss after a release wasn't said again")
	}
}
