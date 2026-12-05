package daemon

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

type listed struct {
	id   int64
	name string
	at   time.Time
}

// listingHTML is a Nyaa listing page of rows, cell for cell.
func listingHTML(rows []listed) string {
	var b strings.Builder
	b.WriteString(`<table class="torrent-list"><tbody>`)
	for _, r := range rows {
		fmt.Fprintf(&b, `<tr class="default"><td></td><td colspan="2"><a href="/view/%d">%s</a></td>`+
			`<td><a href="/download/%d.torrent">t</a><a href="%s">m</a></td><td>1.4 GiB</td>`+
			`<td data-timestamp="%d">x</td><td>40</td><td>2</td><td>9</td></tr>`,
			r.id, r.name, r.id, fakeMagnet(int(r.id)), r.at.Unix())
	}
	b.WriteString(`</tbody></table>`)
	return b.String()
}

// withSweepStores points the package's sweep and search queue stores at a temp folder.
func withSweepStores(t *testing.T) (*files.SweepStore, *files.SearchQueueStore) {
	t.Helper()
	dir := t.TempDir()
	sw := files.NewSweepStore(filepath.Join(dir, files.SweepsDirName))
	sq := files.NewSearchQueueStore(filepath.Join(dir, files.SearchQueueFileName))
	SetSweepStore(sw)
	SetSearchQueueStore(sq)
	t.Cleanup(func() { SetSweepStore(nil); SetSearchQueueStore(nil) })
	t.Cleanup(nyaa.SetRequestDelay(0))
	return sw, sq
}

// serveCategories answers each category's listing page 1 with its rows (and an empty page 2);
// a category in failing answers 503.
func serveCategories(t *testing.T, byCode map[string][]listed, failing ...string) *[]string {
	t.Helper()
	var asked []string
	restore := nyaa.MockNyaaHttpGet(func(u string) (*http.Response, error) {
		q, _ := url.Parse(u)
		code := q.Query().Get("c")
		asked = append(asked, u)
		if slices.Contains(failing, code) {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		var rows []listed
		if q.Query().Get("p") == "" {
			rows = byCode[code]
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(listingHTML(rows)))}, nil
	})
	t.Cleanup(restore)
	return &asked
}

// sweepConfig searches English, then raw; a "raws" download queue searches raw first. The sweep
// reads each one's first category: English and raw (decisions/190).
func sweepConfig(t *testing.T) *files.Config {
	t.Helper()
	store := files.NewQueueStore(filepath.Join(t.TempDir(), files.QueuesFileName))
	raw := nyaa.Sections{Categories: []string{nyaa.CategoryRaw}}
	if _, err := store.Update(func(l []files.DownloadQueue) ([]files.DownloadQueue, error) {
		return append(l, files.DownloadQueue{ID: "raws", Name: "Raws", NyaaSections: &raw}), nil
	}); err != nil {
		t.Fatal(err)
	}
	prev := queueStore.Load()
	SetQueueStore(store)
	t.Cleanup(func() { queueStore.Store(prev) })
	c := files.DefaultConfig()
	c.NyaaSections = nyaa.Sections{Categories: []string{nyaa.CategoryEnglish, nyaa.CategoryNonEnglish}}
	return c
}

// Only each setting's first category is read: the later ones of a fallback are never judged
// offline.
func TestSweepCategoriesAreTheFirstOfEachSetting(t *testing.T) {
	c := sweepConfig(t)
	if got := sweepCategories(c, loadQueues()); !slices.Equal(got, []string{nyaa.CategoryEnglish, nyaa.CategoryRaw}) {
		t.Fatalf("categories %v", got)
	}
}

// A sweep reads each category back to the newest upload the last one read. A category it can't
// read keeps its point for the next sweep, and the others are stored.
func TestRunSweepReadsSinceTheLastOne(t *testing.T) {
	store, _ := withSweepStores(t)
	now := time.Now()
	serveCategories(t, map[string][]listed{
		"1_2": {{12, "a", now}, {11, "b", now}},
		"1_4": {{30, "raw", now}},
	})
	if _, err := RunSweep(sweepConfig(t), now); err != nil {
		t.Fatal(err)
	}
	last, _ := store.Last()
	if len(last.Rows) != 3 || last.Newest[nyaa.CategoryEnglish] != 12 || last.Newest[nyaa.CategoryRaw] != 30 {
		t.Fatalf("first sweep: %+v", last)
	}

	serveCategories(t, map[string][]listed{"1_2": {{14, "c", now}, {13, "d", now}, {12, "a", now}}}, "1_4")
	run, err := RunSweep(sweepConfig(t), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Rows) != 2 || run.Newest[nyaa.CategoryEnglish] != 14 || run.Newest[nyaa.CategoryRaw] != 30 || run.Errors[nyaa.CategoryRaw] == "" {
		t.Fatalf("second sweep: rows %d, newest %v, errors %v", len(run.Rows), run.Newest, run.Errors)
	}
}

// When no category can be read nothing is stored: the checks keep matching the last good sweep.
func TestRunSweepStoresNothingWhenNyaaIsDown(t *testing.T) {
	store, _ := withSweepStores(t)
	serveCategories(t, nil, "1_2", "1_4")
	if _, err := RunSweep(sweepConfig(t), time.Now()); err == nil {
		t.Fatal("want an error")
	}
	if last, _ := store.Last(); last != nil {
		t.Fatalf("stored %+v", last)
	}
}

func TestSweepDue(t *testing.T) {
	loc := time.Local
	now := time.Date(2026, 11, 29, 9, 0, 0, 0, loc)
	cases := []struct {
		hour int
		last *files.SweepRun
		want bool
	}{
		{0, nil, true},
		{0, &files.SweepRun{ReadAt: time.Date(2026, 11, 29, 0, 1, 0, 0, loc)}, false},
		{0, &files.SweepRun{ReadAt: time.Date(2026, 11, 28, 23, 0, 0, 0, loc)}, true},
		// The sweep hour is still ahead today: yesterday's sweep is the one that counts.
		{18, &files.SweepRun{ReadAt: time.Date(2026, 11, 28, 18, 5, 0, 0, loc)}, false},
		{18, &files.SweepRun{ReadAt: time.Date(2026, 11, 28, 17, 0, 0, 0, loc)}, true},
	}
	for _, c := range cases {
		if got := sweepDue(c.hour, c.last, now); got != c.want {
			t.Errorf("hour %d, last %v: got %v", c.hour, c.last, got)
		}
	}
	if next := nextScheduledSweep(0, now); !next.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, loc)) {
		t.Errorf("next sweep %v", next)
	}
}

func airingAnime(id int, title string, aired ...time.Time) anilist.MediaList {
	nodes := make([]anilist.AiringNode, len(aired))
	for i, at := range aired {
		nodes[i] = anilist.AiringNode{ID: id*100 + i, Episode: i + 1, TimeUntilAiring: -1, AiringAt: at.Unix()}
	}
	return anilist.MediaList{Id: id, Status: anilist.MediaListStatusCurrent, Media: anilist.Media{
		Id: id, Status: anilist.MediaStatusReleasing, Format: anilist.MediaFormatTV,
		Title: anilist.Title{Romaji: &title}, AiringSchedule: anilist.AiringSchedule{Nodes: nodes},
	}}
}

// The check matches the stored sweep without a request to Nyaa, and downloads what it finds.
func TestCheckMatchesTheSweepOffline(t *testing.T) {
	_, _ = withSweepStores(t)
	now := time.Now()
	serveCategories(t, map[string][]listed{"1_2": {
		{21, "[SubsPlease] Sousou no Frieren - 02 (1080p) [AAAA].mkv", now.Add(-2 * time.Hour)},
		{20, "[SubsPlease] Other Show - 02 (1080p) [BBBB].mkv", now.Add(-2 * time.Hour)},
	}})
	configs := files.DefaultConfig()
	if _, err := RunSweep(configs, now); err != nil {
		t.Fatal(err)
	}
	asked := serveCategories(t, nil)

	anime := airingAnime(500, "Sousou no Frieren", now.Add(-50*time.Hour), now.Add(-26*time.Hour))
	rows := newCheckRows(configs, []anilist.MediaList{anime}, nil, now)
	rows.known = map[int]bool{500: true}
	searcher := rows.offlineSearcher(configs, anime, files.DownloadQueue{ID: files.DefaultQueueID}, nil)
	result := processAnimeEpisodes(configs, torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})

	if len(*asked) != 0 {
		t.Fatalf("the check went online: %v", *asked)
	}
	if len(result.newEpisodes) != 1 || result.newEpisodes[0].EpisodeNumber != 2 {
		t.Fatalf("want episode 2 from the sweep, got %+v", result.newEpisodes)
	}
	if !slices.Equal(result.missing, []int{1}) {
		t.Fatalf("want episode 1 missing, got %v", result.missing)
	}
}

// "Wait N hours": an airing episode's releases are held back while the rows were read less than N
// hours after it aired, and all of them count once a later read is (decisions/192).
func TestAiringWaitHoldsTheEpisodeUntilALateEnoughRead(t *testing.T) {
	aired := time.Now().Add(-30 * time.Hour)
	anime := airingAnime(501, "Show", aired)
	ep := 1
	first := nyaa.TorrentResult{Name: "first wave", Episode: &ep}
	rows := []nyaa.TorrentResult{first}
	soon := withAiringWait(searcherFor(nil, rows, rows, nil), anime, 6*time.Hour, aired.Add(2*time.Hour))
	if got := soon.searchAnime(anime.Media, []int{1}); len(got) != 0 {
		t.Fatalf("read 2 h after airing kept %v", got)
	}
	if got := soon.searchSingleEpisode(anime.Media.AiringSchedule.Nodes[0], anime.Media, 1); len(got) != 0 {
		t.Fatalf("episode search read 2 h after airing kept %v", got)
	}
	later := withAiringWait(searcherFor(nil, rows, rows, nil), anime, 6*time.Hour, aired.Add(26*time.Hour))
	if got := later.searchAnime(anime.Media, []int{1}); len(got) != 1 {
		t.Fatalf("a read 26 h after airing must count the first wave, got %v", got)
	}
}

// With "wait", the first-wave release a sweep read too soon is picked from that older sweep once a
// later sweep is read long enough after airing, even past the one-day rematch window.
func TestAiringWaitPicksTheFirstWaveFromAnEarlierSweep(t *testing.T) {
	store, _ := withSweepStores(t)
	now := time.Now()
	aired := now.Add(-31 * time.Hour)
	first := nyaa.Row{ID: 1, Name: "[SubsPlease] Sousou no Frieren - 01 (1080p) [AAAA].mkv", Magnet: fakeMagnet(1), Seeders: "90", Category: nyaa.CategoryEnglish, Date: aired.Add(time.Hour)}
	if err := store.Save(files.SweepRun{ReadAt: aired.Add(4 * time.Hour), Rows: []nyaa.Row{first}}, 30); err != nil {
		t.Fatal(err)
	}
	configs := files.DefaultConfig()
	configs.AiringPick = files.AiringPickWait
	anime := airingAnime(700, "Sousou no Frieren", aired)
	def := files.DownloadQueue{ID: files.DefaultQueueID}
	check := func() int {
		rows := newCheckRows(configs, []anilist.MediaList{anime}, nil, now)
		rows.known = map[int]bool{700: true}
		res := processAnimeEpisodes(configs, torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, rows.offlineSearcher(configs, anime, def, nil), nil, shokoOwned{})
		return len(res.newEpisodes)
	}
	if n := check(); n != 0 {
		t.Fatalf("only a read 4 h after airing: %d downloaded", n)
	}
	if err := store.Save(files.SweepRun{ReadAt: aired.Add(28 * time.Hour)}, 30); err != nil {
		t.Fatal(err)
	}
	if n := check(); n != 1 {
		t.Fatalf("after a read 28 h after airing the first wave must be picked, got %d", n)
	}
}

// An episode joins the queue search_queue_after_hours after it aired, an old one with no airing
// date at once, a new anime at once; an anime with nothing missing leaves, and so does one the
// check no longer tracks.
func TestObserveQueueJoiningRules(t *testing.T) {
	_, sq := withSweepStores(t)
	now := time.Now()
	configs := files.DefaultConfig()
	fresh := airingAnime(1, "Fresh", now.Add(-2*time.Hour))
	dayOld := airingAnime(2, "Day Old", now.Add(-25*time.Hour))
	undated := airingAnime(3, "Undated", time.Unix(0, 0))
	undated.Media.AiringSchedule.Nodes[0].AiringAt = 0
	newOne := airingAnime(4, "New", now.Add(-time.Hour))

	observeQueue(configs, []queueObservation{
		{anime: fresh, missing: []int{1}},
		{anime: dayOld, missing: []int{1}},
		{anime: undated, missing: []int{1}},
		{anime: newOne, missing: []int{1}, isNew: true},
	}, true, now)
	st, _ := sq.Load()
	var ids []int
	for _, e := range st.Entries {
		ids = append(ids, e.MediaID)
	}
	if !slices.Equal(ids, []int{2, 3, 4}) || !slices.Equal(st.Known, []int{1, 2, 3, 4}) {
		t.Fatalf("queued %v, known %v", ids, st.Known)
	}

	// Day Old's episode came from the sweep; Undated left the lists.
	observeQueue(configs, []queueObservation{{anime: dayOld}, {anime: newOne, missing: []int{1}}}, true, now)
	st, _ = sq.Load()
	// New's episode aired an hour ago, but a new anime keeps its place until its first search.
	if len(st.Entries) != 1 || st.Entries[0].MediaID != 4 || st.Entries[0].Reason != files.SearchReasonNew {
		t.Fatalf("entries %+v", st.Entries)
	}
}

// The budget spreads evenly over the open hours, a spent budget waits for the next period, and a
// slot outside the windows moves to the next opening.
func TestNextSearchSlot(t *testing.T) {
	loc := time.Local
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, loc)
	configs := files.DefaultConfig()
	if got := searchSpacing(configs, now); got != 432*time.Second {
		t.Fatalf("200 a day: spacing %v", got)
	}
	st := files.SearchQueueState{LastSearchAt: now.Add(-time.Minute), PeriodStart: files.PeriodStart(files.SearchPeriodDay, now), Used: 3}
	if got := nextSearchSlot(configs, st, now); !got.Equal(now.Add(-time.Minute + 432*time.Second)) {
		t.Fatalf("spacing slot %v", got)
	}
	st.Used = 200
	if got := nextSearchSlot(configs, st, now); !got.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, loc)) {
		t.Fatalf("spent budget slot %v", got)
	}
	configs.SearchQueueWindows = []files.SearchWindow{{From: "20:00", To: "02:00"}}
	st.Used = 0
	if got := nextSearchSlot(configs, st, now); !got.Equal(time.Date(2026, 11, 29, 20, 0, 0, 0, loc)) {
		t.Fatalf("window slot %v", got)
	}
	// Six open hours a day: 200 searches in them, one every 108 s.
	if got := searchSpacing(configs, now); got != 108*time.Second {
		t.Fatalf("windowed spacing %v", got)
	}
}

func TestQueueMissWait(t *testing.T) {
	want := []time.Duration{time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour, 16 * time.Hour, 24 * time.Hour, 24 * time.Hour}
	for i, w := range want {
		if got := queueMissWait(i + 1); got != w {
			t.Errorf("miss %d: %v, want %v", i+1, got, w)
		}
	}
}

// With the right-away download on, an airing anime's check reads Nyaa's RSS feed and matches it
// with the sweep; with it off, or for a finished anime, no feed is read (decisions/193).
func TestRightAwayReadsTheFeedForAiringAnime(t *testing.T) {
	_, _ = withSweepStores(t)
	now := time.Now()
	var feeds int
	restore := nyaa.MockNyaaHttpGet(func(u string) (*http.Response, error) {
		feeds++
		body := `<rss xmlns:nyaa="https://nyaa.si/xmlns/nyaa"><channel><item>
<title>[SubsPlease] Sousou no Frieren - 01 (1080p) [AAAA].mkv</title><guid>https://nyaa.si/view/77</guid>
<pubDate>` + now.UTC().Format(time.RFC1123Z) + `</pubDate><nyaa:seeders>90</nyaa:seeders>
<nyaa:infoHash>` + strings.Repeat("a", 40) + `</nyaa:infoHash><nyaa:size>1.4 GiB</nyaa:size></item></channel></rss>`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	defer restore()
	configs := files.DefaultConfig()
	anime := airingAnime(600, "Sousou no Frieren", now.Add(-time.Hour))
	def := files.DownloadQueue{ID: files.DefaultQueueID}

	if rows := newCheckRows(configs, []anilist.MediaList{anime}, nil, now); feeds != 0 || len(rows.feeds) != 0 {
		t.Fatalf("right-away off read %d feeds", feeds)
	}
	configs.RightAwayAiring = true
	rows := newCheckRows(configs, []anilist.MediaList{anime}, nil, now)
	rows.known = map[int]bool{600: true}
	if feeds != 1 {
		t.Fatalf("want one feed request, got %d", feeds)
	}
	result := processAnimeEpisodes(configs, torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, rows.offlineSearcher(configs, anime, def, nil), nil, shokoOwned{})
	if len(result.newEpisodes) != 1 {
		t.Fatalf("want episode 1 from the feed, got %+v", result.newEpisodes)
	}
	// A queue that turns it off for its anime reads no feed.
	off := false
	queues := []files.DownloadQueue{def, {ID: "q", Animes: []int{600}, RightAway: &off}}
	feeds = 0
	newCheckRows(configs, []anilist.MediaList{anime}, queues, now)
	if feeds != 0 {
		t.Fatalf("a queue with right-away off read %d feeds", feeds)
	}
}

// The worker searches the first download queue's anime first, oldest first within a queue
// (decisions/164), and skips one still waiting out its misses.
func TestDueEntryFollowsTheDownloadQueues(t *testing.T) {
	now := time.Now()
	RememberCheckedAnimes([]anilist.MediaList{airingAnime(1, "a"), airingAnime(2, "b"), airingAnime(3, "c")})
	queues := []files.DownloadQueue{{ID: "first", Animes: []int{3}}, {ID: files.DefaultQueueID}}
	st := files.SearchQueueState{Entries: []files.SearchQueueEntry{
		{MediaID: 1, JoinedAt: now.Add(-3 * time.Hour)},
		{MediaID: 2, JoinedAt: now.Add(-2 * time.Hour)},
		{MediaID: 3, JoinedAt: now.Add(-time.Hour)},
	}}
	if e, _ := dueEntry(st, queues, now); e == nil || e.MediaID != 3 {
		t.Fatalf("want the first queue's anime, got %+v", e)
	}
	st.Entries[2].RetryAt = now.Add(time.Hour)
	if e, _ := dueEntry(st, queues, now); e == nil || e.MediaID != 1 {
		t.Fatalf("want the oldest of the default queue, got %+v", e)
	}
}

// Offline only the first category is judged: a raw in the day's sweep must not beat an English
// release the sweep doesn't hold (decisions/190).
func TestOfflineSearchJudgesOnlyTheFirstCategory(t *testing.T) {
	now := time.Now()
	o := nyaa.NewOffline([]nyaa.Row{{ID: 1, Name: "[Raws] Sousou no Frieren - 02 (1080p)", Magnet: fakeMagnet(1), Seeders: "40", Category: nyaa.CategoryRaw, Date: now}})
	fb := categoryFallback{sections: nyaa.Sections{Categories: []string{nyaa.CategoryEnglish, nyaa.CategoryRaw}}, offline: o}
	title := "Sousou no Frieren"
	if got := searchNyaaForAnime(fb, anilist.Title{Romaji: &title}, matchNames{}, []int{2}); len(got) != 0 {
		t.Fatalf("offline took a raw: %v", got)
	}
	fb.sections = nyaa.Sections{Categories: []string{nyaa.CategoryRaw}}
	if got := searchNyaaForAnime(fb, anilist.Title{Romaji: &title}, matchNames{}, []int{2}); len(got) != 1 {
		t.Fatalf("a raw-only queue found %v", got)
	}
}

// A search that couldn't run costs no budget and waits; a search that ran counts, keeps only the
// episodes that are the queue's, and finding one of them resets the backoff (decisions/191).
func TestApplySearchResult(t *testing.T) {
	now := time.Now()
	configs := files.DefaultConfig()
	anime := airingAnime(9, "Show", now.Add(-100*time.Hour), now.Add(-90*time.Hour), now.Add(-2*time.Hour))
	entry := func() files.SearchQueueState {
		return files.SearchQueueState{Entries: []files.SearchQueueEntry{{MediaID: 9, Episodes: []int{1, 2}, Misses: 3}}}
	}

	st := entry()
	applySearchResult(&st, configs, 9, anime, nil, errors.New("qbittorrent down"), now)
	if st.Used != 0 || !st.LastSearchAt.IsZero() || !st.Entries[0].RetryAt.Equal(now.Add(queueErrorWait)) || st.Entries[0].Misses != 3 {
		t.Fatalf("failed search: %+v", st)
	}

	st = entry()
	applySearchResult(&st, configs, 9, anime, []int{2, 3}, nil, now)
	e := st.Entries[0]
	if st.Used != 1 || !slices.Equal(e.Episodes, []int{2}) || e.Misses != 1 || !e.RetryAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("found episode 1: %+v", st)
	}

	st = entry()
	applySearchResult(&st, configs, 9, anime, []int{1, 2}, nil, now)
	if st.Entries[0].Misses != 4 {
		t.Fatalf("found nothing: misses %d", st.Entries[0].Misses)
	}

	// Episode 3 aired 2 h ago: it is the next sweep's, not the queue's.
	st = entry()
	applySearchResult(&st, configs, 9, anime, []int{3}, nil, now)
	if len(st.Entries) != 0 {
		t.Fatalf("want the entry gone, got %+v", st.Entries)
	}
}

// A check refused while a queued search holds the lock is remembered, so the search kicks it when
// it lets go (decisions/067).
func TestCheckRefusedDuringAQueuedSearchIsRemembered(t *testing.T) {
	verificationMu.Lock()
	queueSearchHolding.Store(true)
	t.Cleanup(func() { queueSearchHolding.Store(false); checkRefusedDuringSearch.Store(false) })
	AnimeVerification(t.Context(), nil, NewState(), nil, nil, nil)
	verificationMu.Unlock()
	if !checkRefusedDuringSearch.Load() {
		t.Fatal("the refused check was not remembered")
	}

	// Refused because another check runs: the running check kicks one more when it ends, so an
	// anime added meanwhile gets its local look at once (decisions/067, decisions/194).
	checkRefusedDuringSearch.Store(false)
	queueSearchHolding.Store(false)
	t.Cleanup(func() { checkRefusedDuringCheck.Store(false) })
	select {
	case <-checkKick:
	default:
	}
	verificationMu.Lock()
	AnimeVerification(t.Context(), nil, NewState(), nil, nil, nil)
	AnimeVerification(t.Context(), nil, NewState(), nil, nil, nil)
	if checkRefusedDuringSearch.Load() || !checkRefusedDuringCheck.Load() {
		t.Fatal("a check refused by another check must be remembered as the check's, not the search's")
	}
	releaseVerification()
	select {
	case <-checkKick:
	default:
		t.Fatal("the running check must kick one more check when it lets go")
	}
	select {
	case <-checkKick:
		t.Fatal("two refusals kick one check, not two")
	default:
	}
}

// A new airing anime with right-away on gets the feed on its first check too.
func TestNewRightAwayAnimeGetsTheFeed(t *testing.T) {
	_, _ = withSweepStores(t)
	now := time.Now()
	configs := files.DefaultConfig()
	configs.RightAwayAiring = true
	anime := airingAnime(800, "Show", now.Add(-time.Hour))
	rows := &checkRows{now: now, known: map[int]bool{}, feeds: map[string][]nyaa.Row{nyaa.CategoryEnglish: {{ID: 5, Name: "[A] Show - 01 (1080p)", Category: nyaa.CategoryEnglish}}}}
	got := rows.offlineFor(configs, anime, files.DownloadQueue{ID: files.DefaultQueueID})
	o, read := got.offline, got.read
	if o.Len() != 1 || !read.Equal(now) {
		t.Fatalf("new right-away anime: %d rows, read %v", o.Len(), read)
	}
}

// A new anime's local look (decisions/194) takes only the episodes that aired inside the window the
// stored sweeps cover: an older episode's good releases were uploaded before it, so the store only
// has its late re-uploads. Added on 2026-11-30, 207329's October episodes took Doomdos' 2160p
// re-uploads (7 seeders) and never reached the online search, while Judas' 300-seeder releases sat
// outside the store. The old episode is left missing, for the search queue.
func TestNewAnimeLocalLookLeavesEpisodesOlderThanTheStore(t *testing.T) {
	store, _ := withSweepStores(t)
	now := time.Now()
	anime := airingAnime(207329, "Tsuihou sareta Cheat Fuyo Majutsushi", now.Add(-40*24*time.Hour), now.Add(-5*24*time.Hour))
	reupload := nyaa.Row{ID: 2, Name: "[Doomdos] Tsuihou sareta Cheat Fuyo Majutsushi - S01E01 [2160p IQ WEB-DL]", Magnet: fakeMagnet(2), Seeders: "7", Category: nyaa.CategoryEnglish, Date: now.Add(-3 * 24 * time.Hour)}
	recent := nyaa.Row{ID: 1, Name: "[Judas] Tsuihou sareta Cheat Fuyo Majutsushi - S01E02 [1080p][HEVC x265 10bit]", Magnet: fakeMagnet(1), Seeders: "300", Category: nyaa.CategoryEnglish, Date: now.Add(-5*24*time.Hour + time.Hour)}
	// A catch-up reads a month back: the store's oldest upload is the start of its window.
	oldest := nyaa.Row{ID: 0, Name: "[Group] Another Show - 03 [1080p]", Magnet: fakeMagnet(3), Seeders: "50", Category: nyaa.CategoryEnglish, Date: now.Add(-30 * 24 * time.Hour)}
	if err := store.Save(files.SweepRun{ReadAt: now.Add(-time.Hour), Rows: []nyaa.Row{reupload, recent, oldest}}, 30); err != nil {
		t.Fatal(err)
	}
	configs := files.DefaultConfig()
	rows := newCheckRows(configs, []anilist.MediaList{anime}, nil, now)
	rows.known = map[int]bool{}
	searcher := rows.offlineSearcher(configs, anime, files.DownloadQueue{ID: files.DefaultQueueID}, nil)
	res := processAnimeEpisodes(configs, torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})
	if len(res.newEpisodes) != 1 || res.newEpisodes[0].EpisodeNumber != 2 {
		t.Fatalf("want only episode 2 from the store, got %+v", res.newEpisodes)
	}
	if !slices.Contains(res.missing, 1) {
		t.Fatalf("episode 1 aired before the store: it must stay missing for the search queue, missing=%v", res.missing)
	}
}

// Before the first sweep the store is empty, but a new right-away anime still takes its newest
// episode from the RSS feed: the window is the rows it judges, the feed's included (decisions/193,
// decisions/194). An older episode stays missing for the search queue.
func TestNewRightAwayAnimeTakesTheFeedBeforeTheFirstSweep(t *testing.T) {
	_, _ = withSweepStores(t)
	now := time.Now()
	configs := files.DefaultConfig()
	configs.RightAwayAiring = true
	anime := airingAnime(801, "Show", now.Add(-8*24*time.Hour), now.Add(-2*time.Hour))
	feed := []nyaa.Row{
		{ID: 9, Name: "[SubsPlease] Show - 02 (1080p) [AAAA].mkv", Magnet: fakeMagnet(9), Seeders: "200", Category: nyaa.CategoryEnglish, Date: now.Add(-time.Hour)},
		// The feed's 75 newest uploads span about 6 hours (measured 2026-11-29).
		{ID: 8, Name: "[Other] Another - 05 (1080p) [BBBB].mkv", Magnet: fakeMagnet(8), Seeders: "50", Category: nyaa.CategoryEnglish, Date: now.Add(-6 * time.Hour)},
	}
	rows := &checkRows{now: now, known: map[int]bool{}, feeds: map[string][]nyaa.Row{nyaa.CategoryEnglish: feed}}
	searcher := rows.offlineSearcher(configs, anime, files.DownloadQueue{ID: files.DefaultQueueID}, nil)
	res := processAnimeEpisodes(configs, torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})
	if len(res.newEpisodes) != 1 || res.newEpisodes[0].EpisodeNumber != 2 {
		t.Fatalf("want episode 2 from the feed, got %+v", res.newEpisodes)
	}
	if !slices.Contains(res.missing, 1) {
		t.Fatalf("episode 1 is older than the feed: it must stay missing, missing=%v", res.missing)
	}
}

// The window holds until the new anime's first online search, not only on its first check: a later
// day's sweep can bring a late re-upload of an old episode too.
func TestNewAnimeWaitingForItsFirstSearchKeepsTheWindow(t *testing.T) {
	store, _ := withSweepStores(t)
	now := time.Now()
	anime := airingAnime(207330, "Tsuihou sareta Cheat Fuyo Majutsushi", now.Add(-40*24*time.Hour))
	oldest := nyaa.Row{ID: 1, Name: "[Group] Another Show - 03 [1080p]", Magnet: fakeMagnet(1), Seeders: "50", Category: nyaa.CategoryEnglish, Date: now.Add(-30 * 24 * time.Hour)}
	if err := store.Save(files.SweepRun{ReadAt: now.Add(-25 * time.Hour), Rows: []nyaa.Row{oldest}}, 30); err != nil {
		t.Fatal(err)
	}
	reupload := nyaa.Row{ID: 2, Name: "[Doomdos] Tsuihou sareta Cheat Fuyo Majutsushi - S01E01 [2160p IQ WEB-DL]", Magnet: fakeMagnet(2), Seeders: "7", Category: nyaa.CategoryEnglish, Date: now.Add(-2 * time.Hour)}
	if err := store.Save(files.SweepRun{ReadAt: now.Add(-time.Hour), Rows: []nyaa.Row{reupload}}, 30); err != nil {
		t.Fatal(err)
	}
	configs := files.DefaultConfig()
	rows := newCheckRows(configs, []anilist.MediaList{anime}, nil, now)
	rows.known = map[int]bool{207330: true}
	check := func() int {
		searcher := rows.offlineSearcher(configs, anime, files.DownloadQueue{ID: files.DefaultQueueID}, nil)
		return len(processAnimeEpisodes(configs, torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{}).newEpisodes)
	}
	rows.awaitingFirst = map[int]bool{207330: true}
	if n := check(); n != 0 {
		t.Fatalf("waiting for its first search, the old episode's re-upload was taken: %d", n)
	}
	rows.awaitingFirst = map[int]bool{}
	if n := check(); n != 1 {
		t.Fatalf("after its first search the day's sweep counts as for any anime, got %d", n)
	}
}
