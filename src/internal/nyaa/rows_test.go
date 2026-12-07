package nyaa

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// listingPage renders rows the way Nyaa's listing does, cell for cell.
func listingPage(rows []Row) string {
	var b strings.Builder
	b.WriteString(`<table class="torrent-list"><tbody>`)
	for _, r := range rows {
		class := "default"
		if r.Trusted {
			class = "success"
		}
		fmt.Fprintf(&b, `<tr class="%s"><td><a href="/?c=1_2">cat</a></td>`+
			`<td colspan="2"><a href="/view/%d" title="%s">%s</a></td>`+
			`<td class="text-center"><a href="/download/%d.torrent">t</a><a href="%s">m</a></td>`+
			`<td class="text-center">1.4 GiB</td><td class="text-center" data-timestamp="%d">x</td>`+
			`<td class="text-center">%s</td><td class="text-center">2</td><td>9</td></tr>`,
			class, r.ID, r.Name, r.Name, r.ID, r.Magnet, r.Date.Unix(), r.Seeders)
	}
	b.WriteString(`</tbody></table>`)
	return b.String()
}

func row(id int64, name string, at time.Time) Row {
	return Row{ID: id, Name: name, Magnet: fmt.Sprintf("magnet:?xt=urn:btih:%040d", id), Seeders: "50", Date: at}
}

// serveListing answers the listing pages from pages (page N = pages[N-1]) and counts the requests.
func serveListing(t *testing.T, pages [][]Row, fail int) *int {
	t.Helper()
	n := 0
	restore := MockNyaaHttpGet(func(u string) (*http.Response, error) {
		n++
		parsed, _ := url.Parse(u)
		p := 1
		fmt.Sscan(parsed.Query().Get("p"), &p)
		if p == fail {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		var rows []Row
		if p <= len(pages) {
			rows = pages[p-1]
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(listingPage(rows)))}, nil
	})
	t.Cleanup(restore)
	t.Cleanup(SetRequestDelay(0))
	return &n
}

// A sweep reads newest first and stops at the newest upload the last one read, and at the
// catch-up bound, without fetching the page after.
func TestReadListingStopsAtTheLastUploadRead(t *testing.T) {
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	pages := [][]Row{
		{row(10, "a", now), row(9, "b", now.Add(-time.Hour))},
		{row(8, "c", now.Add(-2*time.Hour)), row(7, "d", now.Add(-3*time.Hour))},
		{row(6, "e", now.Add(-4*time.Hour))},
	}
	n := serveListing(t, pages, 0)
	rows, fetched, err := ReadListing(CategoryEnglish, 7, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].ID != 10 || rows[2].ID != 8 || fetched != 2 || *n != 2 {
		t.Fatalf("rows %+v, pages %d, requests %d", rows, fetched, *n)
	}
	if rows[0].Category != CategoryEnglish || rows[0].Size == 0 || rows[0].DetailURL == "" {
		t.Fatalf("row not read whole: %+v", rows[0])
	}

	*n = 0
	rows, _, err = ReadListing(CategoryEnglish, 0, now.Add(-90*time.Minute))
	if err != nil || len(rows) != 2 {
		t.Fatalf("catch-up bound: %d rows, %v", len(rows), err)
	}
}

// A page that fails fails the read: a newest id with a hole below it would skip uploads.
func TestReadListingFailsWholeOnAPageError(t *testing.T) {
	now := time.Now()
	serveListing(t, [][]Row{{row(10, "a", now)}, {row(9, "b", now)}}, 2)
	if rows, _, err := ReadListing(CategoryRaw, 0, time.Time{}); err == nil || rows != nil {
		t.Fatalf("want an error and no rows, got %d rows, %v", len(rows), err)
	}
}

func TestParseFeed(t *testing.T) {
	body := `<rss xmlns:nyaa="https://nyaa.si/xmlns/nyaa" version="2.0"><channel>
<item><title>[SubsPlease] Sousou no Frieren - 30 (1080p) [ABCD].mkv</title>
<link>https://nyaa.si/download/2191724.torrent</link><guid isPermaLink="true">https://nyaa.si/view/2191724</guid>
<pubDate>Sun, 29 Nov 2026 14:09:38 -0000</pubDate><nyaa:seeders>29</nyaa:seeders><nyaa:leechers>24</nyaa:leechers>
<nyaa:infoHash>0DFF25D0A099E371E73EF3A5BB8D9DB0331CC1E9</nyaa:infoHash><nyaa:size>708.3 MiB</nyaa:size>
<nyaa:trusted>Yes</nyaa:trusted><nyaa:remake>No</nyaa:remake></item>
<item><title>no hash</title></item>
</channel></rss>`
	rows, err := parseFeed(strings.NewReader(body), CategoryEnglish)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("want 1 row, got %d", len(rows))
	}
	r := rows[0]
	if r.ID != 2191724 || !r.Trusted || r.Seeders != "29" || r.Leechers != 24 || r.Size == 0 || r.Date.IsZero() {
		t.Fatalf("row: %+v", r)
	}
	if !strings.HasPrefix(r.Magnet, "magnet:?xt=urn:btih:0dff25d0a099e371e73ef3a5bb8d9db0331cc1e9&dn=") || !strings.Contains(r.Magnet, "&tr=") {
		t.Fatalf("magnet: %s", r.Magnet)
	}
}

// A search over stored rows judges them with its own filters: the title, the episode, the
// trusted-only switch. No request goes out.
func TestOfflineScopeJudgesStoredRows(t *testing.T) {
	restore := MockNyaaHttpGet(func(string) (*http.Response, error) {
		t.Fatal("an offline search went online")
		return nil, nil
	})
	defer restore()
	now := time.Now()
	trusted := row(3, "[SubsPlease] Sousou no Frieren - 05 (1080p) [AAAA].mkv", now)
	trusted.Trusted = true
	o := NewOffline([]Row{
		row(1, "[Judas] Sousou no Frieren - 05 (1080p) [HEVC]", now),
		row(2, "[SubsPlease] Dandadan - 05 (1080p) [BBBB].mkv", now),
		trusted,
		row(4, "[SubsPlease] Sousou no Frieren - 06 (1080p) [CCCC].mkv", now),
		{ID: 5, Name: "[SubsPlease] Sousou no Frieren - 05 (1080p)", Category: CategoryRaw, Seeders: "9"},
	})
	got, err := ScrapNyaaForAnime(EnglishScope.WithOffline(o), "Sousou no Frieren", []int{5}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want the two English episode-5 rows, got %v", torrentSummaries(got))
	}
	got, _ = ScrapNyaa(Scope{Category: CategoryEnglish, TrustedOnly: true}.WithOffline(o), "Sousou no Frieren", 5, nil, nil)
	if len(got) != 1 || !got[0].Trusted {
		t.Fatalf("trusted only: %v", torrentSummaries(got))
	}
}

// A title made only of numbers ("22/7", "86") is matched on those numbers. With no title word it
// used to match every stored row of the day, so another anime's episode 5 was a sure match
// (decisions/250).
func TestOfflineSearchOfANumberTitleTakesOnlyItsRows(t *testing.T) {
	restore := MockNyaaHttpGet(func(string) (*http.Response, error) {
		t.Fatal("an offline search went online")
		return nil, nil
	})
	defer restore()
	now := time.Now()
	o := NewOffline([]Row{
		row(1, "[SubsPlease] Sousou no Frieren - 05 (1080p) [AAAA].mkv", now),
		row(2, "[SubsPlease] 22-7 - 05 (1080p) [BBBB].mkv", now),
		row(3, "[SubsPlease] Dandadan - 05 (1080p) [CCCC].mkv", now),
		row(4, "[Erai-raws] 86 - 05 [1080p][Multiple Subtitle]", now),
		row(5, "[Group] 22-7 (2020) - 05 [1080p]", now),
	})
	for title, want := range map[string][]string{
		"22/7": {"[SubsPlease] 22-7 - 05 (1080p) [BBBB].mkv", "[Group] 22-7 (2020) - 05 [1080p]"},
		"86":   {"[Erai-raws] 86 - 05 [1080p][Multiple Subtitle]"},
		// No word and no number: nothing to match on, so nothing matches.
		"!!!": nil,
	} {
		got, err := ScrapNyaaForAnime(EnglishScope.WithOffline(o), title, []int{5}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, r := range got {
			if !r.Unsure {
				names = append(names, r.Name)
			}
		}
		slices.Sort(names)
		slices.Sort(want)
		if !slices.Equal(names, want) {
			t.Errorf("%q: got %q, want %q", title, names, want)
		}
	}
}

// BenchmarkOfflineAnimeSearch is the CPU of one anime's search over a 30-day catch-up (about 10 000
// rows): the cost every check pays per anime while that sweep is the last day's.
func BenchmarkOfflineAnimeSearch(b *testing.B) {
	now := time.Now()
	rows := make([]Row, 0, 10000)
	for i := range 10000 {
		rows = append(rows, row(int64(i+1), fmt.Sprintf("[Group%d] Some Show Number %d - %02d (1080p) [WEB-DL]", i%40, i%300, i%24+1), now))
	}
	o := NewOffline(rows)
	scope := EnglishScope.WithOffline(o)
	b.ResetTimer()
	for b.Loop() {
		_, _ = ScrapNyaaForAnime(scope, "Sousou no Frieren", []int{1, 2, 3}, nil, nil)
	}
}

// An upload arriving mid-read pushes a row onto the next page: it is read once.
func TestReadListingSkipsARowPushedOntoTheNextPage(t *testing.T) {
	now := time.Now()
	serveListing(t, [][]Row{
		{row(10, "a", now), row(9, "b", now)},
		{row(9, "b", now), row(8, "c", now)},
	}, 0)
	rows, _, err := ReadListing(CategoryEnglish, 7, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	if fmt.Sprint(ids) != "[10 9 8]" {
		t.Fatalf("ids %v", ids)
	}
}
