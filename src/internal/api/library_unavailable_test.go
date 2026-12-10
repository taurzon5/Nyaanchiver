package api

import (
	"encoding/json"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A download action while the library on record is missing (its drive away) answers 409
// LIBRARY_UNAVAILABLE with the gate's message, as the web UI's toast and the CLI's error show it.
// One that deletes the current download first refuses before it deletes: the episode keeps its
// record and its torrent, and nothing is searched, added or created (decisions/284).
func TestDownloadActions_LibraryUnavailableIs409(t *testing.T) {
	magnet := `{"magnet":"magnet:?xt=urn:btih:` + strings.Repeat("b", 40) + `"}`
	cases := []struct {
		name    string
		handler func(*Server) http.HandlerFunc
		target  string
		body    string
	}{
		{"download", handleDownloadEpisode, "/api/v1/animes/7/episodes/5/download", ""},
		{"redownload", handleRedownloadEpisode, "/api/v1/animes/7/episodes/5/redownload", ""},
		{"replace episode", handleReplaceEpisodeWithMagnet, "/api/v1/animes/7/episodes/5/replace", magnet},
		{"replace anime", handleReplaceAnimeWithMagnet, "/api/v1/animes/7/replace", magnet},
		{"batch redownload", handleBatchRedownloadEpisodes, "/api/v1/animes/7/episodes/batch-redownload", `{"episodes":[5]}`},
		{"redownload missing files", handleTorrentsRedownloadMissing, "/api/v1/torrents/redownload-missing", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			anilistCalled := false
			defer mockAniListRecorder(&anilistCalled)()
			library := filepath.Join(t.TempDir(), "Animes")
			fm := &mockFileManager{episodes: savedEpisodeFixture(), configs: &files.Config{
				CompletedAnimePath: library, CheckInterval: 10, MaxEpisodesPerAnime: 12, EpisodeRetryLimit: 5,
			}}
			server, backend := episodeActionServer(t, fm)
			backend.LibraryRecorded = true

			w := httptest.NewRecorder()
			tc.handler(server)(w, episodeRequest(http.MethodPost, tc.target, tc.body))

			if w.Code != http.StatusConflict {
				t.Fatalf("want 409, got %d: %s", w.Code, w.Body.String())
			}
			var response SuccessResponse
			if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
				t.Fatal(err)
			}
			if response.Error == nil || response.Error.Code != "LIBRARY_UNAVAILABLE" ||
				!strings.Contains(response.Error.Message, library) || !strings.Contains(response.Error.Message, "is its drive mounted?") {
				t.Errorf("want LIBRARY_UNAVAILABLE naming the folder and asking about its drive, got %+v", response.Error)
			}
			if len(fm.episodes) != 1 {
				t.Errorf("the episode's record went before the refusal: %+v", fm.episodes)
			}
			if _, ok := backend.Get(testEpisodeHash); !ok || len(backend.List()) != 1 {
				t.Errorf("torrents changed: %+v", backend.List())
			}
			if anilistCalled {
				t.Error("the action searched before the refusal")
			}
			if _, err := os.Stat(library); !os.IsNotExist(err) {
				t.Errorf("the library on record was created: %v", err)
			}
		})
	}
}
