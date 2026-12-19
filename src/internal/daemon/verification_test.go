package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/notifications"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

func TestSearchAnilist_FiltersByMediaStatus(t *testing.T) {
	anilistJSON := `{"data": {"Page": {"mediaList": [
		{"id": 1, "status": "CURRENT", "progress": 0, "customLists": {}, "media": {
			"id": 100, "format": "TV", "status": "RELEASING", "episodes": 12,
			"title": {"english": "Airing Anime", "romaji": "Airing Anime"},
			"synonyms": [], "relations": {"edges": []},
			"airingSchedule": {"nodes": []}
		}},
		{"id": 2, "status": "CURRENT", "progress": 0, "customLists": {}, "media": {
			"id": 200, "format": "TV", "status": "NOT_YET_RELEASED", "episodes": 12,
			"title": {"english": "Unreleased Anime", "romaji": "Unreleased Anime"},
			"synonyms": [], "relations": {"edges": []},
			"airingSchedule": {"nodes": []}
		}}
	]}}}`

	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(anilistJSON)), Header: make(http.Header)}, nil
	})
	defer restore()

	config := &files.Config{
		AnilistUsernames:      []string{"user1"},
		CompletedAnimePath:    testLibrary,
		DownloadStatuses:      []string{"CURRENT"},
		DownloadMediaStatuses: []string{"RELEASING", "FINISHED"},
	}

	resp, err := searchAnilist(&mockFileManagerForEpisodes{}, config, nil)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if len(resp.Data.Page.MediaList) != 1 {
		t.Fatalf("expected 1 anime after media-status filter, got %d", len(resp.Data.Page.MediaList))
	}
	if resp.Data.Page.MediaList[0].Media.Id != 100 {
		t.Errorf("expected surviving anime to be media id 100 (RELEASING), got %d", resp.Data.Page.MediaList[0].Media.Id)
	}
}

func TestSearchAnilist_EmptyMediaStatusesAllowsNothing(t *testing.T) {
	anilistJSON := `{"data": {"Page": {"mediaList": [
		{"id": 1, "status": "CURRENT", "progress": 0, "customLists": {}, "media": {
			"id": 100, "format": "TV", "status": "RELEASING", "episodes": 12,
			"title": {"english": "Airing Anime", "romaji": "Airing Anime"},
			"synonyms": [], "relations": {"edges": []},
			"airingSchedule": {"nodes": []}
		}}
	]}}}`

	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(anilistJSON)), Header: make(http.Header)}, nil
	})
	defer restore()

	config := &files.Config{
		AnilistUsernames:      []string{"user1"},
		CompletedAnimePath:    testLibrary,
		DownloadStatuses:      []string{"CURRENT"},
		DownloadMediaStatuses: []string{},
	}

	resp, err := searchAnilist(&mockFileManagerForEpisodes{}, config, nil)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(resp.Data.Page.MediaList) != 0 {
		t.Fatalf("expected 0 animes with empty DownloadMediaStatuses, got %d", len(resp.Data.Page.MediaList))
	}
}

// --- Status-deletion rule across accounts (decisions/043) ---
//
// Download is OR (one account wanting it is enough) and deletion is AND (every account that
// has the anime must want it). What these tests protect is the AND side, where a mistake
// deletes a file.

type statuses = map[int]anilist.MediaListStatus

func deleteRuleConfig() *files.Config {
	return &files.Config{
		AnilistUsernames: []string{"accountA", "accountB"},
		DeleteStatuses:   []string{"DROPPED", "COMPLETED"},
	}
}

var onDisk500 = []int{500}

func TestDeletableMediaIDs_AllAccountsAgree(t *testing.T) {
	got := deletableMediaIDs(deleteRuleConfig(), map[string]statuses{
		"accountA": {500: "COMPLETED"},
		"accountB": {500: "COMPLETED"},
	}, onDisk500)

	if !got[500] {
		t.Error("both accounts want to delete, the anime must be deletable")
	}
}

func TestDeletableMediaIDs_DifferentDeleteStatusesStillDeletes(t *testing.T) {
	// DROPPED in one account and COMPLETED in the other: different statuses, both deletion.
	got := deletableMediaIDs(deleteRuleConfig(), map[string]statuses{
		"accountA": {500: "DROPPED"},
		"accountB": {500: "COMPLETED"},
	}, onDisk500)

	if !got[500] {
		t.Error("different deletion statuses in the two accounts must still delete")
	}
}

func TestDeletableMediaIDs_NeutralStatusInOtherAccountVetoes(t *testing.T) {
	// Account B still intends to watch: deleting here would destroy episodes it wants.
	got := deletableMediaIDs(deleteRuleConfig(), map[string]statuses{
		"accountA": {500: "DROPPED"},
		"accountB": {500: "PLANNING"},
	}, onDisk500)

	if got[500] {
		t.Error("an account with the anime in a neutral status must veto the deletion")
	}
}

func TestDeletableMediaIDs_AccountWithoutTheAnimeDoesNotVeto(t *testing.T) {
	// Account B never had the anime on the list: it does not vote. Without this, the common
	// case (anime tracked by a single account) would never be deleted again.
	got := deletableMediaIDs(deleteRuleConfig(), map[string]statuses{
		"accountA": {500: "DROPPED"},
		"accountB": {},
	}, onDisk500)

	if !got[500] {
		t.Error("an account that does not track the anime cannot veto the deletion")
	}
}

func TestDeletableMediaIDs_NoAccountInDeleteStatusKeepsTheAnime(t *testing.T) {
	// Nobody votes for deleting: an anime no account tracks (removed from every list) keeps its
	// files — "no veto" alone is not a deletion.
	got := deletableMediaIDs(deleteRuleConfig(), map[string]statuses{
		"accountA": {},
		"accountB": {},
	}, onDisk500)

	if got[500] {
		t.Error("an anime no account holds in a delete status must not be deleted")
	}
}

func TestDeletableMediaIDs_FailedAccountFetchVetoes(t *testing.T) {
	// Account B's fetch failed (it is not even in the map): without its opinion there is no
	// unanimity, and the next pass tries again. Deleting in the dark is irreversible.
	got := deletableMediaIDs(deleteRuleConfig(), map[string]statuses{
		"accountA": {500: "DROPPED"},
	}, onDisk500)

	if got[500] {
		t.Error("with one account's list unavailable nothing can be deleted")
	}
}

func TestDeletableMediaIDs_OnlyConsidersAnimesOnDisk(t *testing.T) {
	both := map[string]statuses{"accountA": {500: "DROPPED"}, "accountB": {}}

	if got := deletableMediaIDs(deleteRuleConfig(), both, nil); len(got) != 0 {
		t.Errorf("want no candidates without episodes on disk, got %v", got)
	}
	manual := []files.EpisodeStruct{{EpisodeNumber: 1, AnimeID: 500, ManuallyManaged: true}}
	if got := deletableMediaIDs(deleteRuleConfig(), both, onDiskMediaIDs(manual)); len(got) != 0 {
		t.Errorf("a manually managed episode is never deleted by status, got %v", got)
	}
}

// mockListStatuses answers GetListStatusesByMediaIDs per user from byUser (media id -> status;
// an id missing from the user's map is "not tracked") and records every request's ids.
func mockListStatuses(t *testing.T, byUser map[string]statuses, failUser string) (requests *[][]int, restore func()) {
	t.Helper()
	var seen [][]int
	restore = anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		var payload struct {
			Query     string `json:"query"`
			Variables struct {
				UserName string `json:"userName"`
				MediaIds []int  `json:"mediaIds"`
			} `json:"variables"`
		}
		body, _ := io.ReadAll(req.Body)
		if err := json.Unmarshal(body, &payload); err != nil || !strings.Contains(payload.Query, "mediaId_in") {
			t.Fatalf("unexpected AniList query: %s", body)
		}
		seen = append(seen, payload.Variables.MediaIds)
		if payload.Variables.UserName == failUser {
			return &http.Response{StatusCode: http.StatusInternalServerError, Header: make(http.Header),
				Body: io.NopCloser(strings.NewReader(`{"errors":[{"message":"down","status":500}]}`))}, nil
		}
		var entries []string
		for _, id := range payload.Variables.MediaIds {
			if status, ok := byUser[payload.Variables.UserName][id]; ok {
				entries = append(entries, fmt.Sprintf(`{"status":%q,"media":{"id":%d}}`, status, id))
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(
			`{"data":{"Page":{"mediaList":[` + strings.Join(entries, ",") + `]}}}`))}, nil
	})
	return &seen, restore
}

// The point of fetchListStatuses: the cost is the number of animes ON DISK, never the size of the
// accounts' lists, and the tie-break needs no extra query.
func TestFetchListStatuses_AsksOnlyAboutAnimesOnDisk(t *testing.T) {
	requests, restore := mockListStatuses(t, map[string]statuses{
		"accountA": {500: "COMPLETED", 600: "CURRENT"},
		"accountB": {500: "PLANNING"},
	}, "")
	defer restore()

	saved := []files.EpisodeStruct{
		{EpisodeNumber: 2, AnimeID: 600},
		{EpisodeNumber: 1, AnimeID: 500},
		{EpisodeNumber: 2, AnimeID: 500},
		{EpisodeNumber: 1, AnimeID: 700, ManuallyManaged: true},
	}
	got := fetchListStatuses(deleteRuleConfig(), onDiskMediaIDs(saved))

	if len(*requests) != 2 {
		t.Fatalf("want one request per account, got %d", len(*requests))
	}
	for _, ids := range *requests {
		if fmt.Sprint(ids) != "[500 600]" {
			t.Errorf("want the deduped, sorted on-disk ids without the manually managed one, got %v", ids)
		}
	}
	if got["accountA"][500] != "COMPLETED" || got["accountA"][600] != "CURRENT" {
		t.Errorf("accountA statuses = %v", got["accountA"])
	}
	if _, tracked := got["accountB"][600]; tracked {
		t.Error("an id the account doesn't track must be absent from its map")
	}
	if deletableMediaIDs(deleteRuleConfig(), got, onDiskMediaIDs(saved))[500] {
		t.Error("accountB has 500 in PLANNING: it must veto")
	}
}

func TestFetchListStatuses_ChunksBy50(t *testing.T) {
	requests, restore := mockListStatuses(t, map[string]statuses{}, "")
	defer restore()

	var saved []files.EpisodeStruct
	for id := 1; id <= 120; id++ {
		saved = append(saved, files.EpisodeStruct{EpisodeNumber: 1, AnimeID: id})
	}
	cfg := &files.Config{AnilistUsernames: []string{"accountA"}, DeleteStatuses: []string{"COMPLETED"}}
	fetchListStatuses(cfg, onDiskMediaIDs(saved))

	if len(*requests) != 3 {
		t.Errorf("want ceil(120/50) = 3 requests, got %d", len(*requests))
	}
}

func TestFetchListStatuses_FailedAccountIsAbsent(t *testing.T) {
	_, restore := mockListStatuses(t, map[string]statuses{"accountA": {500: "COMPLETED"}}, "accountB")
	defer restore()

	got := fetchListStatuses(deleteRuleConfig(), onDisk500)

	if _, ok := got["accountB"]; ok {
		t.Fatal("an account whose fetch failed (and has no cached answer) must be absent")
	}
	if deletableMediaIDs(deleteRuleConfig(), got, onDisk500)[500] {
		t.Error("a failed account must veto")
	}
}

func TestFetchListStatuses_NoDeleteStatusesNoRequest(t *testing.T) {
	requests, restore := mockListStatuses(t, nil, "")
	defer restore()

	cfg := &files.Config{AnilistUsernames: []string{"accountA"}}
	if got := fetchListStatuses(cfg, onDisk500); got != nil {
		t.Errorf("want nil without delete statuses, got %v", got)
	}
	if len(*requests) != 0 {
		t.Errorf("want no request without delete statuses, got %d", len(*requests))
	}
}

// reportPassAniList mocks AniList with one releasing anime whose episode 1 already aired, so a
// full pass has exactly one episode to look for.
func reportPassAniList(t *testing.T) {
	t.Helper()
	const body = `{"data": {"Page": {"mediaList": [
		{"id": 1, "status": "CURRENT", "progress": 0, "customLists": {}, "media": {
			"id": 900, "format": "TV", "status": "RELEASING", "episodes": 12,
			"title": {"english": "Report Anime", "romaji": "Report Anime"},
			"synonyms": [], "relations": {"edges": []},
			"airingSchedule": {"nodes": [{"id": 1, "episode": 1, "timeUntilAiring": -100, "airingAt": 1}]}
		}}
	]}}}`
	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	t.Cleanup(restore)
}

// emptyNyaa makes every Nyaa page come back with no rows, so the pass finds no torrent.
func emptyNyaa(t *testing.T) {
	t.Helper()
	restore := nyaa.MockNyaaHttpGet(func(string) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(`<html><body><table class="torrent-list"><tbody></tbody></table></body></html>`)),
			Header:     make(http.Header),
		}, nil
	})
	t.Cleanup(restore)
}

// offListPass runs a pass with two AniList accounts, alice following anime 900 and bob, whose
// list answers only when bobAnswers, following nothing, and anime 901's episode on disk. It returns
// the episodes the pass deleted.
func offListPass(t *testing.T, bobAnswers bool) []files.EpisodeKey {
	t.Helper()
	const aliceList = `{"data": {"Page": {"mediaList": [
		{"id": 1, "status": "CURRENT", "progress": 0, "customLists": {}, "media": {
			"id": 900, "format": "TV", "status": "RELEASING", "episodes": 12,
			"title": {"english": "Alice Anime", "romaji": "Alice Anime"},
			"synonyms": [], "relations": {"edges": []},
			"airingSchedule": {"nodes": [{"id": 1, "episode": 1, "timeUntilAiring": -100, "airingAt": 1}]}
		}}
	]}}}`
	restore := anilist.MockAniListDo(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		list := aliceList
		if strings.Contains(string(body), `"bob"`) {
			if !bobAnswers {
				return nil, fmt.Errorf("bob's list is unreachable")
			}
			list = `{"data": {"Page": {"mediaList": []}}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(list)), Header: make(http.Header)}, nil
	})
	t.Cleanup(restore)
	emptyNyaa(t)
	configs := reportPassConfig(t)
	configs.AnilistUsernames = []string{"alice", "bob"}
	configs.AnimeIDsAreMediaIDs = true
	configs.DeleteWatchedEpisodes = true
	configs.AutoDeleteDownloads = true
	fm := &lifecycleFM{configs: configs, saved: []files.EpisodeStruct{
		{AnimeID: 901, AnimeName: "Bob Anime", EpisodeNumber: 1, EpisodeHash: "dddddddddddddddddddddddddddddddddddddddd"},
	}}

	AnimeVerification(context.Background(), fm, NewState(), nil, torrents.NewFakeBackend(), files.NewLibrarian(files.NewOSFileSystem()))

	return fm.deletedEpisodeKeys
}

// One account's list failing leaves its anime out of the pass: their episodes are missing from it,
// not off the lists, and the off-list cleanup deletes none of them, as the status deletion and the
// alerts already wait for a complete read (decisions/043).
func TestAnimeVerification_FailedAccountDeletesNothingOffTheList(t *testing.T) {
	if deleted := offListPass(t, false); len(deleted) != 0 {
		t.Errorf("a failed account's anime was deleted as off the list: %v", deleted)
	}
}

// With every account read, an anime none of them follows is off the lists, and its episodes go.
func TestAnimeVerification_EveryAccountReadDeletesWhatIsOffTheList(t *testing.T) {
	deleted := offListPass(t, true)
	if len(deleted) != 1 || deleted[0] != (files.EpisodeKey{AnimeID: 901, Episode: 1}) {
		t.Errorf("want anime 901's episode deleted, got %v", deleted)
	}
}

// queueAfterOffListPass runs offListPass as a check against the stored sweeps, with bob's anime
// 901 waiting in the search queue, and returns the media ids the queue holds after it.
func queueAfterOffListPass(t *testing.T, bobAnswers bool) []int {
	t.Helper()
	_, queue := withSweepStores(t)
	if _, err := queue.Update(func(st *files.SearchQueueState) {
		st.Entries = append(st.Entries, files.SearchQueueEntry{
			MediaID: 901, Name: "Bob Anime", JoinedAt: time.Now().Add(-time.Hour),
			Reason: files.SearchReasonMissing, Episodes: []int{2}, Misses: 3,
		})
	}); err != nil {
		t.Fatal(err)
	}
	offListPass(t, bobAnswers)
	st, err := queue.Load()
	if err != nil {
		t.Fatal(err)
	}
	var ids []int
	for _, e := range st.Entries {
		ids = append(ids, e.MediaID)
	}
	return ids
}

// A failed account's anime are missing from the check, not gone: their search queue entries keep
// their place and misses, as their episodes stay (decisions/043).
func TestAnimeVerification_FailedAccountKeepsItsSearchQueue(t *testing.T) {
	if ids := queueAfterOffListPass(t, false); !slices.Contains(ids, 901) {
		t.Errorf("the queue after a check that couldn't read bob's list = %v; want bob's anime 901 kept", ids)
	}
}

// With every account read, an anime none of them follows leaves the search queue.
func TestAnimeVerification_EveryAccountReadDropsWhatIsOffTheListFromTheSearchQueue(t *testing.T) {
	if ids := queueAfterOffListPass(t, true); slices.Contains(ids, 901) {
		t.Errorf("the queue after a complete check = %v; want anime 901, followed by no one, gone", ids)
	}
}

func reportPassConfig(t *testing.T) *files.Config {
	t.Helper()
	base := t.TempDir()
	return &files.Config{
		AnilistUsernames:      []string{"tester"},
		CompletedAnimePath:    base + "/library",
		CheckInterval:         10,
		DownloadStatuses:      []string{"CURRENT"},
		DownloadMediaStatuses: []string{"RELEASING", "FINISHED"},
		MaxEpisodesPerAnime:   12,
		EpisodeRetryLimit:     1,
		MinSeeders:            1,
	}
}

// TestAnimeVerification_PublishesReport: the report is published AFTER the SetLastCheckError(nil)
// at the end of the pass. If the order flips, SetLastCheckError clears what was just published
// and the report never appears — which is the only way this feature can fail silently.
func TestAnimeVerification_PublishesReport(t *testing.T) {
	reportPassAniList(t)
	emptyNyaa(t)

	fm := &lifecycleFM{configs: reportPassConfig(t)}
	state := NewState()

	AnimeVerification(context.Background(), fm, state, nil, torrents.NewFakeBackend(), files.NewLibrarian(files.NewOSFileSystem()))

	report := state.GetLastCheckReport()
	if report.FinishedAt.IsZero() {
		t.Fatal("a complete pass must publish a report with finished_at set")
	}
	if len(report.Problems) == 0 {
		t.Fatalf("want at least one problem, got %+v", report)
	}
	if report.Problems[0].Code != IssueNoTorrentFound {
		t.Errorf("want %q, got %q", IssueNoTorrentFound, report.Problems[0].Code)
	}
}

// TestAnimeVerification_CancelledLeavesNoReport: an interrupted pass leaves no report — it
// was incomplete, and a partial report would say "only this anime had a problem" when the
// others were never even looked at.
func TestAnimeVerification_CancelledLeavesNoReport(t *testing.T) {
	reportPassAniList(t)
	emptyNyaa(t)

	fm := &lifecycleFM{configs: reportPassConfig(t)}
	state := NewState()
	// Seed the PREVIOUS pass's report: without this the test would pass on a freshly created
	// State even if the whole clear were deleted, because a new State is born with a zero
	// report. What has to be locked is that the interrupted pass does NOT leave the old
	// report on the screen.
	state.SetLastCheckReport(CheckReport{
		FinishedAt: time.Now(),
		Problems:   []Issue{{AnimeID: 1, AnimeName: "Previous", Code: IssueNoTorrentFound}},
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	AnimeVerification(ctx, fm, state, nil, torrents.NewFakeBackend(), files.NewLibrarian(files.NewOSFileSystem()))

	report := state.GetLastCheckReport()
	if !report.FinishedAt.IsZero() || len(report.Problems) != 0 || len(report.Limits) != 0 {
		t.Errorf("a cancelled pass must not leave a report, got %+v", report)
	}
}

// blockingFM holds the pass inside LoadSavedEpisodes until it is released, so a second pass
// can be fired with the first proven to be in progress.
type blockingFM struct {
	lifecycleFM
	blocked atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (m *blockingFM) LoadSavedEpisodes() ([]files.EpisodeStruct, error) {
	saved, err := m.lifecycleFM.LoadSavedEpisodes()
	if m.blocked.CompareAndSwap(false, true) {
		close(m.entered)
		<-m.release
	}
	return saved, err
}

func (m *blockingFM) loads() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadedSavedCount
}

// Two simultaneous passes (the loop's + POST /check) used to read episodes.json at the start
// and only write at the end: the second saw the list BEFORE the first's downloads and
// downloaded everything again — that is how an anime already covered by a pack got loose
// torrents of the same episodes, overwriting the pack's records. A concurrent pass is dropped.
func TestAnimeVerification_SkipsWhenAnotherPassIsRunning(t *testing.T) {
	reportPassAniList(t)
	emptyNyaa(t)

	fm := &blockingFM{
		lifecycleFM: lifecycleFM{configs: reportPassConfig(t)},
		entered:     make(chan struct{}),
		release:     make(chan struct{}),
	}
	state := NewState()

	done := make(chan struct{})
	go func() {
		defer close(done)
		AnimeVerification(context.Background(), fm, state, nil, torrents.NewFakeBackend(), files.NewLibrarian(files.NewOSFileSystem()))
	}()

	select {
	case <-fm.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the first pass did not start")
	}
	before := fm.loads()

	AnimeVerification(context.Background(), fm, state, nil, torrents.NewFakeBackend(), files.NewLibrarian(files.NewOSFileSystem()))

	if got := fm.loads(); got != before {
		t.Errorf("the concurrent pass should have been dropped, but it read the saved episodes (%d -> %d)", before, got)
	}

	close(fm.release)
	<-done

	// And the next pass, with the first already finished, runs normally.
	AnimeVerification(context.Background(), fm, state, nil, torrents.NewFakeBackend(), files.NewLibrarian(files.NewOSFileSystem()))
	if got := fm.loads(); got <= before {
		t.Errorf("once the first pass is done, the next one must run (reads: %d -> %d)", before, got)
	}
}

// A first run (no library on record) creates the missing library, as a fresh install or a Docker
// entrypoint's config.json needs, and the check goes on (decisions/276).
func TestAnimeVerification_FirstRunCreatesTheLibrary(t *testing.T) {
	notifications.ResetState()
	t.Cleanup(notifications.ResetState)
	reportPassAniList(t)
	emptyNyaa(t)
	fm := &lifecycleFM{configs: reportPassConfig(t)}
	state := NewState()

	AnimeVerification(context.Background(), fm, state, nil, torrents.NewFakeBackend(), files.NewLibrarian(files.NewOSFileSystem()))

	if err := state.GetLastCheckError(); err != nil {
		t.Fatalf("the first run's check stopped: %v", err)
	}
	if info, err := os.Stat(fm.configs.CompletedAnimePath); err != nil || !info.IsDir() {
		t.Fatalf("the first run's check did not create the library folder: %v", err)
	}
}

// A library folder that is there but isn't the library on record (its marker gone: replaced, or
// recreated by qBittorrent on an unmounted drive's mount point) stops the check like a missing one,
// with its own code and alert, and swaps nothing on its own. Once the user adopts it, the next
// check runs and consumes the swap (decisions/290).
func TestAnimeVerification_LibraryNotOnRecordIsHeldUntilAdopted(t *testing.T) {
	notifications.ResetState()
	t.Cleanup(notifications.ResetState)
	reportPassAniList(t)
	emptyNyaa(t)
	hook, bodies := alertHook(t, "library_missing")
	configs := reportPassConfig(t)
	configs.Notifications = hook.Notifications
	library := configs.CompletedAnimePath
	if err := os.MkdirAll(library, 0o755); err != nil {
		t.Fatal(err)
	}
	fm := &lifecycleFM{configs: configs}
	backend := torrents.NewFakeBackend()
	backend.LibraryRecorded = true
	backend.LibraryHeld = true
	state := NewState()
	check := func() {
		AnimeVerification(context.Background(), fm, state, nil, backend, files.NewLibrarian(files.NewOSFileSystem()))
	}

	check()
	if code := state.GetLastCheckErrorCode(); code != PassErrLibraryNotOnRecord {
		t.Fatalf("pass error code = %q (%v); want %q", code, state.GetLastCheckError(), PassErrLibraryNotOnRecord)
	}
	if got := received(bodies); !strings.HasPrefix(got, "Library folder is gone|"+library+" is not your library") {
		t.Errorf("library_missing = %q; want the folder named as not the library", got)
	}
	if calls := backend.EnsureCalls(); len(calls) != 0 || fm.passRan() {
		t.Fatalf("the check went on with a held library: Ensure %v, pass ran %v", calls, fm.passRan())
	}
	if backend.RootSwapped {
		t.Fatal("a held library was swapped on its own")
	}

	if err := AdoptLibrary(configs, backend); err != nil {
		t.Fatalf("AdoptLibrary: %v", err)
	}
	check()
	if err := state.GetLastCheckError(); err != nil {
		t.Fatalf("the check stopped after the adoption: %v", err)
	}
	if !fm.passRan() || backend.RootSwapped {
		t.Fatalf("after the adoption: pass ran %v, swap still pending %v; want the check to run and consume it", fm.passRan(), backend.RootSwapped)
	}
}

// A library on record that is missing (its drive unmounted) stops the check before it connects,
// reads the records or downloads: nothing is created under the mount point and nothing is cleared.
// The user is told once, not on every check; the library back in place lets the check run with no
// swap, and losing it again tells the user again (decisions/276).
func TestAnimeVerification_MissingLibraryOnRecordStopsTheCheck(t *testing.T) {
	notifications.ResetState()
	t.Cleanup(notifications.ResetState)
	reportPassAniList(t)
	emptyNyaa(t)
	hook, bodies := alertHook(t, "library_missing")
	configs := reportPassConfig(t)
	configs.Notifications = hook.Notifications
	library := configs.CompletedAnimePath
	fm := &lifecycleFM{configs: configs, saved: []files.EpisodeStruct{{
		AnimeID: 900, AnimeName: "Report Anime", EpisodeNumber: 1,
		EpisodeHash: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", LibraryPaths: []string{filepath.Join(library, "Report Anime", "ep1.mkv")},
	}}}
	backend := torrents.NewFakeBackend()
	backend.LibraryRecorded = true
	state := NewState()
	check := func() {
		AnimeVerification(context.Background(), fm, state, nil, backend, files.NewLibrarian(files.NewOSFileSystem()))
	}

	check()
	err := state.GetLastCheckError()
	if code := state.GetLastCheckErrorCode(); code != PassErrLibraryUnwritable {
		t.Fatalf("pass error code = %q (%v); want %q", code, err, PassErrLibraryUnwritable)
	}
	for _, want := range []string{"is missing", "is its drive mounted?", "create the folder, then use Use as new library"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the pass error %q does not say %q", err, want)
		}
	}
	if got := received(bodies); !strings.HasPrefix(got, "Library folder is gone|"+library+" is missing: is its drive mounted?") {
		t.Errorf("library_missing = %q; want the missing library named and the drive asked about", got)
	}

	check()
	noneReceived(t, bodies)
	if _, err := os.Stat(library); !os.IsNotExist(err) {
		t.Fatalf("the check created the library on record: %v", err)
	}
	if calls := backend.EnsureCalls(); len(calls) != 0 {
		t.Fatalf("the check connected to qBittorrent with the library missing: %v", calls)
	}
	if fm.passRan() {
		t.Fatal("the check read the records with the library missing: a swap clears them, a search downloads")
	}

	if err := os.MkdirAll(library, 0o755); err != nil {
		t.Fatal(err)
	}
	check()
	if err := state.GetLastCheckError(); err != nil {
		t.Fatalf("the check stopped with the library back: %v", err)
	}
	if !fm.passRan() {
		t.Fatal("the check did not run with the library back")
	}
	noneReceived(t, bodies)

	if err := os.RemoveAll(library); err != nil {
		t.Fatal(err)
	}
	check()
	if got := received(bodies); !strings.HasPrefix(got, "Library folder is gone|") {
		t.Errorf("the library lost again was not told again, got %q", got)
	}
}
