package daemon

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

const releasedHash = "cccccccccccccccccccccccccccccccccccccccc"

// releasedRightAfterTheRead releases a finished torrent (disable_seeding, releaseTorrent) the moment
// a search has read the saved episodes: the records it read are not flagged yet, and the torrent is
// gone from qBittorrent once it lists the client.
type releasedRightAfterTheRead struct {
	*mockFileManagerForEpisodes
	backend  *torrents.FakeBackend
	released bool
}

func (m *releasedRightAfterTheRead) LoadSavedEpisodes() ([]files.EpisodeStruct, error) {
	read := slices.Clone(m.savedEpisodes)
	if !m.released {
		m.released = true
		for i := range m.savedEpisodes {
			m.savedEpisodes[i].TorrentReleased = true
		}
		_ = m.backend.Remove(releasedHash, true)
	}
	return read, nil
}

// releasingEpisodeOne is episode 1 of animeID downloaded on releasedHash, about to be released.
func releasingEpisodeOne(animeID int) (*releasedRightAfterTheRead, *torrents.FakeBackend) {
	backend := torrents.NewFakeBackend()
	backend.AddCompleted(releasedHash, "/tmp/completed")
	fm := &releasedRightAfterTheRead{
		mockFileManagerForEpisodes: &mockFileManagerForEpisodes{savedEpisodes: []files.EpisodeStruct{
			{AnimeID: animeID, EpisodeNumber: 1, EpisodeHash: releasedHash},
		}},
		backend: backend,
	}
	return fm, backend
}

// countingEmptyNyaa answers every Nyaa request with an empty listing and counts them.
func countingEmptyNyaa(t *testing.T) *int {
	t.Helper()
	calls := 0
	restore := nyaa.MockNyaaHttpGet(func(string) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader(`<html><body><table class="torrent-list"><tbody></tbody></table></body></html>`))}, nil
	})
	t.Cleanup(restore)
	return &calls
}

// A queued search lists qBittorrent before it reads the saved episodes, as the check does: an
// episode released in between is then either in the list or flagged, never missing.
func TestSearchOneAnime_EpisodeReleasedDuringTheSearchIsNotDownloadedAgain(t *testing.T) {
	defer anilist.MockAniListDo(func(*http.Request) (*http.Response, error) { return nil, errors.New("no AniList in this test") })()
	calls := countingEmptyNyaa(t)
	anime := animeWithEpisodes(1, anilist.MediaStatusReleasing, true, anilist.MediaFormatTV)
	fm, backend := releasingEpisodeOne(anime.Media.Id)

	missing, err := searchOneAnime(fm, backend, nil, standaloneTestConfig(), anime)

	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || len(missing) != 0 {
		t.Errorf("the released episode was searched again: %d Nyaa requests, missing %v", *calls, missing)
	}
}

// Download now reads in the same order.
func TestDownloadStandaloneAnime_EpisodeReleasedDuringTheSearchIsNotDownloadedAgain(t *testing.T) {
	defer mockAniListRouter(t, `{"data": {"Page": {"mediaList": []}}}`, mediaForAnime500)()
	calls := countingEmptyNyaa(t)
	fm, backend := releasingEpisodeOne(500)

	if _, err := DownloadStandaloneAnime(context.Background(), fm, backend, standaloneTestConfig(), 500, nil); err != nil {
		t.Fatal(err)
	}

	if *calls != 0 {
		t.Errorf("the released episode was searched again: %d Nyaa requests", *calls)
	}
}
