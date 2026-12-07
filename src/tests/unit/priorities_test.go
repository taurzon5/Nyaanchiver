package unit

import (
	"encoding/json"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"slices"
	"strings"
	"testing"
)

func TestDefaultPriorities_AreNonEmpty(t *testing.T) {
	d := nyaa.DefaultPriorities()
	for _, family := range nyaa.Families {
		r := d.Family(family)
		if len(r.Fansubs) == 0 || len(r.CriteriaOrder) == 0 || len(r.Sources) == 0 {
			t.Fatalf("family %s must be populated: %+v", family, r)
		}
		if r.Fansubs[0] != "subsplease" {
			t.Fatalf("%s fansub order changed: got %s", family, r.Fansubs[0])
		}
	}
	if d.Resolutions[0] != "1080p" || d.Resolutions[1] != "720p" {
		t.Fatalf("resolution order changed: %v", d.Resolutions[:2])
	}
	if !slices.Equal(d.Families, []string{"bd", "web", "dvd_tv"}) {
		t.Fatalf("families = %v", d.Families)
	}
}

func TestSetPriorities_RestoreReturnsToDefault(t *testing.T) {
	restore := nyaa.SetPriorities(nyaa.Priorities{Web: nyaa.FamilyRanking{Fansubs: []string{"judas"}}})
	if nyaa.ActivePriorities().Web.Fansubs[0] != "judas" {
		t.Fatal("SetPriorities did not apply")
	}
	restore()
	if nyaa.ActivePriorities().Web.Fansubs[0] != "subsplease" {
		t.Fatal("restore did not return to default")
	}
}

func TestIgnoreList_FiltersConfiguredSubstrings(t *testing.T) {
	defer nyaa.SetPriorities(nyaa.Priorities{IgnoreList: []string{"[dub]"}})()
	if !nyaa.ShouldIgnore("[Group] Anime [Dub] 1080p") {
		t.Fatal("expected [Dub] to be ignored (case-insensitive)")
	}
	if nyaa.ShouldIgnore("[Group] Anime 1080p") {
		t.Fatal("expected non-dub release to pass")
	}
	defer nyaa.SetPriorities(nyaa.Priorities{IgnoreList: nil})()
	if nyaa.ShouldIgnore("[Dub] anything") {
		t.Fatal("empty ignore list must filter nothing")
	}
}

// With the default order, health comes before fansub — but it only decides when the two
// are in different health tiers.
func TestHealthTiers_BeatFansubAcrossTiers(t *testing.T) {
	r1080 := "1080p"
	results := []nyaa.TorrentResult{
		{Name: "[SubsPlease] Anime - 01 1080p", Resolution: &r1080, Seeders: "12"},
		{Name: "[Ember] Anime - 01 1080p", Resolution: &r1080, Seeders: "400"},
	}

	sorted := nyaa.SortTorrentResults(results)
	if !strings.Contains(sorted[0].Name, "Ember") {
		t.Fatalf("higher health tier must beat fansub, got %s", sorted[0].Name)
	}
}

func TestHealthTiers_SameTierLetsFansubDecide(t *testing.T) {
	r1080 := "1080p"
	// 150 and 300 are both in the 50+ tier: health ties and fansub decides.
	results := []nyaa.TorrentResult{
		{Name: "[Ember] Anime - 01 1080p", Resolution: &r1080, Seeders: "300"},
		{Name: "[SubsPlease] Anime - 01 1080p", Resolution: &r1080, Seeders: "150"},
	}

	sorted := nyaa.SortTorrentResults(results)
	if !strings.Contains(sorted[0].Name, "SubsPlease") {
		t.Fatalf("within the same tier fansub must decide, got %s", sorted[0].Name)
	}
}

func TestDefaultFamilyOrders(t *testing.T) {
	d := nyaa.DefaultPriorities()
	want := map[string][]string{
		"bd":     {"language", "health", "source", "codec", "fansub", "audio", "size"},
		"web":    {"language", "health", "source", "codec", "fansub", "size"},
		"dvd_tv": {"language", "health", "source", "codec", "fansub", "size"},
	}
	for family, order := range want {
		if got := d.Family(family).CriteriaOrder; !slices.Equal(got, order) {
			t.Errorf("%s criteria order = %v, want %v", family, got, order)
		}
	}
}

// Codec comes before fansub in a family's default order, so the codec list decides between two
// 1080p releases of the same health tier.
func TestCodec_DecidesBeforeFansub(t *testing.T) {
	p := nyaa.DefaultPriorities()
	p.Web.Codecs = []string{"h.264", "hevc"}
	defer nyaa.SetPriorities(p)()

	r1080 := "1080p"
	results := []nyaa.TorrentResult{
		{Name: "[Judas] Anime - 01 1080p x265", Resolution: &r1080, Seeders: "100"},
		{Name: "[Ember] Anime - 01 1080p x264", Resolution: &r1080, Seeders: "100"},
	}

	sorted := nyaa.SortTorrentResults(results)
	if !strings.Contains(sorted[0].Name, "Ember") {
		t.Fatalf("x264 at the top of the codec list must beat x265, got %s", sorted[0].Name)
	}
}

// A name without a codec tag (SubsPlease's pattern) must not lose because of that:
// priorityIndex treats an unknown token as the worst, and codec runs BEFORE fansub. Without
// the codecCompare guard SubsPlease would lose to any tagged x265.
func TestCodec_UntaggedNameIsNotPenalized(t *testing.T) {
	p := nyaa.DefaultPriorities()
	p.Web.Codecs = []string{"hevc", "h.264"}
	defer nyaa.SetPriorities(p)()

	r1080 := "1080p"
	results := []nyaa.TorrentResult{
		{Name: "[Judas] Anime - 01 (1080p) [x265]", Resolution: &r1080, Seeders: "100"},
		{Name: "[SubsPlease] Anime - 01 (1080p) [ABCD1234].mkv", Resolution: &r1080, Seeders: "100"},
	}

	sorted := nyaa.SortTorrentResults(results)
	if !strings.Contains(sorted[0].Name, "SubsPlease") {
		t.Fatalf("release without a codec tag must tie on codec and let fansub decide, got %s", sorted[0].Name)
	}
}

// The test that makes the "x264" bug class impossible: every token in the default lists
// must be something the extractor can return. "x265" sat in the codec list for years
// without ever matching anything, because extractCodec canonicalizes to "hevc" — inert
// config, invisible. Now it breaks CI.
func TestDefaultPriorities_TokensAreReachable(t *testing.T) {
	d := nyaa.DefaultPriorities()

	for _, family := range nyaa.Families {
		r := d.Family(family)
		for _, codec := range r.Codecs {
			got := strings.ToLower(nyaa.ExtractCodec("[Group] Anime - 01 [" + codec + "]"))
			if got != codec {
				t.Errorf("default codec %q is inert: extractCodec returns %q", codec, got)
			}
		}
		for _, source := range r.Sources {
			name := "[Group] Anime - 01 [" + source + "]"
			if got := strings.ToLower(nyaa.ExtractSource(name)); got != source {
				t.Errorf("default source %q is inert: ExtractSource returns %q", source, got)
			}
			if got := nyaa.ReleaseFamily(name); got != family {
				t.Errorf("source %q is in %s's list but reads as family %s", source, family, got)
			}
		}
	}
	for _, res := range d.Resolutions {
		got := strings.ToLower(nyaa.ExtractResolution("[Group] Anime - 01 (" + res + ")"))
		if got != res {
			t.Errorf("default resolution %q is inert: extractResolution returns %q", res, got)
		}
	}
}

func TestExtractSource_BracketBD(t *testing.T) {
	got := nyaa.ExtractSource("[Group] Anime S01 [BD] [1080p]")
	if got != "BD" {
		t.Fatalf("ExtractSource([BD]) = %q, want BD", got)
	}
}

func TestExtractSource_BareTVInTitleIsNotASource(t *testing.T) {
	got := nyaa.ExtractSource("[SubsPlease] Lucky Star (TV) - 01 (1080p)")
	if strings.EqualFold(got, "TV") {
		t.Fatalf("ExtractSource on (TV) format marker returned %q", got)
	}
}

func TestExtractSource_TVRipAndBracketTVStillMatch(t *testing.T) {
	if got := nyaa.ExtractSource("[Group] Anime 01 [TVRip]"); !strings.EqualFold(got, "TV") {
		t.Fatalf("TVRip → TV, got %q", got)
	}
	if got := nyaa.ExtractSource("[Group] Anime 01 [TV]"); !strings.EqualFold(got, "TV") {
		t.Fatalf("[TV] → TV, got %q", got)
	}
}

func TestExtractSource_SpecificBDPatternsStillWin(t *testing.T) {
	if got := nyaa.ExtractSource("[Group] Anime [BDRip] [1080p]"); !strings.EqualFold(got, "BDRip") {
		t.Fatalf("BDRip must win over bare BD, got %q", got)
	}
	if got := nyaa.ExtractSource("[Group] Anime [BDRemux] [1080p]"); !strings.EqualFold(got, "BDRemux") {
		t.Fatalf("BDRemux must win over bare BD, got %q", got)
	}
}

func TestExtractSource_RemuxWithASpaceIsARemux(t *testing.T) {
	for _, name := range []string{
		"[NAN0] Demon Slayer: Kimetsu no Yaiba Season 2 (BD Remux 1080p x264 8-bit FLAC) [Dual Audio]",
		"[Group] Anime [BD-Remux 1080p]",
		"[Group] Anime (Blu-ray Remux 1080p)",
	} {
		if got := nyaa.ExtractSource(name); got != "BDRemux" {
			t.Errorf("ExtractSource(%q) = %q, want BDRemux", name, got)
		}
	}
}

func TestSourceCompare_UntaggedTiesWEBDL(t *testing.T) {
	r1080 := "1080p"
	results := []nyaa.TorrentResult{
		{Name: "[SubsPlease] Anime - 07 (1080p)", Resolution: &r1080, Seeders: "100"},
		{Name: "[Erai-raws] Anime - 07 (1080p) WEB-DL", Resolution: &r1080, Seeders: "100"},
	}
	sorted := nyaa.SortTorrentResults(results)
	if !strings.Contains(sorted[0].Name, "SubsPlease") {
		t.Fatalf("untagged must tie WEB-DL on source and let fansub decide, got %s", sorted[0].Name)
	}
}

// Source ranks every release, airing episodes included (decisions/195): an untagged weekly
// episode is WEB, and the BD family comes first by default.
func TestFamily_BDBeatsUntaggedWEBForAnEpisode(t *testing.T) {
	r1080 := "1080p"
	results := []nyaa.TorrentResult{
		{Name: "[SubsPlease] Anime - 07 (1080p)", Resolution: &r1080, Seeders: "100"},
		{Name: "[Group] Anime - 07 [BD] [1080p]", Resolution: &r1080, Seeders: "100"},
	}
	sorted := nyaa.SortTorrentResults(results)
	if !strings.Contains(sorted[0].Name, "[BD]") {
		t.Fatalf("untagged WEB must lose to [BD], got %s", sorted[0].Name)
	}
}

// The family decides before health: health is inside a family's own ranking (decisions/195).
func TestFamily_DecidesBeforeHealth(t *testing.T) {
	r1080 := "1080p"
	results := []nyaa.TorrentResult{
		{Name: "[SubsPlease] Anime (1080p) WEB-DL", Resolution: &r1080, Seeders: "80"},
		{Name: "[Group] Anime [BD] [1080p] FLAC", Resolution: &r1080, Seeders: "12"},
	}
	if sorted := nyaa.SortTorrentResults(results); !strings.Contains(sorted[0].Name, "[BD]") {
		t.Fatalf("the BD family must beat a healthier WEB, got %s", sorted[0].Name)
	}
	p := nyaa.DefaultPriorities()
	p.Families = []string{"web", "bd", "dvd_tv"}
	if sorted := nyaa.SortTorrentResultsBy(p, results); !strings.Contains(sorted[0].Name, "WEB-DL") {
		t.Fatalf("with WEB first in the families, WEB must win, got %s", sorted[0].Name)
	}
}

// Resolution compares every release before the family: a 1080p WEB beats a 720p BD.
func TestFamily_ResolutionComesFirst(t *testing.T) {
	r1080, r720 := "1080p", "720p"
	results := []nyaa.TorrentResult{
		{Name: "[Group] Anime [BD] [720p]", Resolution: &r720, Seeders: "200"},
		{Name: "[SubsPlease] Anime (1080p) WEB-DL", Resolution: &r1080, Seeders: "200"},
	}
	sorted := nyaa.SortTorrentResults(results)
	if !strings.Contains(sorted[0].Name, "WEB-DL") {
		t.Fatalf("1080p WEB must beat 720p BD, got %s", sorted[0].Name)
	}
}

func TestFamily_UncensoredFirst(t *testing.T) {
	r1080 := "1080p"
	results := []nyaa.TorrentResult{
		{Name: "[Group] Anime (1080p) WEB-DL uncensored", Resolution: &r1080, Seeders: "8"},
		{Name: "[Group] Anime [BD] (1080p)", Resolution: &r1080, Seeders: "80"},
	}
	sorted := nyaa.SortTorrentResults(results)
	if !strings.Contains(strings.ToLower(sorted[0].Name), "uncensored") {
		t.Fatalf("uncensored must win across families, got %s", sorted[0].Name)
	}
}

// Each family's ranking is its own: audio ranks BD releases by default and is left out of WEB.
func TestFamily_EachRanksWithItsOwnLists(t *testing.T) {
	r1080 := "1080p"
	bd := []nyaa.TorrentResult{
		{Name: "[Kametsu] Anime [BD 1080p] AAC", Resolution: &r1080, Seeders: "100"},
		{Name: "[Kametsu] Anime [BD 1080p] FLAC", Resolution: &r1080, Seeders: "100"},
	}
	if sorted := nyaa.SortTorrentResults(bd); !strings.Contains(sorted[0].Name, "FLAC") {
		t.Fatalf("audio must rank BD releases, got %s", sorted[0].Name)
	}
	web := []nyaa.TorrentResult{
		{Name: "[Kametsu] Anime (1080p) WEB-DL AAC", Resolution: &r1080, Seeders: "100"},
		{Name: "[Kametsu] Anime (1080p) WEB-DL FLAC", Resolution: &r1080, Seeders: "100"},
	}
	if sorted := nyaa.SortTorrentResults(web); sorted[0].Name != web[0].Name {
		t.Fatalf("audio is not in WEB's default ranking: the order must stay, got %s", sorted[0].Name)
	}
	p := nyaa.DefaultPriorities()
	p.BD.Fansubs = []string{"judas", "subsplease"}
	pair := []nyaa.TorrentResult{
		{Name: "[SubsPlease] Anime [BD] (1080p)", Resolution: &r1080, Seeders: "100"},
		{Name: "[Judas] Anime [BD] (1080p)", Resolution: &r1080, Seeders: "100"},
	}
	if sorted := nyaa.SortTorrentResultsBy(p, pair); !strings.Contains(sorted[0].Name, "Judas") {
		t.Fatalf("BD's own fansub list must decide BD releases, got %s", sorted[0].Name)
	}
}

func TestFamily_DVDAndTVHaveTheirOwn(t *testing.T) {
	for name, want := range map[string]string{
		"[Group] Anime [DVD]":     "dvd_tv",
		"[Group] Anime [TVRip]":   "dvd_tv",
		"[Group] Anime HDTV":      "dvd_tv",
		"[Group] Anime [BDRip]":   "bd",
		"[Group] Anime WEBRip":    "web",
		"[SubsPlease] Anime - 01": "web",
		"[Group] Anime [BDRemux]": "bd",
	} {
		if got := nyaa.ReleaseFamily(name); got != want {
			t.Errorf("ReleaseFamily(%q) = %s, want %s", name, got, want)
		}
	}
}

// An old one-ranking file (config.json, queues.json, a `priorities set` dump) becomes the
// families: its criteria order without uncensored and resolution, audio kept only in BD, its sources
// split per family and the family order from where each first appears (decisions/195).
func TestPriorities_LegacyJSONBecomesTheFamilies(t *testing.T) {
	p := nyaa.DefaultPriorities()
	legacy := `{"criteria_order":["uncensored","resolution","fansub","health","source","audio","size"],
		"fansubs":["judas"],"resolutions":["720p","1080p"],"sources":["web-dl","bd","dvd","webrip"],
		"codecs":["hevc"],"audio":["opus"],"ignore_list":["[x]"]}`
	if err := json.Unmarshal([]byte(legacy), &p); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Families, []string{"web", "bd", "dvd_tv"}) {
		t.Errorf("families = %v", p.Families)
	}
	if !slices.Equal(p.BD.CriteriaOrder, []string{"fansub", "health", "source", "audio", "size"}) {
		t.Errorf("bd order = %v", p.BD.CriteriaOrder)
	}
	if !slices.Equal(p.Web.CriteriaOrder, []string{"fansub", "health", "source", "size"}) {
		t.Errorf("web order = %v", p.Web.CriteriaOrder)
	}
	if !slices.Equal(p.Web.Sources, []string{"web-dl", "webrip"}) || !slices.Equal(p.BD.Sources, []string{"bd"}) || !slices.Equal(p.DVDTV.Sources, []string{"dvd"}) {
		t.Errorf("sources web %v bd %v dvd_tv %v", p.Web.Sources, p.BD.Sources, p.DVDTV.Sources)
	}
	for _, family := range nyaa.Families {
		r := p.Family(family)
		if !slices.Equal(r.Fansubs, []string{"judas"}) || !slices.Equal(r.Codecs, []string{"hevc"}) || !slices.Equal(r.Audio, []string{"opus"}) {
			t.Errorf("%s lists = %+v", family, r)
		}
	}
	if !slices.Equal(p.Resolutions, []string{"720p", "1080p"}) || !slices.Equal(p.IgnoreList, []string{"[x]"}) {
		t.Errorf("shared lists = %v %v", p.Resolutions, p.IgnoreList)
	}
}

// A partial body merges: a family list it names replaces that family's alone, an old flat key
// replaces the list in every family, and what it leaves out keeps its value.
func TestPriorities_PartialJSONMerges(t *testing.T) {
	p := nyaa.DefaultPriorities()
	if err := json.Unmarshal([]byte(`{"bd":{"fansubs":["kametsu"]}}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.BD.Fansubs[0] != "kametsu" || p.Web.Fansubs[0] != "subsplease" || len(p.BD.Codecs) == 0 {
		t.Fatalf("bd %+v web %+v", p.BD, p.Web)
	}
	if err := json.Unmarshal([]byte(`{"codecs":["av1"]}`), &p); err != nil {
		t.Fatal(err)
	}
	for _, family := range nyaa.Families {
		if c := p.Family(family).Codecs; !slices.Equal(c, []string{"av1"}) {
			t.Errorf("%s codecs = %v", family, c)
		}
	}
	if p.BD.Fansubs[0] != "kametsu" {
		t.Errorf("a flat codecs key must leave fansubs alone, bd fansubs = %v", p.BD.Fansubs)
	}
}

func TestExtractResolution_Canonicalizes(t *testing.T) {
	cases := map[string]string{
		"[Group] Anime - 01 [4K]":        "2160p",
		"[Group] Anime - 01 [UHD]":       "2160p",
		"[Group] Anime - 01 [2160p]":     "2160p",
		"[Group] Anime - 01 [1920x1080]": "1080p",
		"[Group] Anime - 01 [FHD]":       "1080p",
		"[Group] Anime - 01 [1080p]":     "1080p",
		"[Group] Anime - 01 [HD]":        "720p",
	}
	for name, want := range cases {
		if got := nyaa.ExtractResolution(name); got != want {
			t.Errorf("ExtractResolution(%q) = %q, want %q", name, got, want)
		}
	}
}

// Older groups join every word with underscores, and `\b` counts `_` as a word character, so
// "_720p_" and "(BD_" used to match nothing. The extractors read `_` as a space.
func TestExtractors_ReadUnderscoreJoinedNames(t *testing.T) {
	name := "(Hi10)_Gosick_-_01_(BD_720p_AAC)"
	if got := nyaa.ExtractResolution(name); got != "720p" {
		t.Errorf("ExtractResolution(%q) = %q, want 720p", name, got)
	}
	if got := nyaa.ExtractSource(name); got != "BD" {
		t.Errorf("ExtractSource(%q) = %q, want BD", name, got)
	}
	if got := nyaa.ExtractCodec("[Group]_Show_-_01_[1080p_WEB-DL_AVC_AAC]"); got != "H.264" {
		t.Errorf("ExtractCodec of an underscore AVC name = %q, want H.264", got)
	}
}

// A release's audio language: Japanese and English both read as dual, a dub alone as English, and a
// name with no audio marker as the Japanese original (decisions/233).
func TestReleaseLanguage(t *testing.T) {
	cases := map[string]string{
		"[Judas] Kimi no Na wa [BD 1080p][HEVC x265 10bit][Dual-Audio][Multi-Subs]": nyaa.LanguageDual,
		"Anime S01E01 1080p CR WEB-DL DUAL AAC2.0 H.264-VARYG":                      nyaa.LanguageDual,
		"Anime S01E01 1080p WEB-DL MULTi H.264":                                     nyaa.LanguageDual,
		"[Group] Anime - 01 [1080p][English Dub]":                                   nyaa.LanguageEN,
		"[SubsPlease] Anime - 01 (1080p) [ABCD1234].mkv":                            nyaa.LanguageJA,
		"[Erai-raws] Anime - 01 [1080p CR WEB-DL AVC AAC][MultiSub][559D3649]":      nyaa.LanguageJA,
		"[Group] Anime - 01 [1080p][JPN]":                                           nyaa.LanguageJA,
		// A dub tag that lists Japanese is dual; a DUAL tag that lists Portuguese isn't English.
		"[TekkenQ8] Your Name. (2016) [BD 1080p] [Dub - Japanese , English , Arabic]": nyaa.LanguageDual,
		"[Anitsu] Dungeon Meshi S01E01 [BD 1080p] [DUAL JPN PT-BR] [SUB PT-BR ENG]":   nyaa.LanguageJA,
	}
	for name, want := range cases {
		if got := nyaa.ReleaseLanguage(name); got != want {
			t.Errorf("%s: language = %q, want %q", name, got, want)
		}
	}
}

// The language list decides first in a family: dual audio beats the Japanese original even with
// fewer seeders and a lower-placed group, and an English dub sits between them. Out of the criteria
// order, it decides nothing.
func TestLanguageCriterion(t *testing.T) {
	r1080 := "1080p"
	results := []nyaa.TorrentResult{
		{Name: "[SubsPlease] Anime - 01 (1080p)", Resolution: &r1080, Seeders: "900"},
		{Name: "[Group] Anime - 01 [1080p][English Dub]", Resolution: &r1080, Seeders: "60"},
		{Name: "[Yameii] Anime - 01 [1080p][Dual-Audio]", Resolution: &r1080, Seeders: "5"},
	}
	p := nyaa.DefaultPriorities()
	p.IgnoreList = nil
	sorted := nyaa.SortTorrentResultsBy(p, results)
	if !strings.Contains(sorted[0].Name, "Yameii") || !strings.Contains(sorted[1].Name, "English Dub") {
		t.Fatalf("order = %s, %s, %s; want dual, en, ja", sorted[0].Name, sorted[1].Name, sorted[2].Name)
	}
	p.Web.Languages = []string{"ja", "dual", "en"}
	if sorted := nyaa.SortTorrentResultsBy(p, results); !strings.Contains(sorted[0].Name, "SubsPlease") {
		t.Errorf("ja first in the list: got %s", sorted[0].Name)
	}
	p.Web.CriteriaOrder = slices.DeleteFunc(slices.Clone(p.Web.CriteriaOrder), func(c string) bool { return c == "language" })
	if sorted := nyaa.SortTorrentResultsBy(p, results); !strings.Contains(sorted[0].Name, "SubsPlease") {
		t.Errorf("language left out: health should decide, got %s", sorted[0].Name)
	}
}

// A ranking stored before the language criterion gets it first in each family, once: a family whose
// stored object has "languages" is left as saved, so unticking the criterion sticks (decisions/233).
func TestUpgradeLanguage(t *testing.T) {
	var p nyaa.Priorities
	stored := `{"bd":{"criteria_order":["health","source"]},"web":{"criteria_order":["fansub"],"languages":["ja"]}}`
	if err := json.Unmarshal([]byte(stored), &p); err != nil {
		t.Fatal(err)
	}
	if !nyaa.UpgradeLanguage(&p, []byte(stored)) {
		t.Fatal("a ranking stored before the criterion was not upgraded")
	}
	if !slices.Equal(p.BD.CriteriaOrder, []string{"language", "health", "source"}) || !slices.Equal(p.BD.Languages, nyaa.DefaultLanguages) {
		t.Errorf("bd = %v %v", p.BD.CriteriaOrder, p.BD.Languages)
	}
	if !slices.Equal(p.Web.CriteriaOrder, []string{"fansub"}) || !slices.Equal(p.Web.Languages, []string{"ja"}) {
		t.Errorf("web, saved with languages, was touched: %v %v", p.Web.CriteriaOrder, p.Web.Languages)
	}
	if !slices.Equal(p.DVDTV.CriteriaOrder, []string{"language"}) {
		t.Errorf("dvd_tv, left out of the stored ranking, = %v", p.DVDTV.CriteriaOrder)
	}
	if nyaa.UpgradeLanguage(&p, []byte(stored)) {
		t.Error("a second upgrade changed something")
	}
	d := nyaa.DefaultPriorities()
	if nyaa.UpgradeLanguage(&d, nil) || nyaa.UpgradeLanguage(&d, []byte("null")) || nyaa.UpgradeLanguage(nil, []byte(stored)) {
		t.Error("nothing stored must change nothing")
	}
}

// A hand-edited config.json with its keys in other capitals decodes them all the same (Go matches
// keys case-insensitively), so the upgrade reads them the same way: a family saved with its
// languages keeps its criteria (decisions/233).
func TestUpgradeLanguageMatchesKeysAsTheDecoderDoes(t *testing.T) {
	stored := `{"BD":{"Criteria_Order":["health"],"Languages":["ja"]},"Web":{"criteria_order":["fansub"],"LANGUAGES":["en"]},"dvd_tv":{"criteria_order":["size"],"languages":["dual"]}}`
	var p nyaa.Priorities
	if err := json.Unmarshal([]byte(stored), &p); err != nil {
		t.Fatal(err)
	}
	if nyaa.UpgradeLanguage(&p, []byte(stored)) {
		t.Errorf("families saved with their languages were upgraded: bd %v, web %v", p.BD.CriteriaOrder, p.Web.CriteriaOrder)
	}
	if !slices.Equal(p.BD.CriteriaOrder, []string{"health"}) || !slices.Equal(p.Web.CriteriaOrder, []string{"fansub"}) {
		t.Errorf("bd %v, web %v: want them as saved", p.BD.CriteriaOrder, p.Web.CriteriaOrder)
	}
}

// Size ranks every pair the resolution criterion ties, so the pick doesn't depend on the order the
// releases came in. It used to compare sizes only between two equal resolution strings: an unread
// resolution ("") and an unlisted one ("540p") tie on resolution, the "" pair compared sizes and the
// mixed pairs tied, and the stable sort settled that circle by input order (decisions/252).
func TestSize_RanksEveryPairTheResolutionTies(t *testing.T) {
	unread, unlisted := "", "540p"
	const gib = int64(1) << 30
	releases := []nyaa.TorrentResult{
		{Name: "[SubsPlease] Anime - 01 [A1B2C3D4].mkv", Resolution: &unread, Seeders: "100", Size: 1 * gib},
		{Name: "[SubsPlease] Anime - 01 (540p) [A1B2C3D4].mkv", Resolution: &unlisted, Seeders: "100", Size: 3 * gib},
		{Name: "[SubsPlease] Anime - 01 [E5F6A7B8].mkv", Resolution: &unread, Seeders: "100", Size: 2 * gib},
	}
	orders := [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	for _, order := range orders {
		in := make([]nyaa.TorrentResult, 0, len(order))
		for _, i := range order {
			in = append(in, releases[i])
		}
		sorted := nyaa.SortTorrentResults(in)
		var sizes []int64
		for _, r := range sorted {
			sizes = append(sizes, r.Size/gib)
		}
		if !slices.Equal(sizes, []int64{1, 2, 3}) {
			t.Errorf("input order %v sorted by size to %v GiB, want [1 2 3]", order, sizes)
		}
	}

	// A size that couldn't be read (0) comes after every read one instead of passing for the
	// smallest.
	unreadSize := nyaa.TorrentResult{Name: "[SubsPlease] Anime - 01 [C9D0E1F2].mkv", Resolution: &unread, Seeders: "100"}
	for _, in := range [][]nyaa.TorrentResult{{unreadSize, releases[2]}, {releases[2], unreadSize}} {
		if sorted := nyaa.SortTorrentResults(in); sorted[0].Size != 2*gib {
			t.Errorf("an unread size must rank after a read one, got %q first", sorted[0].Name)
		}
	}
}
