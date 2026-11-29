package daemon

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"AutoAnimeDownloader/src/internal/anilist"
	"AutoAnimeDownloader/src/internal/files"
	"AutoAnimeDownloader/src/internal/nyaa"
	"AutoAnimeDownloader/src/internal/torrents"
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
	searcher := rows.offlineSearcher(configs, anime, files.DownloadQueue{ID: files.DefaultQueueID}, nil, now)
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

// "Wait N hours": a release read less than N hours after its episode aired isn't picked; one read
// later is (decisions/192).
func TestAiringWaitDropsRowsReadTooSoon(t *testing.T) {
	aired := time.Now().Add(-10 * time.Hour)
	anime := airingAnime(501, "Show", aired)
	ep := 1
	early := nyaa.TorrentResult{Name: "early", Episode: &ep, ReadAt: aired.Add(2 * time.Hour)}
	late := nyaa.TorrentResult{Name: "late", Episode: &ep, ReadAt: aired.Add(7 * time.Hour)}
	s := withAiringWait(searcherFor(nil, []nyaa.TorrentResult{early, late}, []nyaa.TorrentResult{early, late}, nil), anime, 6*time.Hour, time.Now())
	if got := s.searchAnime(anime.Media.Title, nil, []int{1}); len(got) != 1 || got[0].Name != "late" {
		t.Fatalf("anime search kept %v", got)
	}
	if got := s.searchSingleEpisode(anime.Media.AiringSchedule.Nodes[0], anime.Media, 1); len(got) != 1 || got[0].Name != "late" {
		t.Fatalf("episode search kept %v", got)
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
	result := processAnimeEpisodes(configs, torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, rows.offlineSearcher(configs, anime, def, nil, now), nil, shokoOwned{})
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
	rememberAnimes([]anilist.MediaList{airingAnime(1, "a"), airingAnime(2, "b"), airingAnime(3, "c")})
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
