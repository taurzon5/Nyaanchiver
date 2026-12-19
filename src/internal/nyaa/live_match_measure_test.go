package nyaa

import (
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	appenv "github.com/taurzon5/Nyaanchiver/src/internal/env"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/taurzon5/Nyaanchiver/src/internal/vpncheck"
)

// Live measurement of the title match's near misses, for the "unsure" band of step 3 of the
// procurement design (2026-11-27). For each anime it searches Nyaa with each of its titles, then
// scores every row name against every title: matched or not, and for a miss how far it was (share
// of the query's words present, Jaccard against the bar). Writes a TSV to NYAANCHIVER_MEASURE_OUT.
//
// Only runs with NYAANCHIVER_LIVE_NYAA=1, so `go test ./...` doesn't depend on the network.

var measureMatchIDs = []int{
	21, 235, 1735, 1, 21519, 108465, 20594, 101922, 141534, 140960, // robustness + golden
	154587, 150672, 153518, 161645, 151807, 113415, 127230, 130003, 166873, 20605,
}

var reCJKRun = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}ー々〆ヶ]+`)

// reJPMarker is the Japanese episode/season marker: 第01話, 第2期, 01話.
var reJPMarker = regexp.MustCompile(`第\s*[0-9０-９]+\s*[話期章部]|[0-9０-９]+\s*話`)

// cjkTokens is the prototype tokenizer for native titles: each run of Japanese script is a token,
// after the Japanese markers and everything after the first one are cut.
func cjkTokens(name string) []string {
	if loc := reJPMarker.FindStringIndex(name); loc != nil && loc[0] > 0 {
		name = name[:loc[0]]
	}
	seen := map[string]bool{}
	var out []string
	for _, r := range reCJKRun.FindAllString(name, -1) {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

type attemptScore struct {
	present float64
	jaccard float64
	bar     float64
	qlen    int
}

func measureScoreTokens(torrent, query []string) attemptScore {
	set := map[string]bool{}
	for _, t := range torrent {
		set[t] = true
	}
	n := 0
	for _, q := range query {
		if set[q] {
			n++
		}
	}
	s := attemptScore{jaccard: jaccardSimilarity(torrent, query), bar: jaccardThreshold(len(query)), qlen: len(query)}
	if len(query) > 0 {
		s.present = float64(n) / float64(len(query))
	}
	return s
}

// measureBestScore is the closest attempt of titleMatchesQuery's: the cut name, then each
// second-attempt candidate.
func measureBestScore(name, query string) attemptScore {
	q := partsOf(query).cut
	best := measureScoreTokens(partsOf(name).cut, q)
	{
		for _, alt := range secondAttemptCandidates(name) {
			s := measureScoreTokens(titleTokens(alt), q)
			if s.present > best.present || (s.present == best.present && s.jaccard > best.jaccard) {
				best = s
			}
		}
	}
	return best
}

func measureFetchNames(t *testing.T, category, q string) []string {
	params := url.Values{}
	params.Set("f", "0")
	params.Set("c", category)
	params.Set("q", q)
	params.Set("s", "seeders")
	params.Set("o", "desc")
	u := "https://nyaa.si/?" + params.Encode()
	time.Sleep(3 * time.Second)
	resp, err := http.Get(u)
	if err != nil {
		t.Logf("fetch %s: %v", u, err)
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		t.Logf("fetch %s: status %d", u, resp.StatusCode)
		return nil
	}
	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil
	}
	var names []string
	doc.Find(".torrent-list tbody tr").Each(func(_ int, s *goquery.Selection) {
		if name := strings.TrimSpace(s.Find("td").Eq(1).Find("a").Not(".comments").Text()); name != "" {
			names = append(names, name)
		}
	})
	return names
}

func TestLiveMatchNearMisses(t *testing.T) {
	if appenv.Get("LIVE_NYAA") != "1" {
		t.Skip("set NYAANCHIVER_LIVE_NYAA=1 to run")
	}
	// Live requests go out only through the VPN (decisions/293).
	restoreTransport, err := vpncheck.Guard(BaseHost(), vpncheck.AniList)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restoreTransport)
	out := appenv.Get("MEASURE_OUT")
	if out == "" {
		t.Skip("set NYAANCHIVER_MEASURE_OUT to the TSV path")
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	fmt.Fprintln(f, "id\tcat\tsearched\ttitle_kind\ttitle\tname\tmatched\tpresent\tjaccard\tbar\tqlen\tcjk_matched\tcjk_present\tcjk_jaccard")

	for _, id := range measureMatchIDs {
		ml, err := anilist.GetMediaByID(id, anilist.PriorityCritical)
		if err != nil || ml == nil {
			t.Logf("anilist %d: %v", id, err)
			continue
		}
		m := ml.Media
		titles := map[string][]string{}
		if m.Title.Romaji != nil {
			titles["romaji"] = []string{*m.Title.Romaji}
		}
		if m.Title.English != nil {
			titles["english"] = []string{*m.Title.English}
		}
		if m.Title.Native != nil {
			titles["native"] = []string{*m.Title.Native}
		}
		titles["synonym"] = m.OwnSynonyms()

		type search struct{ cat, q string }
		var searches []search
		for _, kind := range []string{"romaji", "english"} {
			for _, ti := range titles[kind] {
				searches = append(searches, search{"1_2", removeSpecialCharacters(ti)})
			}
		}
		for _, ti := range titles["native"] {
			searches = append(searches, search{"1_2", ti}, search{"1_4", ti})
		}
		for _, ti := range titles["romaji"] {
			searches = append(searches, search{"1_4", removeSpecialCharacters(ti)})
		}

		seen := map[string]bool{}
		for _, s := range searches {
			for _, name := range measureFetchNames(t, s.cat, s.q) {
				if seen[name] {
					continue
				}
				seen[name] = true
				for kind, list := range titles {
					for _, ti := range list {
						matched := titleMatchesQuery(name, ti)
						sc := measureBestScore(name, ti)
						cq := cjkTokens(ti)
						var cjk attemptScore
						cjkMatched := false
						if len(cq) > 0 {
							ct := cjkTokens(name)
							cjk = measureScoreTokens(ct, cq)
							cjkMatched = len(ct) > 0 && cjk.present == 1 && cjk.jaccard >= cjk.bar
						}
						fmt.Fprintf(f, "%d\t%s\t%s\t%s\t%s\t%s\t%v\t%.2f\t%.2f\t%.2f\t%d\t%v\t%.2f\t%.2f\n",
							id, s.cat, s.q, kind, ti, name, matched, sc.present, sc.jaccard, sc.bar, sc.qlen,
							cjkMatched, cjk.present, cjk.jaccard)
					}
				}
			}
		}
		t.Logf("%d done (%d names)", id, len(seen))
	}
}

// TestMatchNearMissesParse adds, offline, what the scrapers' other filters read from each name of
// a TSV the live measurement wrote: season, part, episode, pack, movie marker.
func TestMatchNearMissesParse(t *testing.T) {
	in, out := appenv.Get("MEASURE_IN"), appenv.Get("MEASURE_OUT")
	if in == "" || out == "" {
		t.Skip("set NYAANCHIVER_MEASURE_IN and NYAANCHIVER_MEASURE_OUT")
	}
	data, err := os.ReadFile(in)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	fmt.Fprintln(f, "name\tseason\tpart\tepisode\tbatch\tmovie")
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n")[1:] {
		cols := strings.Split(line, "\t")
		if len(cols) < 6 || seen[cols[5]] {
			continue
		}
		name := cols[5]
		seen[name] = true
		show := func(p *int) string {
			if p == nil {
				return ""
			}
			return fmt.Sprint(*p)
		}
		fmt.Fprintf(f, "%s\t%s\t%s\t%s\t%v\t%v\n", name, show(ExtractSeason(name)), show(ExtractPart(name)),
			show(ExtractEpisodeNumber(name)), IsBatch(name), hasMovieMarker(name))
	}
}

// TestMatchReplayFlips replays, offline, every (name, title) pair of a TSV the live measurement
// wrote and prints the pairs whose match verdict differs from the recorded one: what a matcher
// change gains and loses on real names.
func TestMatchReplayFlips(t *testing.T) {
	in := appenv.Get("MEASURE_IN")
	if in == "" {
		t.Skip("set NYAANCHIVER_MEASURE_IN")
	}
	data, err := os.ReadFile(in)
	if err != nil {
		t.Fatal(err)
	}
	gained, lost := 0, 0
	for _, line := range strings.Split(string(data), "\n")[1:] {
		cols := strings.Split(line, "\t")
		if len(cols) < 11 || cols[3] == "native" || cols[10] == "0" {
			continue
		}
		was := cols[6] == "true"
		if now := titleMatchesQuery(cols[5], cols[4]); now != was {
			if now {
				gained++
				fmt.Printf("GAINED\t%s\t%s\t%s\n", cols[0], cols[4], cols[5])
			} else {
				lost++
				fmt.Printf("LOST\t%s\t%s\t%s\n", cols[0], cols[4], cols[5])
			}
		}
	}
	t.Logf("gained %d, lost %d", gained, lost)
}
