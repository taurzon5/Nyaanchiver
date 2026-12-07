package nyaa

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestIsCreditlessOPED(t *testing.T) {
	cases := []struct {
		parent, name string
		want         bool
	}{
		{"", "[Grp] Frieren - NCOP1 [1080p].mkv", true},
		{"", "[Grp] Frieren - NCED 02 [1080p].mkv", true},
		{"", "Frieren - Creditless Opening.mkv", true},
		{"", "Frieren - Textless Ending.mkv", true},
		{"Creditless", "Opening 1.mkv", true},
		{"NC", "01.mkv", true},
		{"NCOP", "Frieren OP.mkv", true},
		{"Extras", "Frieren - OP1 [BD].mkv", true},
		{"Extras", "Frieren - Opening.mkv", true},
		{"", "Frieren - ED [BD 1080p].mkv", true},
		// Not OP/ED: menus, previews, promotional videos, even in a creditless folder.
		{"Creditless", "Menu 01.mkv", false},
		{"", "Frieren - PV1.mkv", false},
		{"", "Frieren - Trailer.mkv", false},
		{"", "Frieren - BD Menu.mkv", false},
		{"PV", "PV 01.mkv", false},
		// An episode whose title says "ending" or "opening" is an episode.
		{"", "Frieren - 12 - The Ending.mkv", false},
		{"", "Frieren S01E01 Opening Night.mkv", false},
		{"", "Frieren Episode 3 - Ending.mkv", false},
		// Not a video.
		{"", "Frieren - NCOP1.ass", false},
	}
	for _, c := range cases {
		if got := IsCreditlessOPED(c.parent, c.name); got != c.want {
			t.Errorf("IsCreditlessOPED(%q, %q) = %v, want %v", c.parent, c.name, got, c.want)
		}
	}
}

func TestOPEDSide(t *testing.T) {
	cases := map[string]string{
		"Show - NCOP1.mkv":                 "op",
		"Show - NCED2.mkv":                 "ed",
		"Extras/Show - Creditless OP.mkv":  "op",
		"Show - Ending 2 (Creditless).mkv": "ed",
		"NC/01.mkv":                        "",
		"Show - Creditless OP & ED.mkv":    "",
	}
	for name, want := range cases {
		if got := OPEDSide(name); got != want {
			t.Errorf("OPEDSide(%q) = %q, want %q", name, got, want)
		}
	}
}

// A file of another season, by its name or a folder, is not the anime's.
func TestOPEDFiles_KeepsTheAnimesSeason(t *testing.T) {
	list := []TorrentFile{
		{Name: "Show BD/Show - 01.mkv"},
		{Name: "Show BD/Season 1/NC/NCOP.mkv"},
		{Name: "Show BD/Season 2/NC/NCOP.mkv"},
		{Name: "Show BD/Extras/Show S2 - NCED.mkv"},
		{Name: "Show BD/Extras/Show - NCED.mkv"},
		{Name: "Show BD/Extras/Menu.mkv"},
	}
	names := func(fs []TorrentFile) []string {
		var out []string
		for _, f := range fs {
			out = append(out, f.Name)
		}
		return out
	}
	if got, want := names(OPEDFiles(list, nil)), []string{"Show BD/Season 1/NC/NCOP.mkv", "Show BD/Extras/Show - NCED.mkv"}; !slices.Equal(got, want) {
		t.Fatalf("season 1: %v, want %v", got, want)
	}
	two := 2
	if got, want := names(OPEDFiles(list, &two)), []string{"Show BD/Season 2/NC/NCOP.mkv", "Show BD/Extras/Show S2 - NCED.mkv"}; !slices.Equal(got, want) {
		t.Fatalf("season 2: %v, want %v", got, want)
	}
}

// One OP/ED search reads two pages of Nyaa's whole anime section; it keeps the rows that match the
// title for sure and pass the ignore list.
func TestScrapNyaaForOPED_QueriesAndFilters(t *testing.T) {
	var asked []url.Values
	restore := MockNyaaHttpGet(func(u string) (*http.Response, error) {
		q, _ := url.Parse(u)
		asked = append(asked, q.Query())
		body := `<table class="torrent-list"><tbody>` +
			`<tr class="default"><td></td><td colspan="2"><a href="/view/11">[Grp] Sousou no Frieren - Creditless OP &amp; ED (BD 1080p)</a></td>` +
			`<td><a href="/download/11.torrent">t</a><a href="magnet:?xt=urn:btih:` + strings.Repeat("a", 40) + `">m</a></td><td>200 MiB</td><td data-timestamp="1700000000">x</td><td>12</td><td>0</td><td>9</td></tr>` +
			`<tr class="default"><td></td><td colspan="2"><a href="/view/12">[Grp] Another Show - NCOP (BD)</a></td>` +
			`<td><a href="/download/12.torrent">t</a><a href="magnet:?xt=urn:btih:` + strings.Repeat("b", 40) + `">m</a></td><td>200 MiB</td><td data-timestamp="1700000000">x</td><td>12</td><td>0</td><td>9</td></tr>` +
			`</tbody></table>`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	defer restore()
	defer SetRequestDelay(0)()

	got, err := ScrapNyaaForOPED("Sousou no Frieren", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 2 {
		t.Fatalf("asked %d pages, want 2", len(asked))
	}
	for _, q := range asked {
		if q.Get("c") != "1_0" || q.Get("p") != "" {
			t.Fatalf("query %v: want page 1 of category 1_0", q)
		}
	}
	if !strings.Contains(asked[0].Get("q"), "(NCOP|NCED|creditless") || !strings.Contains(asked[1].Get("q"), "(BD|") {
		t.Fatalf("queries %q, %q", asked[0].Get("q"), asked[1].Get("q"))
	}
	if len(got) != 1 || !strings.Contains(got[0].Name, "Frieren") {
		t.Fatalf("results %+v, want the Frieren release once", got)
	}
}

// The words left out of a creditless release's name ("and", "OP", "ED") are left out of the title
// too: a title holding one ("Spice and Wolf", "takt op.Destiny") matched none of its releases.
func TestScrapNyaaForOPED_TitleWithAnOPEDWord(t *testing.T) {
	cases := map[string]string{
		"Spice and Wolf":  "[Grp] Spice and Wolf - Creditless OP &amp; ED (BD 1080p)",
		"takt op.Destiny": "[Grp] takt op.Destiny - NCOP NCED (BD 1080p)",
	}
	for title, name := range cases {
		restore := MockNyaaHttpGet(func(string) (*http.Response, error) {
			body := `<table class="torrent-list"><tbody>` +
				`<tr class="default"><td></td><td colspan="2"><a href="/view/11">` + name + `</a></td>` +
				`<td><a href="/download/11.torrent">t</a><a href="magnet:?xt=urn:btih:` + strings.Repeat("a", 40) + `">m</a></td><td>200 MiB</td><td data-timestamp="1700000000">x</td><td>12</td><td>0</td><td>9</td></tr>` +
				`</tbody></table>`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		got, err := ScrapNyaaForOPED(title, false)
		restore()
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 {
			t.Errorf("%q: got %d releases, want its creditless release", title, len(got))
		}
	}
}
