package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// stubLibrarian is a files.Librarian for testing config validation (ProbePath behavior).
type stubLibrarian struct{}

func (s *stubLibrarian) RemoveFromLibrary(string) error     { return nil }
func (s *stubLibrarian) RemoveFolderIfNoVideo(string) error { return nil }
func (s *stubLibrarian) WriteShowNFO(string, string, int)   {}

type mockFileManager struct {
	configs           *files.Config
	episodes          []files.EpisodeStruct
	blockedEpisodes   []files.EpisodeKey
	standaloneAnimes  []int
	addStandaloneErr  error
	loadErr           error
	saveErr           error
	loadEpisodesErr   error
	saveEpisodesErr   error
	deleteEpisodesErr error
	animeSettings     map[int]files.AnimeSettings
}

func (m *mockFileManager) LoadConfigs() (*files.Config, error) {
	if m.loadErr != nil {
		return nil, m.loadErr
	}
	if m.configs == nil {
		return &files.Config{
			AnilistUsernames:      []string{"testuser"},
			CompletedAnimePath:    "/tmp/completed",
			CheckInterval:         10,
			MaxEpisodesPerAnime:   12,
			EpisodeRetryLimit:     5,
			DeleteWatchedEpisodes: true,
			ExcludedLists:         []string{},
			DownloadStatuses:      []string{"CURRENT", "REPEATING"},
			DownloadMediaStatuses: []string{"RELEASING", "FINISHED"},
			DeleteStatuses:        []string{},
		}, nil
	}
	return m.configs, nil
}

func (m *mockFileManager) SaveConfigs(config *files.Config) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.configs = config
	return nil
}

func (m *mockFileManager) LoadSavedEpisodes() ([]files.EpisodeStruct, error) {
	if m.loadEpisodesErr != nil {
		return nil, m.loadEpisodesErr
	}
	return m.episodes, nil
}

func (m *mockFileManager) SaveEpisodesToFile(episodes []files.EpisodeStruct) error {
	if m.saveEpisodesErr != nil {
		return m.saveEpisodesErr
	}
	m.episodes = episodes
	return nil
}

// UpsertEpisodes updates in place (matching by EpisodeKey: anime and episode) and appends what is
// new, like the real FileManager. A mock that simply replaced the list would make a "mark episode"
// test pass by wiping every other episode, and one matching by episode number alone overwrote
// another anime's record, which hid the migration's leftover copies (decisions/043).
func (m *mockFileManager) UpsertEpisodes(episodes []files.EpisodeStruct) error {
	if m.saveEpisodesErr != nil {
		return m.saveEpisodesErr
	}
	for _, updated := range episodes {
		found := false
		for i, existing := range m.episodes {
			if existing.Key() == updated.Key() {
				m.episodes[i] = updated
				found = true
				break
			}
		}
		if !found {
			m.episodes = append(m.episodes, updated)
		}
	}
	return nil
}

func (m *mockFileManager) RekeyAnimeIDs(newIDs map[int]int) (int, error) {
	moved := 0
	for i, ep := range m.episodes {
		if id, ok := newIDs[ep.AnimeID]; ok && id != ep.AnimeID {
			m.episodes[i].AnimeID = id
			moved++
		}
	}
	return moved, nil
}

func (m *mockFileManager) DropMigrationCopies(map[int]int) (int, error) { return 0, nil }

func (m *mockFileManager) AnimeIDsAreMediaIDs() (bool, error) { return true, nil }

func (m *mockFileManager) DeleteEpisodesFromFile(keys []files.EpisodeKey) error {
	if m.deleteEpisodesErr != nil {
		return m.deleteEpisodesErr
	}
	// Simple implementation for testing
	newEpisodes := []files.EpisodeStruct{}
	for _, ep := range m.episodes {
		found := false
		for _, k := range keys {
			if ep.Key() == k {
				found = true
				break
			}
		}
		if !found {
			newEpisodes = append(newEpisodes, ep)
		}
	}
	m.episodes = newEpisodes
	return nil
}

func (m *mockFileManager) DeleteEmptyFolders(completedAnimeSaveFolder string) error {
	return nil
}

func (m *mockFileManager) LoadBlockedEpisodes() ([]files.EpisodeKey, error) {
	return m.blockedEpisodes, nil
}

func (m *mockFileManager) BlockEpisode(key files.EpisodeKey) error {
	m.blockedEpisodes = append(m.blockedEpisodes, key)
	return nil
}

func (m *mockFileManager) UnblockEpisode(key files.EpisodeKey) error {
	var filtered []files.EpisodeKey
	for _, k := range m.blockedEpisodes {
		if k != key {
			filtered = append(filtered, k)
		}
	}
	m.blockedEpisodes = filtered
	return nil
}

func (m *mockFileManager) UnmanageEpisode(key files.EpisodeKey) error {
	for i, ep := range m.episodes {
		if ep.Key() == key {
			m.episodes[i].ManuallyManaged = false
			break
		}
	}
	return nil
}

func (m *mockFileManager) LoadAllAnimeSettings() (map[int]files.AnimeSettings, error) {
	all := make(map[int]files.AnimeSettings, len(m.animeSettings))
	for id, s := range m.animeSettings {
		all[id] = s
	}
	return all, nil
}

func (m *mockFileManager) LoadAnimeSettings(animeID int) (*files.AnimeSettings, error) {
	if settings, ok := m.animeSettings[animeID]; ok {
		return &settings, nil
	}
	return &files.AnimeSettings{}, nil
}

func (m *mockFileManager) SaveAnimeSettings(animeID int, settings files.AnimeSettings) error {
	if m.animeSettings == nil {
		m.animeSettings = map[int]files.AnimeSettings{}
	}
	m.animeSettings[animeID] = settings
	return nil
}

func (m *mockFileManager) UpdateAnimeSettings(animeID int, change func(*files.AnimeSettings) bool) (files.AnimeSettings, error) {
	settings := m.animeSettings[animeID]
	if change(&settings) {
		return settings, m.SaveAnimeSettings(animeID, settings)
	}
	return settings, nil
}

func (m *mockFileManager) LoadStandaloneAnimes() ([]int, error) {
	return m.standaloneAnimes, nil
}

func (m *mockFileManager) AddStandaloneAnime(mediaID int) error {
	if m.addStandaloneErr != nil {
		return m.addStandaloneErr
	}
	for _, id := range m.standaloneAnimes {
		if id == mediaID {
			return nil
		}
	}
	m.standaloneAnimes = append(m.standaloneAnimes, mediaID)
	return nil
}

func (m *mockFileManager) RemoveStandaloneAnime(mediaID int) error {
	var filtered []int
	for _, id := range m.standaloneAnimes {
		if id != mediaID {
			filtered = append(filtered, id)
		}
	}
	m.standaloneAnimes = filtered
	return nil
}

func TestHandleGetConfig(t *testing.T) {
	state := daemon.NewState()
	mockFM := &mockFileManager{}
	server := &Server{
		State:       state,
		FileManager: mockFM,
	}

	handler := handleGetConfig(server)

	t.Run("GET returns config", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/config", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}

		var response SuccessResponse
		if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
			t.Fatalf("Failed to decode response: %v", err)
		}

		if !response.Success {
			t.Error("Expected success=true")
		}

		config, ok := response.Data.(map[string]interface{})
		if !ok {
			t.Fatal("Expected data to be an object")
		}

		usernames, ok := config["anilist_usernames"].([]interface{})
		if !ok || len(usernames) == 0 || usernames[0].(string) != "testuser" {
			t.Errorf("Expected anilist_usernames ['testuser'], got %v", config["anilist_usernames"])
		}
	})
}

func TestHandleUpdateConfig(t *testing.T) {
	state := daemon.NewState()
	mockFM := &mockFileManager{}
	server := &Server{
		State:       state,
		FileManager: mockFM,
	}

	handler := handleUpdateConfig(server)

	t.Run("PUT with valid config succeeds", func(t *testing.T) {
		config := files.Config{
			AnilistUsernames:      []string{"newuser"},
			CompletedAnimePath:    "/tmp/newcompleted",
			CheckInterval:         15,
			MaxEpisodesPerAnime:   20,
			EpisodeRetryLimit:     3,
			DeleteWatchedEpisodes: false,
			ExcludedLists:         []string{"test"},
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}

		var response SuccessResponse
		if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
			t.Fatalf("Failed to decode response: %v", err)
		}

		if !response.Success {
			t.Error("Expected success=true")
		}
	})

	t.Run("PUT applies max_concurrent_downloads to the backend right away", func(t *testing.T) {
		// Without this, changing the limit would only take effect on the next check pass
		// (10 min by default) and the field would read as broken.
		backend := torrents.NewFakeBackend()
		srv := &Server{State: state, FileManager: mockFM, Torrents: backend}

		config := files.Config{
			AnilistUsernames:       []string{"newuser"},
			CompletedAnimePath:     "/tmp/newcompleted",
			CheckInterval:          15,
			MaxEpisodesPerAnime:    20,
			EpisodeRetryLimit:      3,
			MaxConcurrentDownloads: 7,
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		w := httptest.NewRecorder()
		handleUpdateConfig(srv)(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}
		if backend.MaxActiveDownloads != 7 {
			t.Errorf("MaxActiveDownloads = %d, want 7", backend.MaxActiveDownloads)
		}
	})

	t.Run("PUT applies disable_seeding to the session only when it changed", func(t *testing.T) {
		// qBittorrent gets the upload floor on Ensure, so turning it on applies it right away — and
		// a save that didn't touch it must not, or Ensure would also apply a download path change
		// that is the pass's job.
		backend := torrents.NewFakeBackend()
		fm := &mockFileManager{}
		srv := &Server{State: state, FileManager: fm, Torrents: backend}
		put := func(disable bool) {
			t.Helper()
			config := files.Config{
				AnilistUsernames:    []string{"newuser"},
				CompletedAnimePath:  "/tmp/newcompleted",
				CheckInterval:       15,
				MaxEpisodesPerAnime: 20,
				EpisodeRetryLimit:   3,
				DisableSeeding:      disable,
				// disable_seeding's upload floor with qBittorrent, at least 1 (decisions/144).
				QBittorrentDisableSeedingUploadKiB: 16,
			}
			jsonData, _ := json.Marshal(config)
			w := httptest.NewRecorder()
			handleUpdateConfig(srv)(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData)))
			if w.Code != http.StatusOK {
				t.Fatalf("Expected status code %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
			}
		}

		put(true)
		if !backend.UploadDisabled || len(backend.EnsureCalls()) != 1 {
			t.Errorf("turning it on: UploadDisabled=%v ensures=%v", backend.UploadDisabled, backend.EnsureCalls())
		}
		put(true)
		if len(backend.EnsureCalls()) != 1 {
			t.Errorf("an unchanged value must not touch the session, ensures=%v", backend.EnsureCalls())
		}
		put(false)
		if backend.UploadDisabled || len(backend.EnsureCalls()) != 2 {
			t.Errorf("turning it off: UploadDisabled=%v ensures=%v", backend.UploadDisabled, backend.EnsureCalls())
		}
	})

	t.Run("PUT with negative max_concurrent_downloads returns 400", func(t *testing.T) {
		config := files.Config{
			AnilistUsernames:       []string{"newuser"},
			CompletedAnimePath:     "/tmp/newcompleted",
			CheckInterval:          15,
			MaxEpisodesPerAnime:    20,
			MaxConcurrentDownloads: -1,
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		w := httptest.NewRecorder()
		handler(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("Expected status code %d, got %d", http.StatusBadRequest, w.Code)
		}
	})

	t.Run("PUT with negative nyaa_request_delay_seconds returns 400", func(t *testing.T) {
		config := files.Config{
			AnilistUsernames:        []string{"newuser"},
			CompletedAnimePath:      "/tmp/newcompleted",
			CheckInterval:           15,
			MaxEpisodesPerAnime:     20,
			NyaaRequestDelaySeconds: -0.5,
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		w := httptest.NewRecorder()
		handler(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("Expected status code %d, got %d", http.StatusBadRequest, w.Code)
		}
	})

	t.Run("PUT with missing anilist_username returns 400", func(t *testing.T) {
		config := files.Config{
			CheckInterval:       10,
			MaxEpisodesPerAnime: 12,
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("Expected status code %d, got %d", http.StatusBadRequest, w.Code)
		}

		var response SuccessResponse
		if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
			t.Fatalf("Failed to decode response: %v", err)
		}

		if response.Success {
			t.Error("Expected success=false")
		}

		if response.Error == nil || response.Error.Code != "VALIDATION_ERROR" {
			t.Errorf("Expected VALIDATION_ERROR, got %v", response.Error)
		}
	})

	// 0 tried no magnet at all: no episode ever downloaded one by one.
	t.Run("PUT with episode_retry_limit 0 returns 400", func(t *testing.T) {
		config := files.Config{CompletedAnimePath: "/tmp/completed", CheckInterval: 10, MaxEpisodesPerAnime: 12}
		jsonData, _ := json.Marshal(config)
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData)))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "retry limit must be at least 1") {
			t.Errorf("got %d %s, want 400 for the retry limit", w.Code, w.Body.String())
		}
	})

	t.Run("PUT with invalid check_interval returns 400", func(t *testing.T) {
		config := files.Config{
			AnilistUsernames:    []string{"testuser"},
			CompletedAnimePath:  "/tmp/completed",
			CheckInterval:       0,
			MaxEpisodesPerAnime: 12,
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("Expected status code %d, got %d", http.StatusBadRequest, w.Code)
		}
	})

	t.Run("PUT with missing completed_anime_path returns 400", func(t *testing.T) {
		config := files.Config{
			AnilistUsernames:    []string{"testuser"},
			CheckInterval:       10,
			MaxEpisodesPerAnime: 12,
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("Expected status code %d, got %d", http.StatusBadRequest, w.Code)
		}
	})

	// qBittorrent writes into the library: a writable folder is all it needs (there is no hardlink
	// probe any more).
	t.Run("PUT with a writable library saves", func(t *testing.T) {
		noLinksServer := &Server{State: state, FileManager: mockFM, Librarian: &stubLibrarian{}}
		config := files.Config{
			CompletedAnimePath:  t.TempDir(),
			CheckInterval:       10,
			MaxEpisodesPerAnime: 12,
			EpisodeRetryLimit:   5,
		}
		jsonData, _ := json.Marshal(config)
		w := httptest.NewRecorder()
		handleUpdateConfig(noLinksServer)(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData)))
		if w.Code != http.StatusOK {
			t.Errorf("a writable library must save, got %d: %s", w.Code, w.Body.String())
		}
	})

	// The incomplete folder (decisions/141) must already exist and sit apart from the library.
	t.Run("PUT validates the incomplete folder", func(t *testing.T) {
		lib := t.TempDir()
		for _, tc := range []struct {
			name       string
			incomplete string
			want       int
		}{
			{"an existing folder elsewhere", t.TempDir(), http.StatusOK},
			{"a missing folder", filepath.Join(t.TempDir(), "unmounted"), http.StatusBadRequest},
			{"a relative path", "incomplete", http.StatusBadRequest},
			{"inside the library", lib, http.StatusBadRequest},
		} {
			config := files.Config{
				CompletedAnimePath:  lib,
				CheckInterval:       10,
				MaxEpisodesPerAnime: 12,
				EpisodeRetryLimit:   5,
				IncompletePath:      tc.incomplete,
			}
			jsonData, _ := json.Marshal(config)
			w := httptest.NewRecorder()
			handleUpdateConfig(&Server{State: state, FileManager: mockFM})(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData)))
			if w.Code != tc.want {
				t.Errorf("%s: got %d, want %d: %s", tc.name, w.Code, tc.want, w.Body.String())
			}
		}
		if _, err := os.Stat(filepath.Join(lib, "unmounted")); err == nil {
			t.Error("validation must never create the incomplete folder")
		}
	})

	for _, bad := range []files.Config{
		{IncompleteMinFreeDiskGB: -1},
		{IncompleteFiles: "tmp"},
		{EpisodeNumbering: "absolute"},
	} {
		t.Run(fmt.Sprintf("PUT with invalid direct-mode value %+v returns 400", bad), func(t *testing.T) {
			bad.CompletedAnimePath = "/tmp/newcompleted"
			bad.CheckInterval = 10
			bad.MaxEpisodesPerAnime = 12
			jsonData, _ := json.Marshal(bad)
			w := httptest.NewRecorder()
			handler(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData)))
			if w.Code != http.StatusBadRequest {
				t.Errorf("Expected status code %d, got %d", http.StatusBadRequest, w.Code)
			}
		})
	}

	t.Run("PUT with invalid JSON returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBufferString("invalid json"))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("Expected status code %d, got %d", http.StatusBadRequest, w.Code)
		}
	})
}

func TestHandleConfig(t *testing.T) {
	state := daemon.NewState()
	mockFM := &mockFileManager{}
	server := &Server{
		State:       state,
		FileManager: mockFM,
	}

	handler := handleConfig(server)

	t.Run("GET method calls handleGetConfig", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/config", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}
	})

	t.Run("PUT method calls handleUpdateConfig", func(t *testing.T) {
		config := files.Config{
			AnilistUsernames:      []string{"testuser"},
			CompletedAnimePath:    "/tmp/completed",
			CheckInterval:         10,
			MaxEpisodesPerAnime:   12,
			EpisodeRetryLimit:     5,
			DeleteWatchedEpisodes: true,
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, w.Code)
		}
	})

	t.Run("Unsupported method returns 405", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/config", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("Expected status code %d, got %d", http.StatusMethodNotAllowed, w.Code)
		}
	})
}

func TestHandleUpdateConfig_NoSavePath(t *testing.T) {
	// There is no save_path: the download directory is derived from the library.
	t.Run("PUT with only completed_anime_path is accepted", func(t *testing.T) {
		mockFM := &mockFileManager{}
		handler := handleUpdateConfig(&Server{State: daemon.NewState(), FileManager: mockFM})

		config := files.Config{
			AnilistUsernames:    []string{"testuser"},
			CompletedAnimePath:  "/tmp/completed",
			CheckInterval:       10,
			MaxEpisodesPerAnime: 12,
			EpisodeRetryLimit:   5,
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status code %d, got %d (body: %s)", http.StatusOK, w.Code, w.Body.String())
		}
	})

}

// max_episodes_per_anime = 0 now means "no cap" and must be accepted: it was the only cap in
// the project that forbade zero.
func TestSaveConfig_AcceptsZeroMaxEpisodesPerAnime(t *testing.T) {
	mockFM := &mockFileManager{}
	handler := handleUpdateConfig(&Server{State: daemon.NewState(), FileManager: mockFM})

	config := files.Config{
		AnilistUsernames:    []string{"testuser"},
		CompletedAnimePath:  "/tmp/completed",
		CheckInterval:       10,
		MaxEpisodesPerAnime: 0,
		EpisodeRetryLimit:   5,
	}

	jsonData, _ := json.Marshal(config)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("want 200 for the cap turned off, got %d: %s", w.Code, w.Body.String())
	}
}

// TestHandleUpdateConfig_NoAniListAccount: an AniList account is no longer required. With
// standalone animes the app works with no list at all; the library is still required,
// because without it there is nowhere to download to.
func TestHandleUpdateConfig_NoAniListAccount(t *testing.T) {
	t.Run("PUT without anilist_usernames is accepted", func(t *testing.T) {
		mockFM := &mockFileManager{}
		handler := handleUpdateConfig(&Server{State: daemon.NewState(), FileManager: mockFM})

		config := files.Config{
			AnilistUsernames:    []string{},
			CompletedAnimePath:  "/tmp/completed",
			CheckInterval:       10,
			MaxEpisodesPerAnime: 12,
			EpisodeRetryLimit:   5,
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("want 200 without an AniList account, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("PUT without completed_anime_path is still 400", func(t *testing.T) {
		mockFM := &mockFileManager{}
		handler := handleUpdateConfig(&Server{State: daemon.NewState(), FileManager: mockFM})

		config := files.Config{
			AnilistUsernames:    []string{},
			CheckInterval:       10,
			MaxEpisodesPerAnime: 12,
			EpisodeRetryLimit:   5,
		}

		jsonData, _ := json.Marshal(config)
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		handler(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400 without a library, got %d", w.Code)
		}
	})
}

// A PUT with no qbittorrent_url saves qBittorrent's default address, as an empty value in
// config.json loads (decisions/159).
func TestSaveConfig_EmptyQBittorrentURLSavesTheDefault(t *testing.T) {
	mockFM := &mockFileManager{}
	handler := handleUpdateConfig(&Server{State: daemon.NewState(), FileManager: mockFM})
	config := files.Config{CompletedAnimePath: t.TempDir(), CheckInterval: 10, EpisodeRetryLimit: 5}
	jsonData, _ := json.Marshal(config)
	w := httptest.NewRecorder()
	handler(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData)))
	if w.Code != http.StatusOK {
		t.Fatalf("got %d: %s", w.Code, w.Body.String())
	}
	if mockFM.configs == nil || mockFM.configs.QBittorrentURL != files.DefaultQBittorrentURL {
		t.Fatalf("saved qbittorrent_url = %+v, want the default", mockFM.configs)
	}
}

// A full PUT's ranking is decoded over the saved one: a family that leaves its languages out keeps
// the saved list, so the next load doesn't put the criterion back first. Only an explicit null saves
// null (decisions/233).
func TestSaveConfig_KeepsTheSavedRankingABodyLeavesOut(t *testing.T) {
	library := t.TempDir()
	saved := func() *files.Config {
		return &files.Config{CompletedAnimePath: library, CheckInterval: 10, EpisodeRetryLimit: 5,
			Priorities: nyaa.Priorities{
				Web: nyaa.FamilyRanking{CriteriaOrder: []string{"fansub"}, Fansubs: []string{"erai-raws"}, Languages: []string{"ja", "en"}},
				BD:  nyaa.FamilyRanking{CriteriaOrder: []string{"language", "health"}, Languages: []string{"dual"}},
			}}
	}
	put := func(t *testing.T, priorities string) *files.Config {
		t.Helper()
		body := map[string]any{"completed_anime_path": library, "check_interval": 10, "episode_retry_limit": 5}
		if priorities != "" {
			body["priorities"] = json.RawMessage(priorities)
		}
		jsonData, _ := json.Marshal(body)
		mockFM := &mockFileManager{configs: saved()}
		w := httptest.NewRecorder()
		handleUpdateConfig(&Server{State: daemon.NewState(), FileManager: mockFM})(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData)))
		if w.Code != http.StatusOK {
			t.Fatalf("got %d: %s", w.Code, w.Body.String())
		}
		return mockFM.configs
	}
	t.Run("a family without languages keeps the saved list", func(t *testing.T) {
		got := put(t, `{"web": {"criteria_order": ["fansub"], "fansubs": ["subsplease"]}, "bd": {"languages": null}}`)
		if web := got.Priorities.Web; !slices.Equal(web.Languages, []string{"ja", "en"}) || !slices.Equal(web.Fansubs, []string{"subsplease"}) {
			t.Errorf("web = %+v, want the saved languages and the sent fansubs", web)
		}
		if got.Priorities.BD.Languages != nil {
			t.Errorf("bd languages = %v, want the null the body sent", got.Priorities.BD.Languages)
		}
	})
	t.Run("a ranking under a key in other capitals is read, as the decoder reads it", func(t *testing.T) {
		body, _ := json.Marshal(map[string]any{"completed_anime_path": library, "check_interval": 10, "episode_retry_limit": 5,
			"Priorities": json.RawMessage(`{"web": {"fansubs": ["subsplease"]}}`)})
		mockFM := &mockFileManager{configs: saved()}
		w := httptest.NewRecorder()
		handleUpdateConfig(&Server{State: daemon.NewState(), FileManager: mockFM})(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("got %d: %s", w.Code, w.Body.String())
		}
		if web := mockFM.configs.Priorities.Web; !slices.Equal(web.Fansubs, []string{"subsplease"}) || !slices.Equal(web.Languages, []string{"ja", "en"}) {
			t.Errorf("web = %+v, want the sent fansubs over the saved ranking", web)
		}
	})
	t.Run("a body without priorities keeps the saved ranking", func(t *testing.T) {
		got := put(t, "")
		if !slices.Equal(got.Priorities.Web.Languages, []string{"ja", "en"}) || !slices.Equal(got.Priorities.BD.CriteriaOrder, []string{"language", "health"}) {
			t.Errorf("priorities = %+v, want the saved ones", got.Priorities)
		}
	})
}

// The partial PUTs write their part and nothing else, and skip the full PUT's checks: a library
// path that doesn't exist, which PUT /config would refuse, doesn't stop a priorities save.
func TestUpdateConfigParts(t *testing.T) {
	saved := func() *files.Config {
		return &files.Config{CompletedAnimePath: "/nonexistent/library", CheckInterval: 10, EpisodeRetryLimit: 3, MinSeeders: 7,
			Priorities:    nyaa.Priorities{Web: nyaa.FamilyRanking{Fansubs: []string{"SubsPlease"}, Codecs: []string{"h.264"}}},
			Notifications: files.NotificationsConfig{Webhooks: []files.WebhookPreset{{Name: "discord"}}, BatchWindowSeconds: 60}}
	}
	t.Run("priorities", func(t *testing.T) {
		mockFM := &mockFileManager{configs: saved()}
		w := httptest.NewRecorder()
		handleUpdatePriorities(&Server{State: daemon.NewState(), FileManager: mockFM})(w, httptest.NewRequest(http.MethodPut, "/api/v1/config/priorities", strings.NewReader(`{"web":{"codecs":["hevc"]}}`)))
		if w.Code != http.StatusOK {
			t.Fatalf("got %d: %s", w.Code, w.Body.String())
		}
		// WEB's codecs changed; its fansubs, left out of the body, keep their saved value.
		if got := mockFM.configs; len(got.Priorities.Web.Codecs) != 1 || got.Priorities.Web.Codecs[0] != "hevc" || len(got.Priorities.Web.Fansubs) != 1 || got.MinSeeders != 7 || got.CompletedAnimePath != "/nonexistent/library" {
			t.Fatalf("saved = %+v", got)
		}
	})
	t.Run("notifications", func(t *testing.T) {
		mockFM := &mockFileManager{configs: saved()}
		w := httptest.NewRecorder()
		handleUpdateNotifications(&Server{State: daemon.NewState(), FileManager: mockFM})(w, httptest.NewRequest(http.MethodPut, "/api/v1/config/notifications", strings.NewReader(`{"batch_window_seconds":45}`)))
		// The body leaves the webhooks out: they stay.
		if w.Code != http.StatusOK || mockFM.configs.Notifications.BatchWindowSeconds != 45 || len(mockFM.configs.Notifications.Webhooks) != 1 || mockFM.configs.MinSeeders != 7 {
			t.Fatalf("got %d, saved %+v", w.Code, mockFM.configs)
		}
	})
	t.Run("a negative batch window is refused", func(t *testing.T) {
		mockFM := &mockFileManager{configs: saved()}
		w := httptest.NewRecorder()
		handleUpdateNotifications(&Server{State: daemon.NewState(), FileManager: mockFM})(w, httptest.NewRequest(http.MethodPut, "/api/v1/config/notifications", strings.NewReader(`{"batch_window_seconds":-1}`)))
		if w.Code != http.StatusBadRequest || mockFM.configs.Notifications.BatchWindowSeconds != 60 {
			t.Fatalf("got %d, saved %+v", w.Code, mockFM.configs.Notifications)
		}
	})
	t.Run("a null webhooks list is saved as an empty one", func(t *testing.T) {
		mockFM := &mockFileManager{configs: saved()}
		w := httptest.NewRecorder()
		handleUpdateNotifications(&Server{State: daemon.NewState(), FileManager: mockFM})(w, httptest.NewRequest(http.MethodPut, "/api/v1/config/notifications", strings.NewReader(`{"webhooks":null}`)))
		if w.Code != http.StatusOK || mockFM.configs.Notifications.Webhooks == nil || len(mockFM.configs.Notifications.Webhooks) != 0 {
			t.Fatalf("got %d, webhooks %#v", w.Code, mockFM.configs.Notifications.Webhooks)
		}
	})
	t.Run("a body that isn't a JSON object is refused", func(t *testing.T) {
		w := httptest.NewRecorder()
		handleUpdatePriorities(&Server{State: daemon.NewState(), FileManager: &mockFileManager{configs: saved()}})(w, httptest.NewRequest(http.MethodPut, "/api/v1/config/priorities", strings.NewReader(`["hevc"]`)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d", w.Code)
		}
	})
	t.Run("only PUT", func(t *testing.T) {
		w := httptest.NewRecorder()
		handleUpdatePriorities(&Server{State: daemon.NewState(), FileManager: &mockFileManager{configs: saved()}})(w, httptest.NewRequest(http.MethodGet, "/api/v1/config/priorities", nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("got %d", w.Code)
		}
	})
}

// A download custom list names its AniList account and a list.
func TestSaveConfig_DownloadCustomListsNeedAccountAndName(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  files.CustomListSource
		want int
	}{
		{"valid", files.CustomListSource{Account: "anilist:me", CustomList: "To download"}, http.StatusOK},
		{"bare name", files.CustomListSource{Account: "me", CustomList: "To download"}, http.StatusBadRequest},
		{"no list", files.CustomListSource{Account: "anilist:me", CustomList: " "}, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := handleUpdateConfig(&Server{State: daemon.NewState(), FileManager: &mockFileManager{}})
			config := files.Config{CompletedAnimePath: "/tmp/completed", CheckInterval: 10, EpisodeRetryLimit: 5, DownloadCustomLists: []files.CustomListSource{tc.src}}
			jsonData, _ := json.Marshal(config)
			w := httptest.NewRecorder()
			handler(w, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBuffer(jsonData)))
			if w.Code != tc.want {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

// The mock's upsert keys a record by anime and episode, like the real FileManager: episode 1 of
// another anime is a record of its own, not the one to overwrite.
func TestMockUpsertEpisodesMatchesByAnimeAndEpisode(t *testing.T) {
	m := &mockFileManager{episodes: []files.EpisodeStruct{{AnimeID: 1, EpisodeNumber: 1, EpisodeHash: "a"}}}
	if err := m.UpsertEpisodes([]files.EpisodeStruct{{AnimeID: 2, EpisodeNumber: 1, EpisodeHash: "b"}, {AnimeID: 1, EpisodeNumber: 1, EpisodeHash: "c"}}); err != nil {
		t.Fatal(err)
	}
	if len(m.episodes) != 2 || m.episodes[0].EpisodeHash != "c" || m.episodes[1].AnimeID != 2 {
		t.Errorf("after the upsert: %+v; want anime 1's record updated and anime 2's appended", m.episodes)
	}
}
