package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/notifications"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client is the HTTP client the CLI uses to talk to the daemon API.
type Client struct {
	baseURL    string
	httpClient *http.Client
	// apiKey signs every request in through the daemon's login (decisions/234); "" sends none.
	apiKey string
}

// APIError is a daemon envelope with success=false. The CLI JSON error uses Code and Message.
type APIError struct {
	Code    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("API error: %s - %s", e.Code, e.Message)
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// slowTimeout bounds the calls that search Nyaa inside the request: RunAnimeDebug (paging plus one
// search per episode on a long series) and BatchRedownloadEpisodes (one search per episode), and the
// download actions, which first wait for a running check (decisions/243). The default 30s is for
// calls that answer from local state; these take minutes.
const slowTimeout = 10 * time.Minute

// sendSlow is send with slowTimeout instead of the client's default.
func (c *Client) sendSlow(method, path string, body, target interface{}) error {
	slow := *c.httpClient
	slow.Timeout = slowTimeout
	resp, err := c.doRequestWith(&slow, method, path, body)
	if err != nil {
		return err
	}
	return c.parseResponse(resp, target)
}

func (c *Client) doRequest(method, path string, body interface{}) (*http.Response, error) {
	return c.doRequestWith(c.httpClient, method, path, body)
}

func (c *Client) doRequestWith(httpClient *http.Client, method, path string, body interface{}) (*http.Response, error) {
	var reqBody io.Reader
	if body != nil {
		jsonData, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal request body: %w", err)
		}
		reqBody = bytes.NewBuffer(jsonData)
	}

	req, err := http.NewRequest(method, c.baseURL+path, reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		req.Header.Set(APIKeyHeader, c.apiKey)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}

	return resp, nil
}

func (c *Client) parseResponse(resp *http.Response, target interface{}) error {
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response body: %w", err)
	}

	var apiResp SuccessResponse
	if err := json.Unmarshal(body, &apiResp); err != nil {
		return fmt.Errorf("failed to unmarshal response: %w", err)
	}

	if !apiResp.Success {
		if apiResp.Error != nil {
			return &APIError{Code: apiResp.Error.Code, Message: apiResp.Error.Message}
		}
		return &APIError{Code: "API_ERROR", Message: "API returned error response"}
	}

	if target != nil && apiResp.Data != nil {
		dataBytes, err := json.Marshal(apiResp.Data)
		if err != nil {
			return fmt.Errorf("failed to marshal response data: %w", err)
		}
		if err := json.Unmarshal(dataBytes, target); err != nil {
			return fmt.Errorf("failed to unmarshal response data: %w", err)
		}
	}

	return nil
}

func (c *Client) get(path string, target interface{}) error {
	resp, err := c.doRequest(http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	return c.parseResponse(resp, target)
}

func (c *Client) send(method, path string, body, target interface{}) error {
	resp, err := c.doRequest(method, path, body)
	if err != nil {
		return err
	}
	return c.parseResponse(resp, target)
}

func (c *Client) GetStatus() (*StatusResponse, error) {
	var statusResp StatusResponse
	if err := c.get("/api/v1/status", &statusResp); err != nil {
		return nil, err
	}
	return &statusResp, nil
}

func (c *Client) GetConfig() (*files.Config, error) {
	var config files.Config
	if err := c.get("/api/v1/config", &config); err != nil {
		return nil, err
	}
	return &config, nil
}

func (c *Client) UpdateConfig(config *files.Config) error {
	return c.send(http.MethodPut, "/api/v1/config", config, nil)
}

// UpdatePriorities writes the priority lists only (PUT /config/priorities): the lists the JSON
// names, merged over the saved ones.
func (c *Client) UpdatePriorities(priorities json.RawMessage) error {
	return c.send(http.MethodPut, "/api/v1/config/priorities", priorities, nil)
}

// UpdateNotifications writes the notification settings only (PUT /config/notifications).
func (c *Client) UpdateNotifications(notifications files.NotificationsConfig) error {
	return c.send(http.MethodPut, "/api/v1/config/notifications", notifications, nil)
}

// GetUpdate is GET /update: the installed and newest versions, whether this install can update
// itself, and how the last update went.
func (c *Client) GetUpdate() (*UpdateStatusResponse, error) {
	var out UpdateStatusResponse
	if err := c.get("/api/v1/update", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RequestUpdate is POST /update: version "" asks for the newest on the channel.
func (c *Client) RequestUpdate(version string) (*UpdateRequestResponse, error) {
	var out UpdateRequestResponse
	if err := c.send(http.MethodPost, "/api/v1/update", UpdateRequestBody{Version: version}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateUpdateSettings is PUT /config/updates: the fields left nil keep their saved value.
func (c *Client) UpdateUpdateSettings(settings UpdateSettingsBody) error {
	return c.send(http.MethodPut, "/api/v1/config/updates", settings, nil)
}

// GetAnimes also returns the accounts whose list failed for this response (FailedAccountsHeader),
// as "<source>:<username>" keys; none of the animes carries them.
func (c *Client) GetAnimes() ([]AnimeInfo, []string, error) {
	resp, err := c.doRequest(http.MethodGet, "/api/v1/animes", nil)
	if err != nil {
		return nil, nil, err
	}
	var failed []string
	if h := resp.Header.Get(FailedAccountsHeader); h != "" {
		failed = strings.Split(h, ",")
	}
	var animes []AnimeInfo
	if err := c.parseResponse(resp, &animes); err != nil {
		return nil, nil, err
	}
	return animes, failed, nil
}

func (c *Client) TriggerCheck() error {
	return c.send(http.MethodPost, "/api/v1/check", nil, nil)
}

func (c *Client) StartLoop() error {
	return c.send(http.MethodPost, "/api/v1/daemon/start", nil, nil)
}

func (c *Client) StopLoop() error {
	return c.send(http.MethodPost, "/api/v1/daemon/stop", nil, nil)
}

func (c *Client) GetLastCheck() (*daemon.CheckReport, error) {
	var report daemon.CheckReport
	if err := c.get("/api/v1/last-check", &report); err != nil {
		return nil, err
	}
	return &report, nil
}

func (c *Client) GetPriorityDefaults() (nyaa.Priorities, error) {
	var priorities nyaa.Priorities
	if err := c.get("/api/v1/config/priorities/defaults", &priorities); err != nil {
		return nyaa.Priorities{}, err
	}
	return priorities, nil
}

func (c *Client) SearchAniList(term string, includeUnreleased bool) ([]AniListSearchResult, error) {
	q := url.Values{}
	q.Set("q", term)
	if includeUnreleased {
		q.Set("include_unreleased", "true")
	}
	var results []AniListSearchResult
	if err := c.get("/api/v1/anilist/search?"+q.Encode(), &results); err != nil {
		return nil, err
	}
	return results, nil
}

// GetEpisodeTorrentCandidates lists the torrents for one episode (the single-episode picker).
func (c *Client) GetEpisodeTorrentCandidates(id, episode int, query string) (*TorrentCandidatesResponse, error) {
	path := "/api/v1/animes/" + strconv.Itoa(id) + "/episodes/" + strconv.Itoa(episode) + "/torrent-candidates"
	if query != "" {
		q := url.Values{}
		q.Set("q", query)
		path += "?" + q.Encode()
	}
	var out TorrentCandidatesResponse
	if err := c.get(path, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetTorrentCandidates(id int, query string) (*TorrentCandidatesResponse, error) {
	return c.GetTorrentCandidatesInQueue(id, query, "")
}

// GetTorrentCandidatesInQueue ranks the candidates as download queue queue would ("" = the anime's
// own queue): what Add anime shows before the anime is in the queue it chose (decisions/164).
func (c *Client) GetTorrentCandidatesInQueue(id int, query, queue string) (*TorrentCandidatesResponse, error) {
	path := "/api/v1/animes/" + strconv.Itoa(id) + "/torrent-candidates"
	q := url.Values{}
	if query != "" {
		q.Set("q", query)
	}
	if queue != "" {
		q.Set("queue", queue)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out TorrentCandidatesResponse
	if err := c.get(path, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetTorrentCandidateDetail(id, nyaaID int) (*TorrentCandidateDetail, error) {
	var out TorrentCandidateDetail
	if err := c.get("/api/v1/animes/"+strconv.Itoa(id)+"/torrent-candidates/"+strconv.Itoa(nyaaID), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) AddStandaloneAnime(req StandaloneAnimeRequest) (*StandaloneAnimeAddResponse, error) {
	var out StandaloneAnimeAddResponse
	if err := c.sendSlow(http.MethodPost, "/api/v1/standalone-animes", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RemoveStandaloneAnime(id int, deleteEpisodes bool) error {
	path := "/api/v1/standalone-animes/" + strconv.Itoa(id)
	if deleteEpisodes {
		path += "?delete_episodes=true"
	}
	return c.send(http.MethodDelete, path, nil, nil)
}

// DeleteAnime is DELETE /api/v1/animes/{id}: removes an anime added by hand (its files with
// deleteFiles), or deletes a list anime's files and/or blacklists it (decisions/155).
func (c *Client) DeleteAnime(id int, deleteFiles, blacklist bool) (*AnimeDeleteResponse, error) {
	q := url.Values{}
	if deleteFiles {
		q.Set("delete_files", "true")
	}
	if blacklist {
		q.Set("blacklist", "true")
	}
	path := "/api/v1/animes/" + strconv.Itoa(id)
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out AnimeDeleteResponse
	if err := c.send(http.MethodDelete, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetBlacklist lists the anime on the app's blacklist, newest first.
func (c *Client) GetBlacklist() ([]BlacklistEntry, error) {
	var out []BlacklistEntry
	if err := c.get("/api/v1/blacklist", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// BlacklistAnime puts an anime on the app's blacklist; its unfinished torrents are paused.
func (c *Client) BlacklistAnime(id int) error {
	return c.send(http.MethodPost, "/api/v1/blacklist", BlacklistAddRequest{MediaID: id}, nil)
}

// UnblacklistAnime takes an anime off the app's blacklist; the torrents it paused resume.
func (c *Client) UnblacklistAnime(id int) error {
	return c.send(http.MethodDelete, "/api/v1/blacklist/"+strconv.Itoa(id), nil, nil)
}

func (c *Client) GetAnimeSettings(id int) (*files.AnimeSettings, error) {
	var settings files.AnimeSettings
	if err := c.get("/api/v1/animes/"+strconv.Itoa(id)+"/settings", &settings); err != nil {
		return nil, err
	}
	return &settings, nil
}

// AnimeReleases lists the torrents that brought an anime's episodes, with their release details.
func (c *Client) AnimeReleases(id int) ([]AnimeReleaseCard, error) {
	var out []AnimeReleaseCard
	if err := c.get("/api/v1/animes/"+strconv.Itoa(id)+"/releases", &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) UpdateAnimeSettings(id, progress int) error {
	body := map[string]int{"progress": progress}
	return c.send(http.MethodPut, "/api/v1/animes/"+strconv.Itoa(id)+"/settings", body, nil)
}

// UpdateAnimeShoko sets an anime's Shoko match by hand, or clears it (Auto).
func (c *Client) UpdateAnimeShoko(id int, match ShokoMatchRequest) error {
	body := map[string]ShokoMatchRequest{"shoko": match}
	return c.send(http.MethodPut, "/api/v1/animes/"+strconv.Itoa(id)+"/settings", body, nil)
}

// UpdateAnimeShokoPacks sets whether a pack chosen for the anime keeps the episodes in Shoko it
// brings: files.ShokoPackDownload, files.ShokoPackRemove, or ShokoPackDefault for the global setting.
func (c *Client) UpdateAnimeShokoPacks(id int, value string) error {
	body := map[string]string{"shoko_pack_episodes": value}
	return c.send(http.MethodPut, "/api/v1/animes/"+strconv.Itoa(id)+"/settings", body, nil)
}

// ShokoLogin signs the daemon in to Shoko; only the API key Shoko returns is saved.
func (c *Client) ShokoLogin(url, username, password string) error {
	return c.sendSlow(http.MethodPost, "/api/v1/shoko/login", shokoLoginRequest{URL: url, Username: username, Password: password}, nil)
}

func (c *Client) ShokoStatus() (*ShokoStatus, error) {
	var out ShokoStatus
	if err := c.get("/api/v1/shoko/status", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ShokoSync starts a pass that syncs with Shoko; full reads all of Shoko again.
func (c *Client) ShokoSync(full bool) error {
	return c.send(http.MethodPost, "/api/v1/shoko/sync", map[string]bool{"full": full}, nil)
}

// UpdateAnimeRoot sets the download root an anime's new torrents go to first; "" drops the
// override (decisions/154).
func (c *Client) UpdateAnimeRoot(id int, root string) error {
	body := map[string]string{"root": root}
	return c.send(http.MethodPut, "/api/v1/animes/"+strconv.Itoa(id)+"/settings", body, nil)
}

func (c *Client) GetAnimeEpisodes(id int) (*AnimeDetailResponse, error) {
	var detail AnimeDetailResponse
	if err := c.get("/api/v1/animes/"+strconv.Itoa(id)+"/episodes", &detail); err != nil {
		return nil, err
	}
	return &detail, nil
}

func (c *Client) DownloadEpisode(id, episode int) error {
	return c.sendSlow(http.MethodPost, episodePath(id, episode)+"/download", nil, nil)
}

// FindAgainEpisode searches Nyaa now for one episode and takes its best release (decisions/208).
func (c *Client) FindAgainEpisode(id, episode int) (*daemon.FindAgainResult, error) {
	var out daemon.FindAgainResult
	if err := c.sendSlow(http.MethodPost, episodePath(id, episode)+"/find-again", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// FindAgainAnime searches Nyaa now for a whole anime and takes each episode's best release.
func (c *Client) FindAgainAnime(id int) (*daemon.FindAgainResult, error) {
	var out daemon.FindAgainResult
	if err := c.sendSlow(http.MethodPost, "/api/v1/animes/"+strconv.Itoa(id)+"/find-again", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetEpisodeNow searches Nyaa now for an episode the app is waiting for and downloads its best
// release, as the check would have (decisions/209).
func (c *Client) GetEpisodeNow(id, episode int) (*daemon.FindAgainResult, error) {
	var out daemon.FindAgainResult
	if err := c.sendSlow(http.MethodPost, episodePath(id, episode)+"/get-now", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RedownloadEpisode(id, episode int) error {
	return c.sendSlow(http.MethodPost, episodePath(id, episode)+"/redownload", nil, nil)
}

func (c *Client) DeleteEpisode(id, episode int) error {
	return c.send(http.MethodDelete, episodePath(id, episode), nil, nil)
}

// BatchDeleteEpisodes deletes N episodes of one anime in one removal, so a shared pack is freed.
func (c *Client) BatchDeleteEpisodes(id int, episodes []int) error {
	return c.send(http.MethodPost, "/api/v1/animes/"+strconv.Itoa(id)+"/episodes/batch-delete", map[string][]int{"episodes": episodes}, nil)
}

// BatchRedownloadResult is what a batch redownload started and what it could not.
type BatchRedownloadResult struct {
	Redownloaded []int `json:"redownloaded"`
	Failed       []struct {
		Episode int    `json:"episode"`
		Error   string `json:"error"`
	} `json:"failed"`
}

// BatchRedownloadEpisodes redownloads N episodes of one anime. One failure does not stop the rest:
// the result lists both.
func (c *Client) BatchRedownloadEpisodes(id int, episodes []int) (*BatchRedownloadResult, error) {
	var result BatchRedownloadResult
	if err := c.sendSlow(http.MethodPost, "/api/v1/animes/"+strconv.Itoa(id)+"/episodes/batch-redownload", map[string][]int{"episodes": episodes}, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) ReleaseEpisode(id, episode int) error {
	return c.send(http.MethodPost, episodePath(id, episode)+"/release", nil, nil)
}

// ReplaceAnime is POST /animes/{id}/replace.
func (c *Client) ReplaceAnime(id int, req ReplaceAnimeRequest) error {
	return c.sendSlow(http.MethodPost, "/api/v1/animes/"+strconv.Itoa(id)+"/replace", req, nil)
}

func (c *Client) ReplaceEpisode(id, episode int, magnet string) error {
	return c.sendSlow(http.MethodPost, episodePath(id, episode)+"/replace", map[string]string{"magnet": magnet}, nil)
}

func (c *Client) GetTorrents() ([]TorrentResponse, error) {
	var torrents []TorrentResponse
	if err := c.get("/api/v1/torrents", &torrents); err != nil {
		return nil, err
	}
	return torrents, nil
}

func (c *Client) GetTorrentFiles(hash string) ([]TorrentFileResponse, error) {
	var list []TorrentFileResponse
	if err := c.get("/api/v1/torrents/"+hash+"/files", &list); err != nil {
		return nil, err
	}
	return list, nil
}

// ChooseTorrentFiles is PUT /torrents/{hash}/files: stop downloading skip (a file on disk is
// deleted), download want again (decisions/165).
func (c *Client) ChooseTorrentFiles(hash string, req TorrentFileChoiceRequest) (*daemon.FileChoiceResult, error) {
	var out daemon.FileChoiceResult
	if err := c.send(http.MethodPut, "/api/v1/torrents/"+hash+"/files", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PauseTorrent(hash string) error {
	return c.send(http.MethodPost, "/api/v1/torrents/"+hash+"/pause", nil, nil)
}

func (c *Client) ResumeTorrent(hash string) error {
	return c.send(http.MethodPost, "/api/v1/torrents/"+hash+"/resume", nil, nil)
}

func (c *Client) AnnounceTorrent(hash string) error {
	return c.send(http.MethodPost, "/api/v1/torrents/"+hash+"/announce", nil, nil)
}

func (c *Client) PrioritizeTorrent(hash string) error {
	return c.send(http.MethodPost, "/api/v1/torrents/"+hash+"/prioritize", nil, nil)
}

// RedownloadMissingFiles fetches again the missing files of finished direct-mode torrents: the
// given hashes, or all of them when none are given. Slow: qBittorrent rechecks each torrent's files
// in turn, and a library folder that was replaced may hold hundreds.
func (c *Client) RedownloadMissingFiles(hashes []string) (*daemon.RedownloadResult, error) {
	var result daemon.RedownloadResult
	var body interface{}
	if len(hashes) > 0 {
		body = RedownloadMissingRequest{Hashes: hashes}
	}
	if err := c.sendSlow(http.MethodPost, "/api/v1/torrents/redownload-missing", body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// TestTorrentClient runs the qBittorrent connection test against the saved settings.
func (c *Client) TestTorrentClient() (*torrents.QBitTestResult, error) {
	var result torrents.QBitTestResult
	if err := c.sendSlow(http.MethodPost, "/api/v1/torrent-client/test", nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) PrioritizeTorrents(hashes []string) error {
	return c.send(http.MethodPost, "/api/v1/torrents/prioritize", PrioritizeRequest{Hashes: hashes}, nil)
}

func (c *Client) DeleteTorrent(hash string, keepData, block bool) error {
	path := "/api/v1/torrents/" + hash
	q := url.Values{}
	if keepData {
		q.Set("keep_data", "true")
	}
	if block {
		q.Set("block", "true")
	}
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	return c.send(http.MethodDelete, path, nil, nil)
}

func (c *Client) TestWebhook(name string) error {
	return c.send(http.MethodPost, "/api/v1/notifications/webhooks/"+url.PathEscape(name)+"/test", nil, nil)
}

// PreviewWebhook renders preset with the test fire's sample variables; nothing is sent.
func (c *Client) PreviewWebhook(preset files.WebhookPreset) (*notifications.RenderedWebhook, error) {
	var rendered notifications.RenderedWebhook
	if err := c.send(http.MethodPost, "/api/v1/notifications/webhooks/preview", preset, &rendered); err != nil {
		return nil, err
	}
	return &rendered, nil
}

// RunAnimeDebug runs the daemon's debug pass for one anime and returns its summary. Nothing is
// downloaded; the trace lands in the daemon's log.
func (c *Client) RunAnimeDebug(id int) (*daemon.DebugSummary, error) {
	var summary daemon.DebugSummary
	if err := c.sendSlow(http.MethodPost, "/api/v1/animes/"+strconv.Itoa(id)+"/debug", nil, &summary); err != nil {
		return nil, err
	}
	return &summary, nil
}

func episodePath(id, episode int) string {
	return "/api/v1/animes/" + strconv.Itoa(id) + "/episodes/" + strconv.Itoa(episode)
}

// GetQueues lists the download queues in their order (decisions/164).
func (c *Client) GetQueues() ([]Queue, error) {
	var queues []Queue
	if err := c.get("/api/v1/queues", &queues); err != nil {
		return nil, err
	}
	return queues, nil
}

// GetFilters is every filter (decisions/200).
func (c *Client) GetFilters() ([]files.Filter, error) {
	var filters []files.Filter
	if err := c.get("/api/v1/filters", &filters); err != nil {
		return nil, err
	}
	return filters, nil
}

// CreateFilter makes a filter: enabled, priority 0, on no list.
func (c *Client) CreateFilter(name string) (*files.Filter, error) {
	var f files.Filter
	if err := c.send(http.MethodPost, "/api/v1/filters", map[string]string{"name": name}, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// UpdateFilter saves a whole filter; its id stays.
func (c *Client) UpdateFilter(f files.Filter) (*files.Filter, error) {
	var out files.Filter
	if err := c.send(http.MethodPut, "/api/v1/filters/"+url.PathEscape(f.ID), f, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteFilter deletes a filter.
func (c *Client) DeleteFilter(id string) error {
	return c.send(http.MethodDelete, "/api/v1/filters/"+url.PathEscape(id), nil, nil)
}

// GetAnimeFilters is which lists hold an anime and which filters apply to it.
func (c *Client) GetAnimeFilters(id int) (*AnimeFilters, error) {
	var out AnimeFilters
	if err := c.get("/api/v1/animes/"+strconv.Itoa(id)+"/filters", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetLists is every list made in the app with the anime it holds now (decisions/199).
func (c *Client) GetLists() ([]AnimeList, error) {
	var lists []AnimeList
	if err := c.get("/api/v1/lists", &lists); err != nil {
		return nil, err
	}
	return lists, nil
}

// CreateList makes an empty list.
func (c *Client) CreateList(name string) (*AnimeList, error) {
	var l AnimeList
	if err := c.send(http.MethodPost, "/api/v1/lists", map[string]string{"name": name}, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// UpdateList saves a whole list (name, sources, anime, except); its id stays.
func (c *Client) UpdateList(l files.AnimeList) (*AnimeList, error) {
	var out AnimeList
	if err := c.send(http.MethodPut, "/api/v1/lists/"+url.PathEscape(l.ID), l, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteList deletes a list.
func (c *Client) DeleteList(id string) error {
	return c.send(http.MethodDelete, "/api/v1/lists/"+url.PathEscape(id), nil, nil)
}

// CreateQueue makes a queue at the end of the order, ranking as a copy of the default queue.
func (c *Client) CreateQueue(name string) (*Queue, error) {
	var q Queue
	if err := c.send(http.MethodPost, "/api/v1/queues", map[string]string{"name": name}, &q); err != nil {
		return nil, err
	}
	return &q, nil
}

// RenameQueue renames a queue; its id stays.
func (c *Client) RenameQueue(id, name string) error {
	return c.send(http.MethodPut, "/api/v1/queues/"+url.PathEscape(id), map[string]string{"name": name}, nil)
}

// OrderQueues sets the queues' order: every id, once.
func (c *Client) OrderQueues(ids []string) error {
	return c.send(http.MethodPut, "/api/v1/queues/order", map[string][]string{"ids": ids}, nil)
}

// DeleteQueue deletes a queue; its anime go back to the default queue. Returns how many moved.
func (c *Client) DeleteQueue(id string) (int, error) {
	var out struct {
		Moved int `json:"moved_to_default"`
	}
	if err := c.send(http.MethodDelete, "/api/v1/queues/"+url.PathEscape(id), nil, &out); err != nil {
		return 0, err
	}
	return out.Moved, nil
}

// UpdateQueuePriorities writes a queue's ranking, merged over its saved one.
func (c *Client) UpdateQueuePriorities(id string, priorities json.RawMessage) error {
	return c.send(http.MethodPut, "/api/v1/queues/"+url.PathEscape(id)+"/priorities", priorities, nil)
}

// SetQueueNyaaSections gives a queue its own Nyaa categories (decisions/180).
func (c *Client) SetQueueNyaaSections(id string, sections nyaa.Sections) error {
	return c.send(http.MethodPut, "/api/v1/queues/"+url.PathEscape(id)+"/nyaa-sections", sections, nil)
}

// SetQueueRightAway gives a queue its own right-away download for airing anime (decisions/193).
func (c *Client) SetQueueRightAway(id string, on bool) error {
	return c.send(http.MethodPut, "/api/v1/queues/"+url.PathEscape(id)+"/right-away", map[string]bool{"on": on}, nil)
}

// ClearQueueRightAway makes a queue follow config.json's right_away_airing again.
func (c *Client) ClearQueueRightAway(id string) error {
	return c.send(http.MethodDelete, "/api/v1/queues/"+url.PathEscape(id)+"/right-away", nil, nil)
}

// SetQueueOPED gives a queue its own creditless opening/ending download (decisions/211).
func (c *Client) SetQueueOPED(id string, on bool) error {
	return c.send(http.MethodPut, "/api/v1/queues/"+url.PathEscape(id)+"/op-ed", map[string]bool{"on": on}, nil)
}

// ClearQueueOPED makes a queue follow config.json's download_op_ed again.
func (c *Client) ClearQueueOPED(id string) error {
	return c.send(http.MethodDelete, "/api/v1/queues/"+url.PathEscape(id)+"/op-ed", nil, nil)
}

// UpdateAnimeOPED sets whether the anime's creditless openings and endings are taken: OPEDOn,
// OPEDOff, or OPEDDefault to follow its queue again (decisions/211).
func (c *Client) UpdateAnimeOPED(id int, value string) error {
	return c.send(http.MethodPut, "/api/v1/animes/"+strconv.Itoa(id)+"/settings", map[string]string{"op_ed": value}, nil)
}

// AnimeOPED is the anime's creditless opening/ending status.
func (c *Client) AnimeOPED(id int) (*daemon.OPEDStatus, error) {
	var out daemon.OPEDStatus
	if err := c.get("/api/v1/animes/"+strconv.Itoa(id)+"/op-ed", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetOPEDNow searches for the anime's creditless openings and endings now and downloads them.
func (c *Client) GetOPEDNow(id int) (*daemon.OPEDResult, error) {
	var out daemon.OPEDResult
	if err := c.sendSlow(http.MethodPost, "/api/v1/animes/"+strconv.Itoa(id)+"/op-ed", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Books is GET /books: whether books are on, and the followed titles (decisions/229).
func (c *Client) Books() (*daemon.BooksStatus, error) {
	var out daemon.BooksStatus
	if err := c.get("/api/v1/books", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SearchBooks searches the manga, one-shots and light novels of AniList and Kitsu.
func (c *Client) SearchBooks(term string) ([]BookSearchResult, error) {
	var out []BookSearchResult
	if err := c.get("/api/v1/books/search?q="+url.QueryEscape(term), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// BookDaily is the daily book scan: whether it is on, and the last scan's verdicts.
func (c *Client) BookDaily() (*daemon.BookScanView, error) {
	var out daemon.BookScanView
	if err := c.get("/api/v1/books/daily", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// BookPastScan is the running or last past book scan.
func (c *Client) BookPastScan() (*daemon.PastScanStatus, error) {
	var out daemon.PastScanStatus
	if err := c.get("/api/v1/books/past-scan", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// StartBookPastScan starts a past book scan; it answers the request with its defaults filled in.
func (c *Client) StartBookPastScan(req daemon.PastScanRequest) (*daemon.PastScanRequest, error) {
	var out daemon.PastScanRequest
	if err := c.send(http.MethodPost, "/api/v1/books/past-scan", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// StopBookPastScan stops the running past book scan; false when none ran.
func (c *Client) StopBookPastScan() (bool, error) {
	var out struct {
		Stopped bool `json:"stopped"`
	}
	if err := c.send(http.MethodPost, "/api/v1/books/past-scan/stop", nil, &out); err != nil {
		return false, err
	}
	return out.Stopped, nil
}

// AddBook follows a title by hand.
func (c *Client) AddBook(mediaID int) (*daemon.BookView, error) {
	var out daemon.BookView
	if err := c.send(http.MethodPost, "/api/v1/books", map[string]int{"media_id": mediaID}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AddBookByName follows any series by hand, by its name and kind.
func (c *Client) AddBookByName(name, kind string) (*daemon.BookView, error) {
	var out daemon.BookView
	if err := c.send(http.MethodPost, "/api/v1/books", map[string]string{"name": name, "kind": kind}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Book is one followed title.
func (c *Client) Book(mediaID int) (*daemon.BookView, error) {
	var out daemon.BookView
	if err := c.get("/api/v1/books/"+strconv.Itoa(mediaID), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RemoveBook stops following a title added by hand; its downloaded volumes stay.
func (c *Client) RemoveBook(mediaID int) error {
	return c.send(http.MethodDelete, "/api/v1/books/"+strconv.Itoa(mediaID), nil, nil)
}

// UpdateBookSettings changes a title's own settings; a nil field is left as it is.
func (c *Client) UpdateBookSettings(mediaID int, s daemon.BookSettings) (*daemon.BookView, error) {
	var out daemon.BookView
	if err := c.send(http.MethodPut, "/api/v1/books/"+strconv.Itoa(mediaID)+"/settings", s, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// BookCandidates is a title's releases on Nyaa's Literature; query, when set, searches that instead.
func (c *Client) BookCandidates(mediaID int, query string) ([]nyaa.BookCandidate, error) {
	path := "/api/v1/books/" + strconv.Itoa(mediaID) + "/candidates"
	if query != "" {
		path += "?q=" + url.QueryEscape(query)
	}
	var out []nyaa.BookCandidate
	if err := c.sendSlow(http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// BookCandidateFiles is a release's files, with what a download takes by default.
func (c *Client) BookCandidateFiles(mediaID, nyaaID int) (*daemon.BookCandidateFiles, error) {
	var out daemon.BookCandidateFiles
	if err := c.sendSlow(http.MethodGet, "/api/v1/books/"+strconv.Itoa(mediaID)+"/candidates/"+strconv.Itoa(nyaaID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DownloadBook adds a release of a title into its books folder.
func (c *Client) DownloadBook(mediaID int, req daemon.BookDownloadRequest) (*files.BookDownload, error) {
	var out files.BookDownload
	if err := c.sendSlow(http.MethodPost, "/api/v1/books/"+strconv.Itoa(mediaID)+"/download", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetBookNow searches a title now, outside the queue, and downloads its missing volumes.
func (c *Client) GetBookNow(mediaID int) (*daemon.BookNowResult, error) {
	var out daemon.BookNowResult
	if err := c.sendSlow(http.MethodPost, "/api/v1/books/"+strconv.Itoa(mediaID)+"/get-now", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSweep is the daily sweep's state (decisions/190).
func (c *Client) GetSweep() (*daemon.SweepStatus, error) {
	var out daemon.SweepStatus
	if err := c.get("/api/v1/sweep", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RunSweep starts a sweep now; a check follows it.
func (c *Client) RunSweep() error {
	return c.send(http.MethodPost, "/api/v1/sweep", nil, nil)
}

// GetSearchQueue is the search queue's state (decisions/191).
func (c *Client) GetSearchQueue() (*daemon.SearchQueueStatus, error) {
	var out daemon.SearchQueueStatus
	if err := c.get("/api/v1/search-queue", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ClearQueueNyaaSections makes a queue follow the global Nyaa categories again.
func (c *Client) ClearQueueNyaaSections(id string) error {
	return c.send(http.MethodDelete, "/api/v1/queues/"+url.PathEscape(id)+"/nyaa-sections", nil, nil)
}

// SetQueueLimits gives a queue its own size ceilings and seeders floor; a nil field follows the
// global value (decisions/197).
func (c *Client) SetQueueLimits(id string, limits files.QueueLimits) error {
	return c.send(http.MethodPut, "/api/v1/queues/"+url.PathEscape(id)+"/limits", limits, nil)
}

// ClearQueueLimits makes every limit of a queue follow config.json's again.
func (c *Client) ClearQueueLimits(id string) error {
	return c.send(http.MethodDelete, "/api/v1/queues/"+url.PathEscape(id)+"/limits", nil, nil)
}

// MoveAnimeToQueue puts an anime in a queue ("default" for the default queue).
func (c *Client) MoveAnimeToQueue(id int, queue string) error {
	return c.send(http.MethodPut, "/api/v1/animes/"+strconv.Itoa(id)+"/queue", map[string]string{"queue": queue}, nil)
}

// GetReviews lists the releases held for review, newest first; animeID 0 lists every anime's, and
// one anime's also carries its remembered rejections (decisions/172).
func (c *Client) GetReviews(animeID int) (*ReviewsResponse, error) {
	path := "/api/v1/reviews"
	if animeID > 0 {
		path += "?anime=" + strconv.Itoa(animeID)
	}
	var out ReviewsResponse
	if err := c.get(path, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AcceptReview downloads a held release and keeps its title as an alias of the anime.
func (c *Client) AcceptReview(id string) (*ReviewAcceptResponse, error) {
	var out ReviewAcceptResponse
	if err := c.sendSlow(http.MethodPost, "/api/v1/reviews/"+url.PathEscape(id)+"/accept", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RejectReview takes a held release off the list, remembering the release, its title, both or
// neither.
func (c *Client) RejectReview(id string, req ReviewRejectRequest) (*ReviewRejectResponse, error) {
	var out ReviewRejectResponse
	if err := c.send(http.MethodPost, "/api/v1/reviews/"+url.PathEscape(id)+"/reject", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ForgetRejection undoes a remembered rejection of a release name or a title for an anime.
func (c *Client) ForgetRejection(animeID int, name, title string) error {
	q := url.Values{"anime": {strconv.Itoa(animeID)}}
	if name != "" {
		q.Set("name", name)
	}
	if title != "" {
		q.Set("title", title)
	}
	return c.send(http.MethodDelete, "/api/v1/reviews/rejections?"+q.Encode(), nil, nil)
}

// GetFoundFiles lists the files found on disk and their matching state, and the scan's (decisions/215).
func (c *Client) GetFoundFiles() (*FoundFilesResponse, error) {
	var out FoundFilesResponse
	if err := c.get("/api/v1/found-files", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ScanFoundFiles starts a scan of a folder for video files to match to their Nyaa torrents.
func (c *Client) ScanFoundFiles(folder string) (*daemon.FoundScanStatus, error) {
	var out daemon.FoundScanStatus
	if err := c.send(http.MethodPost, "/api/v1/found-files/scan", FoundScanRequest{Folder: folder}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetFoundAnime gives a found file its anime (and, with sameFolder, every file of its folder).
func (c *Client) SetFoundAnime(id string, animeID int, sameFolder bool) (*files.FoundFile, error) {
	var out files.FoundFile
	if err := c.send(http.MethodPost, "/api/v1/found-files/"+url.PathEscape(id)+"/anime", FoundAnimeRequest{AnimeID: animeID, SameFolder: sameFolder}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetFoundTorrent names the Nyaa upload (id or address) a found file came from.
func (c *Client) SetFoundTorrent(id, nyaaRef string) (*files.FoundFile, error) {
	var out files.FoundFile
	if err := c.send(http.MethodPost, "/api/v1/found-files/"+url.PathEscape(id)+"/torrent", FoundTorrentRequest{Nyaa: nyaaRef}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RetryFoundFile queues an unmatched or failed found file again.
func (c *Client) RetryFoundFile(id string) (*files.FoundFile, error) {
	var out files.FoundFile
	if err := c.send(http.MethodPost, "/api/v1/found-files/"+url.PathEscape(id)+"/retry", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ForgetFoundFile drops a found file from the list; the file itself is never touched.
func (c *Client) ForgetFoundFile(id string) error {
	return c.send(http.MethodDelete, "/api/v1/found-files/"+url.PathEscape(id), nil, nil)
}

// GetAnimeAliases lists an anime's aliases, learned and typed, and whether typed ones are on.
func (c *Client) GetAnimeAliases(id int) (*AnimeAliasesResponse, error) {
	var out AnimeAliasesResponse
	if err := c.get("/api/v1/animes/"+strconv.Itoa(id)+"/aliases", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AddAnimeAlias adds a typed alias; refused while typed_aliases is off.
func (c *Client) AddAnimeAlias(id int, name string) (*AnimeAliasesResponse, error) {
	var out AnimeAliasesResponse
	if err := c.send(http.MethodPost, "/api/v1/animes/"+strconv.Itoa(id)+"/aliases", AnimeAliasRequest{Name: name}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RemoveAnimeAlias removes an alias, learned or typed.
func (c *Client) RemoveAnimeAlias(id int, name string) (*AnimeAliasesResponse, error) {
	var out AnimeAliasesResponse
	if err := c.send(http.MethodDelete, "/api/v1/animes/"+strconv.Itoa(id)+"/aliases?name="+url.QueryEscape(name), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ExportLogs downloads the log export zip (GET /logs/export, decisions/222). since is passed as
// given ("" for everything).
func (c *Client) ExportLogs(titles bool, since string) ([]byte, error) {
	q := url.Values{}
	if !titles {
		q.Set("titles", "false")
	}
	if since != "" {
		q.Set("since", since)
	}
	path := "/api/v1/logs/export"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	slow := *c.httpClient
	slow.Timeout = slowTimeout
	resp, err := c.doRequestWith(&slow, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if resp.Header.Get("Content-Type") != "application/zip" {
		if err := c.parseResponse(resp, nil); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("the daemon answered something other than a zip")
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// ListFolders lists a folder's folders on the daemon's machine (GET /folders); "" lists the roots.
func (c *Client) ListFolders(path string) (*FolderListing, error) {
	var out FolderListing
	if err := c.get("/api/v1/folders?path="+url.QueryEscape(path), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AdoptLibrary makes the folder at completed_anime_path the library on record (POST /library/adopt,
// decisions/290).
func (c *Client) AdoptLibrary() (*LibraryAdoptResponse, error) {
	var out LibraryAdoptResponse
	if err := c.send(http.MethodPost, "/api/v1/library/adopt", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateFolder creates a folder on the daemon's machine in an existing parent (POST /folders).
func (c *Client) CreateFolder(path string) (*FolderEntry, error) {
	var out FolderEntry
	if err := c.send(http.MethodPost, "/api/v1/folders", map[string]string{"path": path}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
