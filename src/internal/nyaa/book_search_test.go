package nyaa

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func literatureRow(id, name, size string, hash byte) string {
	return `<tr class="default"><td></td><td colspan="2"><a href="/view/` + id + `">` + name + `</a></td>` +
		`<td><a href="/download/` + id + `.torrent">t</a><a href="magnet:?xt=urn:btih:` + strings.Repeat(string(hash), 40) + `">m</a></td>` +
		`<td>` + size + `</td><td data-timestamp="1700000000">x</td><td>12</td><td>0</td><td>9</td></tr>`
}

// A books search reads Literature (3_1) sorted by size, keeps the releases whose parsed title matches
// the title, and leaves out other titles, bundles and audiobooks; the rows serve the download after
// (FindBookCandidate), and a second search in ten minutes asks Nyaa nothing.
func TestSearchBookReleases(t *testing.T) {
	ResetBookSearchCache()
	defer ResetBookSearchCache()
	var asked []url.Values
	restore := MockNyaaHttpGet(func(u string) (*http.Response, error) {
		q, _ := url.Parse(u)
		asked = append(asked, q.Query())
		body := `<table class="torrent-list"><tbody>` +
			literatureRow("21", "Spy x Family v01-13 (2020-2024) (Digital) (1r0n)", "2.0 GiB", 'a') +
			literatureRow("22", "Spy x Family v01-05 [Audiobook] [Viz Media] [Stick & Oak]", "1.5 GiB", 'b') +
			literatureRow("23", "Weekly Shonen Jump Chapter Updates - Week 12 2026 (Digital)", "500 MiB", 'c') +
			literatureRow("24", "Spy Classroom v01 [Yen Press] [Stick]", "10 MiB", 'd') +
			`</tbody></table>`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	defer restore()
	defer SetRequestDelay(0)()

	got, err := SearchBookReleases([]string{"Spy x Family"}, []string{"Spy x Family", "SPY×FAMILY"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].NyaaID != 21 || got[0].Release.Volumes[0] != (NumberRange{1, 13}) {
		t.Fatalf("candidates = %+v", got)
	}
	if q := asked[0]; q.Get("c") != "3_1" || q.Get("s") != "size" || q.Get("o") != "desc" {
		t.Errorf("query = %v", q)
	}
	if _, ok := FindBookCandidate(21); !ok {
		t.Error("the row isn't found for the download")
	}
	n := len(asked)
	if _, err := SearchBookReleases([]string{"Spy x Family"}, []string{"Spy x Family"}); err != nil || len(asked) != n {
		t.Errorf("a second search asked Nyaa again (%d → %d requests)", n, len(asked))
	}
}
