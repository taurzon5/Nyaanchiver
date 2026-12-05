package nyaa

import (
	"fmt"
	appenv "github.com/taurzon5/Nyaanchiver/src/internal/env"
	"os"
	"strings"
	"testing"
)

type unsureCase struct {
	id, romaji, english, label, name string
}

func loadUnsureCases(t *testing.T) []unsureCase {
	t.Helper()
	data, err := os.ReadFile("testdata/unsure-names.tsv")
	if err != nil {
		t.Fatal(err)
	}
	var cases []unsureCase
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) != 5 {
			t.Fatalf("bad line %q", line)
		}
		cases = append(cases, unsureCase{cols[0], cols[1], cols[2], cols[3], cols[4]})
	}
	return cases
}

// verdictOverTitles is the best verdict of a name over the romaji and English titles.
func verdictOverTitles(c unsureCase, band unsureBand) MatchVerdict {
	best := MatchNone
	for _, title := range []string{c.romaji, c.english} {
		if title == "" {
			continue
		}
		best = max(best, titleVerdict(c.name, title, band))
	}
	return best
}

// knownWrongSure are wrong-anime names of the corpus that match outright. The commercial's "|"
// segment carries the whole 4-word romaji and 4 more words: Jaccard 0.5 passes the lax bar of a long
// title (decisions/018), the same bar that lets a fansub embed both titles.
var knownWrongSure = map[string]bool{
	`[Magai] Suntory Tennensui × Kimi no Na wa. Collab CM | Suntory's Tennensui × "your name." Collaboration CMs | サントリー天然水×君の名は。コラボCM (WEB 720p AAC) v3`: true,
}

var unsureBandOptions = []struct {
	name string
	band unsureBand
}{
	{"one word off", unsureBand{allPresent: 0.75, missing: 0.5}},
	{"up to two words off", unsureBand{allPresent: 0.625, missing: 0.5}},
	{"every word present", unsureBand{allPresent: 0.5, missing: 0.5}},
	{"missing word only", unsureBand{missing: 0.5}},
}

// TestUnsureBandOptions runs every band option over the labeled near misses: what each holds for
// review (right anime, wrong anime) and which right ones it still drops. Run with -v for the table
// and the names.
func TestUnsureBandOptions(t *testing.T) {
	cases := loadUnsureCases(t)
	if len(cases) < 150 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, opt := range unsureBandOptions {
		var heldRight, heldWrong, droppedRight []string
		sureRight := 0
		for _, c := range cases {
			v := verdictOverTitles(c, opt.band)
			// Every name of the corpus was rejected by the matcher of 2026-11-27. The old-release tags
			// and the unmarked candidates (decisions/171) made some right ones sure; a wrong one must
			// never become a download, but for the known case below.
			if v == MatchSure {
				if c.label == "right" {
					sureRight++
				} else if !knownWrongSure[c.name] {
					t.Errorf("%s: wrong-anime %q became a sure match", opt.name, c.name)
				}
				continue
			}
			switch {
			case v == MatchUnsure && c.label == "right":
				heldRight = append(heldRight, c.id+" "+c.name)
			case v == MatchUnsure:
				heldWrong = append(heldWrong, c.id+" "+c.name)
			case c.label == "right":
				droppedRight = append(droppedRight, c.id+" "+c.name)
			}
		}
		// A Reject that remembers the name's title clears every release of that title at once.
		wrongTitles := map[string]bool{}
		for _, n := range heldWrong {
			wrongTitles[strings.Join(extractTitleTokens(strings.SplitN(n, " ", 2)[1]), " ")] = true
		}
		t.Logf("%-20s held %3d: %3d right, %3d wrong (%2d titles to reject); right still dropped: %d; right now sure: %d",
			opt.name, len(heldRight)+len(heldWrong), len(heldRight), len(heldWrong), len(wrongTitles), len(droppedRight), sureRight)
		if testing.Verbose() && appenv.Get("UNSURE_NAMES") == "1" {
			for _, group := range []struct {
				title string
				names []string
			}{{"held, right", heldRight}, {"held, WRONG", heldWrong}, {"right, still dropped", droppedRight}} {
				fmt.Printf("  %s — %s (%d)\n", opt.name, group.title, len(group.names))
				for _, n := range group.names {
					fmt.Printf("      %s\n", n)
				}
			}
		}
	}
}

// The band never touches a sure match. The far names are reported per option: the wider bands hold
// some of them for review (never download them).
func TestUnsureBandKeepsSureAndFar(t *testing.T) {
	sure := []struct{ name, query string }{
		{"[SubsPlease] Sousou no Frieren - 05 (1080p) [ABCDEF12].mkv", "Sousou no Frieren"},
		{"[Judas] Spy x Family (Season 1) [1080p][HEVC x265 10bit][Multi-Subs] (Batch)", "SPY×FAMILY"},
		{"[EMBER] Kimetsu no Yaiba (2024) (Season 4) [1080p] (Kimetsu no Yaiba: Hashira Geiko-hen) (Batch)", "Kimetsu no Yaiba"},
	}
	far := []struct{ name, query string }{
		{"[SubsPlease] Spy Classroom - 01 (1080p)", "SPY×FAMILY"},
		{"[Erai-raws] Sword Art Online Alternative - Gun Gale Online - 01 [1080p]", "Sword Art Online"},
		{"[SubsPlease] One Punch Man - 01 (1080p)", "ONE PIECE"},
	}
	for _, opt := range unsureBandOptions {
		for _, c := range sure {
			if v := titleVerdict(c.name, c.query, opt.band); v != MatchSure {
				t.Errorf("%s: %q for %q = %v, want sure", opt.name, c.name, c.query, v)
			}
		}
		for _, c := range far {
			if v := titleVerdict(c.name, c.query, opt.band); v != MatchNone {
				t.Logf("%-20s holds %q for %q", opt.name, c.name, c.query)
			}
		}
	}
}

// Judas writes both titles before the episode marker: "<whole romaji> (<English>) - S01E09". The
// English in parentheses dilutes the romaji's Jaccard, so the release was only unsure and held for
// review while DKB, the same encode without the English, was taken (186541, 2026-11-30). A group
// that is itself one of the anime's names is dropped for a second look (decisions/207). A group that
// isn't (an arc's subtitle) stays: a bare base title must not match an arc's episodes.
func TestTitleSetDropsAParenthesizedNameBeforeTheMarker(t *testing.T) {
	set := TitleSet{Titles: []string{
		"Mezametara Saikyou Soubi to Uchuusen-mochi datta node, Ikkodate Mezashite Youhei to shite Jiyuu ni Ikitai",
		"Reborn as a Space Mercenary: I Woke Up Piloting the Strongest Starship!",
		"mezametara saikyou soubi to uchuusenmochi datta node",
		"reborn as a space mercenary",
	}}
	judas := "[Judas] Mezametara Saikyou Soubi to Uchuusenmochi Datta node, Ikkodate Mezashite Youhei toshite Jiyuu ni Ikitai (Reborn as a Space Mercenary) - S01E09 [1080p][HEVC x265 10bit][Dual-Audio][Multi-Subs] (Weekly)"
	if got := set.Verdict(judas); got != MatchSure {
		t.Errorf("Judas' two-title name: want sure, got %v", got)
	}

	arc := TitleSet{Titles: []string{"Kimetsu no Yaiba"}}
	if got := arc.Verdict("[Group] Kimetsu no Yaiba (Hashira Geiko-hen) - 05 [1080p]"); got == MatchSure {
		t.Errorf("an arc's subtitle in parentheses must not be dropped: got sure for the base title")
	}
}
