package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

func gb(x float64) *float64 { return &x }

// withFilters sets a list holding anime 777 and the filters given, on that list.
func withFilters(t *testing.T, filters ...files.Filter) {
	t.Helper()
	dir := t.TempDir()
	ls := files.NewListStore(filepath.Join(dir, files.ListsFileName))
	fs := files.NewFilterStore(filepath.Join(dir, files.FiltersFileName))
	SetListStore(ls)
	SetFilterStore(fs)
	t.Cleanup(func() { SetListStore(nil); SetFilterStore(nil) })
	if _, err := ls.Update(func([]files.AnimeList) ([]files.AnimeList, error) {
		return []files.AnimeList{{ID: "mine", Name: "Mine", Anime: []int{777}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	for i := range filters {
		filters[i].Enabled = true
		if filters[i].Lists == nil {
			filters[i].Lists = []string{"mine"}
		}
	}
	if _, err := fs.Update(func([]files.Filter) ([]files.Filter, error) { return filters, nil }); err != nil {
		t.Fatal(err)
	}
}

func row(name, seeders string) nyaa.TorrentResult {
	r := "1080p"
	return nyaa.TorrentResult{Name: name, Seeders: seeders, Resolution: &r, MagnetLink: "m:" + name, Size: 1 << 30}
}

func TestFilters_NoneForAnAnimeInNoList(t *testing.T) {
	withFilters(t, files.Filter{ID: "dual", Name: "Dual", AudioLanguages: files.ValueSet{Match: []string{"en"}}})
	if af := filtersFor(&files.Config{}, 999, false); af != nil {
		t.Fatalf("an anime in no list has no filter, got %+v", af)
	}
	if af := filtersFor(&files.Config{}, 777, false); af == nil || len(af.filters) != 1 {
		t.Fatalf("777 is in the list: %+v", af)
	}
}

// Match and Except per field, Except winning; logic all for the languages; wildcards for groups;
// regex on the name (decisions/200).
func TestFilters_FieldsMatchAndExcept(t *testing.T) {
	af := &animeFilters{mode: files.NotStatedSmart}
	dual := row("[Judas] Show - 01 (1080p) [Dual-Audio] [HEVC]", "50")
	sub := row("[SubsPlease] Show - 01 (1080p) [ABCD].mkv", "50")
	cases := []struct {
		name string
		f    files.Filter
		tr   nyaa.TorrentResult
		want string
	}{
		{"audio all", files.Filter{AudioLanguages: files.ValueSet{Match: []string{"ja", "en"}, Logic: "all"}}, dual, ""},
		{"audio all refuses ja only", files.Filter{AudioLanguages: files.ValueSet{Match: []string{"ja", "en"}, Logic: "all"}}, sub, "audio_languages"},
		{"except wins", files.Filter{VideoCodecs: files.ValueSet{Match: []string{"hevc"}, Except: []string{"hevc"}}}, dual, "video_codecs"},
		{"group wildcard", files.Filter{ReleaseGroups: files.ValueSet{Match: []string{"jud*"}}}, dual, ""},
		{"group except", files.Filter{ReleaseGroups: files.ValueSet{Except: []string{"subs?lease"}}}, sub, "release_groups"},
		{"regex name", files.Filter{Releases: files.NamePatterns{Match: []string{`- 0\d `}, Regex: true}}, sub, ""},
		{"wildcard name except", files.Filter{Releases: files.NamePatterns{Except: []string{"*dual-audio*"}}}, dual, "releases"},
		{"seeders", files.Filter{Seeders: files.Range{Min: gb(60)}}, dual, "seeders"},
		{"kinds", files.Filter{Kinds: []string{files.FilterKindPack}}, dual, "kinds"},
		{"other batch", files.Filter{Other: files.ValueSet{Except: []string{"batch"}}}, dual, ""},
	}
	for _, c := range cases {
		if got := af.refuses(&c.f, c.tr, 1); got != c.want {
			t.Errorf("%s: refuses = %q, want %q", c.name, got, c.want)
		}
	}
}

// The four modes for a field the name doesn't state (decisions/201): SubsPlease names no source.
func TestFilters_WhenTheNameDoesntSay(t *testing.T) {
	sub := row("[SubsPlease] Show - 01 (1080p) [ABCD].mkv", "50")
	nf := files.Filter{Services: files.ValueSet{Match: []string{"cr"}}}
	web := files.Filter{Sources: files.ValueSet{Match: []string{"web-dl"}}}
	groups := files.DefaultKnownGroups()
	for _, c := range []struct {
		mode    string
		f       files.Filter
		refused string
	}{
		{files.NotStatedSmartAndGroups, nf, ""}, // the known group says CR
		{files.NotStatedSmart, nf, ""},          // no service stated: passes
		{files.NotStatedSmart, web, ""},         // the smart default says WEB-DL
		{files.NotStatedPasses, web, ""},        // unstated passes
		{files.NotStatedFails, web, "sources"},  // unstated fails
		{files.NotStatedFails, nf, "services"},  // unstated fails
		{files.NotStatedSmartAndGroups, files.Filter{Services: files.ValueSet{Match: []string{"nf"}}}, "services"}, // the group says CR, not NF
	} {
		af := &animeFilters{mode: c.mode, groups: groups}
		if got := af.refuses(&c.f, sub, 1); got != c.refused {
			t.Errorf("%s %+v: refuses = %q, want %q", c.mode, c.f, got, c.refused)
		}
	}
	// A filter's own mode wins over the default.
	own := web
	own.WhenNotStated = files.NotStatedFails
	if got := (&animeFilters{mode: files.NotStatedSmart}).refuses(&own, sub, 1); got != "sources" {
		t.Errorf("the filter's own mode must win, got %q", got)
	}
}

// A release goes to the highest-priority filter that takes it; tiers order the list, the ranking's
// order kept inside one; what no filter takes is cut, with the field that refused the most.
func TestFilters_ApplyOrdersByTier(t *testing.T) {
	af := &animeFilters{mode: files.NotStatedSmart, filters: []files.Filter{
		{Name: "dual", Priority: 20, AudioLanguages: files.ValueSet{Match: []string{"en"}}},
		{Name: "1080p", Priority: 10, Resolutions: files.ValueSet{Match: []string{"1080p"}}},
	}}
	r720 := "720p"
	lowres := row("[X] Show - 01 (720p)", "50")
	lowres.Resolution = &r720
	in := []nyaa.TorrentResult{
		row("[SubsPlease] Show - 01 (1080p)", "50"),
		lowres,
		row("[Y] Show - 01 (1080p) [Dual-Audio]", "50"),
	}
	kept, cut := af.apply(in)
	if len(kept) != 2 || !strings.Contains(kept[0].Name, "Dual") || !strings.Contains(kept[1].Name, "SubsPlease") {
		t.Fatalf("kept = %v", kept)
	}
	if cut.count != 1 || cut.field != "audio_languages" {
		t.Errorf("cut = %+v: the best filter's field refused the 720p", cut)
	}
}

func TestFilters_SizePerEpisodeDividesAPack(t *testing.T) {
	af := &animeFilters{mode: files.NotStatedSmart}
	f := files.Filter{SizeGBPerEpisode: files.Range{Max: gb(2)}}
	pack := row("[X] Show 01-12 (1080p) [Batch]", "50")
	pack.IsBatch, pack.Size = true, 18<<30
	if got := af.refuses(&f, pack, episodesCovered(pack, false)); got != "" {
		t.Errorf("18 GiB over 12 episodes is 1.5 per episode, got %q", got)
	}
	pack.Size = 30 << 30
	if got := af.refuses(&f, pack, episodesCovered(pack, false)); got != "size_gb_per_episode" {
		t.Errorf("30 GiB over 12 is 2.5, got %q", got)
	}
}

// In the pass, an anime with filters takes nothing they refuse, and the report says filtered_out
// with the field (decisions/200).
func TestProcessAnimeEpisodes_FiltersRefuseEverything(t *testing.T) {
	withFilters(t, files.Filter{ID: "dual", Name: "Dual", AudioLanguages: files.ValueSet{Match: []string{"en"}}})
	anime := animeWithEpisodes(1, anilist.MediaStatusReleasing, true, anilist.MediaFormatTV)
	ep := 1
	single := []nyaa.TorrentResult{{Name: "[SubsPlease] Limits Test Anime - 01 (1080p)", MagnetLink: fakeMagnet(1), Seeders: "50", Episode: &ep}}
	searcher := searcherFor(nil, nil, single, nil)
	searcher.filters = filtersFor(limitsConfig(), anime.Media.Id, false)
	if searcher.filters == nil {
		t.Fatal("no filters for the test anime")
	}
	result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})
	if len(result.newEpisodes) != 0 {
		t.Fatalf("a refused release was downloaded: %+v", result.newEpisodes)
	}
	i := slices.IndexFunc(result.issues, func(is Issue) bool { return is.Code == IssueFilteredOut })
	if i < 0 || result.issues[i].Field != "audio_languages" || result.issues[i].Candidates != 1 {
		t.Fatalf("issues = %+v", result.issues)
	}
}

// A pack that covers the window keeps its episodes, even one whose own release is in a
// higher-priority filter: no second download of that episode (the user's choice, decisions/200).
func TestProcessAnimeEpisodes_PackKeepsItsEpisodesOverAHigherTierSingle(t *testing.T) {
	withFilters(t,
		files.Filter{ID: "dual", Name: "Dual", Priority: 20, AudioLanguages: files.ValueSet{Match: []string{"en"}}},
		files.Filter{ID: "any", Name: "Any", Priority: 0},
	)
	anime := animeWithEpisodes(2, anilist.MediaStatusFinished, true, "")
	r := "1080p"
	e1 := 1
	results := []nyaa.TorrentResult{
		{Name: "[P] Limits Test Anime 01-02 (1080p)", MagnetLink: fakeMagnet(1), Seeders: "50", Resolution: &r, IsBatch: true},
		{Name: "[D] Limits Test Anime - 01 (1080p) [Dual-Audio]", MagnetLink: fakeMagnet(2), Seeders: "50", Resolution: &r, Episode: &e1},
	}
	searcher := searcherFor(nil, results, nil, nil)
	searcher.filters = filtersFor(limitsConfig(), anime.Media.Id, false)
	result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})
	hashes := map[int]string{}
	for _, e := range result.newEpisodes {
		hashes[e.EpisodeNumber] = e.EpisodeHash
	}
	if !strings.HasSuffix(hashes[1], "0001") || !strings.HasSuffix(hashes[2], "0001") {
		t.Fatalf("both episodes must come from the pack: %v", hashes)
	}
}

// The pagination floor leaves a filter's seeders range out: the pages come sorted by seeders, so a
// row refused for too few has no better one further down (decisions/080).
func TestFilters_FloorIgnoresTheSeedersRange(t *testing.T) {
	af := &animeFilters{mode: files.NotStatedSmart, filters: []files.Filter{{Name: "busy", Seeders: files.Range{Min: gb(100)}}}}
	tr := row("[X] Show - 01 (1080p)", "5")
	if af.judge(tr, 1).ok {
		t.Fatal("5 seeders must fail a 100 minimum")
	}
	if !af.counts(tr) {
		t.Error("the floor must count it: only the seeders refused it")
	}
}

// An anime with filters holds for review only the unsure releases a filter takes.
func TestProcessAnimeEpisodes_HoldsOnlyWhatAFilterTakes(t *testing.T) {
	withFilters(t, files.Filter{ID: "dual", Name: "Dual", AudioLanguages: files.ValueSet{Match: []string{"en"}}})
	anime := animeWithEpisodes(1, anilist.MediaStatusReleasing, true, anilist.MediaFormatTV)
	ep := 1
	unsure := []nyaa.TorrentResult{
		{Name: "[A] Limits Test Anime re - 01 (1080p)", MagnetLink: fakeMagnet(1), Seeders: "50", Episode: &ep, Unsure: true},
		{Name: "[B] Limits Test Anime re - 01 (1080p) [Dual-Audio]", MagnetLink: fakeMagnet(2), Seeders: "50", Episode: &ep, Unsure: true},
	}
	searcher := searcherFor(nil, unsure, nil, nil)
	searcher.filters = filtersFor(limitsConfig(), anime.Media.Id, false)
	result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})
	if len(result.held) != 1 || !strings.Contains(result.held[0].Name, "Dual-Audio") {
		t.Fatalf("held = %+v, want the dual-audio release only", result.held)
	}
}

// A filters file that can't be read keeps the last good read: a broken file doesn't turn the
// filters off for a check.
func TestFilters_UnreadableStoreKeepsTheLastGoodRead(t *testing.T) {
	withFilters(t, files.Filter{ID: "dual", Name: "Dual", AudioLanguages: files.ValueSet{Match: []string{"en"}}})
	if af := filtersFor(&files.Config{}, 777, false); af == nil {
		t.Fatal("no filters before the file broke")
	}
	path := filepath.Join(t.TempDir(), "broken.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	SetFilterStore(files.NewFilterStore(path))
	if af := filtersFor(&files.Config{}, 777, false); af == nil || af.filters[0].ID != "dual" {
		t.Fatalf("a broken file must keep the last good read, got %+v", af)
	}
}

// A name that doesn't say its subtitle languages ("Multi-Subs") is judged by its Nyaa description's
// listing, up to maxDescriptionReads fetches per judging, the readings kept for the next one. A
// named language isn't read, and a page that can't be read leaves the name's reading
// (decisions/216).
func TestFilters_ReadTheDescriptionWhenTheNameDoesntSayTheLanguages(t *testing.T) {
	fetched := map[int]int{}
	defer nyaa.SetDescriptionFetcher(func(id int) (string, error) {
		fetched[id]++
		if id == 9 {
			return "", errors.New("timeout")
		}
		return "**Subtitles:** English, Portuguese (Brazil), Spanish", nil
	})()
	f := files.Filter{ID: "ptbr", Name: "PT-BR", Priority: 10, SubtitleLanguages: files.ValueSet{Match: []string{"pt-br"}}}
	af := &animeFilters{filters: []files.Filter{f}, mode: files.NotStatedSmart, subtitles: true}
	multi := func(id int) nyaa.TorrentResult {
		tr := row(fmt.Sprintf("[ToonsHub] Show S01E0%d 1080p CR WEB-DL (Multi-Subs)", id), "50")
		tr.DetailURL = fmt.Sprintf("https://nyaa.si/view/%d", id)
		return tr
	}
	named := row("[Grp] Show - 01 [1080p][ENG-Sub]", "50")
	named.DetailURL = "https://nyaa.si/view/77"
	results := []nyaa.TorrentResult{multi(9), multi(1), multi(2), multi(3), multi(4), named}

	kept, _ := af.apply(results)
	var names []string
	for _, tr := range kept {
		names = append(names, tr.Name)
	}
	// 9 fails to read, 1-3 list PT-BR; 4 is past the budget (9 spent one), the named one isn't read.
	if len(kept) != 3 || fetched[4] != 0 || fetched[77] != 0 || fetched[9] != 1 {
		t.Fatalf("kept %v, fetched %v", names, fetched)
	}
	// The next judging reads the next one and reuses the kept readings.
	if kept, _ = af.apply(results); len(kept) != 4 || fetched[1] != 1 || fetched[4] != 1 {
		t.Fatalf("second pass kept %d, fetched %v", len(kept), fetched)
	}
	// No reads for the pagination floor: only kept readings count.
	if !af.counts(multi(2)) {
		t.Error("a kept reading counts toward the floor")
	}
	// A raw, and an English-translated hardsub naming no language, aren't read; a Non-English one
	// naming none is.
	at := func(id int, name, category string) nyaa.TorrentResult {
		tr := row(name, "50")
		tr.DetailURL, tr.Category = fmt.Sprintf("https://nyaa.si/view/%d", id), category
		return tr
	}
	af.apply([]nyaa.TorrentResult{
		at(50, "[Raws] Show - 01 (BS11 1920x1080)", nyaa.CategoryRaw),
		at(51, "[Grp] Show - 01 [1080p][Hardsub]", nyaa.CategoryEnglish),
		at(52, "[Grp] Show - 01 [1080p]", nyaa.CategoryNonEnglish),
	})
	if fetched[50] != 0 || fetched[51] != 0 || fetched[52] != 1 {
		t.Errorf("fetched %v: want only the Non-English one", fetched)
	}
}
