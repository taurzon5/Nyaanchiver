package nyaa

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
)

// The source families (decisions/195): every release belongs to one by its source, and each has a
// ranking of its own. An untagged release is WEB-DL (decisions/107).
const (
	FamilyBD    = "bd"
	FamilyWeb   = "web"
	FamilyDVDTV = "dvd_tv"
)

// Families are the family keys, in the default order.
var Families = []string{FamilyBD, FamilyWeb, FamilyDVDTV}

// familySources are the canonical sources (the Release vocabulary) of each family.
var familySources = map[string][]string{
	FamilyBD:    {"bdremux", "bd", "bdrip"},
	FamilyWeb:   {"web-dl", "webrip"},
	FamilyDVDTV: {"tv", "dvd", "hdtv"},
}

// FamilyCriteria are the criteria a family's ranking can order. Uncensored and resolution are not
// among them: they compare every release before the family does (decisions/195).
var FamilyCriteria = []string{"language", "health", "source", "codec", "fansub", "audio", "size"}

// The audio language of a release, the language list's vocabulary (decisions/233): Japanese and
// English both (Dual Audio, DUAL, MULTi, or an audio tag naming both), English without Japanese (an
// English dub), or anything else, the Japanese original most anime releases are included.
const (
	LanguageDual = "dual"
	LanguageEN   = "en"
	LanguageJA   = "ja"
)

// DefaultLanguages is the language list a ranking starts with: dual audio first, then an English
// dub, then the Japanese original (the user's order, 2026-12-06).
var DefaultLanguages = []string{LanguageDual, LanguageEN, LanguageJA}

// FamilyRanking is how one source family orders its releases: its own criteria order and its own
// lists. A list's index is its priority (lower = better); a token missing from a list is the worst.
type FamilyRanking struct {
	// CriteriaOrder is the order the family's criteria apply in: language, health, source, codec,
	// fansub, audio, size. A criterion left out doesn't count.
	CriteriaOrder []string `json:"criteria_order"`
	// Sources orders the family's own sources (bdremux, bd, bdrip in BD).
	Sources []string `json:"sources"`
	Fansubs []string `json:"fansubs"`
	Codecs  []string `json:"codecs"`
	Audio   []string `json:"audio"`
	// Languages orders the audio languages: dual, en, ja (decisions/233).
	Languages []string `json:"languages"`
}

// Priorities is a ranking: what every release is compared by first, the order of the source
// families, and each family's own ranking (decisions/195). A release is compared by uncensored,
// then resolution (one shared list), then its family's place in Families; two releases of the same
// family are then ordered by that family's ranking.
type Priorities struct {
	Resolutions []string `json:"resolutions"`
	// Families orders the source families: bd, web, dvd_tv.
	Families []string      `json:"families"`
	BD       FamilyRanking `json:"bd"`
	Web      FamilyRanking `json:"web"`
	DVDTV    FamilyRanking `json:"dvd_tv"`
	// IgnoreList: substrings (case-insensitive) that discard the release outright. Shared by every
	// queue (decisions/164).
	IgnoreList []string `json:"ignore_list"`
}

// Family is the ranking of family (one of Families); nil for an unknown key.
func (p *Priorities) Family(family string) *FamilyRanking {
	switch family {
	case FamilyBD:
		return &p.BD
	case FamilyWeb:
		return &p.Web
	case FamilyDVDTV:
		return &p.DVDTV
	}
	return nil
}

// legacyPriorities is the ranking before the families (one criteria order and one list of each kind
// for every release). config.json, the queues table and an old `priorities set` file still carry it.
type legacyPriorities struct {
	CriteriaOrder []string `json:"criteria_order"`
	Fansubs       []string `json:"fansubs"`
	Sources       []string `json:"sources"`
	Codecs        []string `json:"codecs"`
	Audio         []string `json:"audio"`
}

// UnmarshalJSON decodes over p, so a list the JSON leaves out keeps its value (the partial PUTs,
// decisions/161, and LoadConfigs over the defaults). The old one-ranking keys are read too and
// applied to every family first (decisions/195): its criteria order without uncensored and
// resolution, which now come first for every release, and without audio in WEB and DVD/TV, where
// audio never counted for episodes; its sources split into the families' own lists, the family
// order taken from where each family first appears. The new keys then apply on top.
func (p *Priorities) UnmarshalJSON(data []byte) error {
	var legacy legacyPriorities
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	p.applyLegacy(legacy)
	type plain Priorities
	return json.Unmarshal(data, (*plain)(p))
}

func (p *Priorities) applyLegacy(l legacyPriorities) {
	if l.CriteriaOrder != nil {
		for _, family := range Families {
			order := make([]string, 0, len(l.CriteriaOrder))
			for _, c := range l.CriteriaOrder {
				if c == "uncensored" || c == "resolution" || (c == "audio" && family != FamilyBD) {
					continue
				}
				order = append(order, c)
			}
			p.Family(family).CriteriaOrder = order
		}
	}
	for _, family := range Families {
		r := p.Family(family)
		if l.Fansubs != nil {
			r.Fansubs = slices.Clone(l.Fansubs)
		}
		if l.Codecs != nil {
			r.Codecs = slices.Clone(l.Codecs)
		}
		if l.Audio != nil {
			r.Audio = slices.Clone(l.Audio)
		}
	}
	if l.Sources != nil {
		var order []string
		for _, s := range l.Sources {
			if family := sourceFamily(s); !slices.Contains(order, family) {
				order = append(order, family)
			}
		}
		for _, family := range Families {
			if !slices.Contains(order, family) {
				order = append(order, family)
			}
			var own []string
			for _, s := range l.Sources {
				if sourceFamily(s) == family {
					own = append(own, strings.ToLower(s))
				}
			}
			p.Family(family).Sources = own
		}
		p.Families = order
	}
}

// DefaultPriorities faithfully reproduces the original hardcoded maps/regexes.
// All lowercase (the lookup compares against lowercase tokens).
func DefaultPriorities() Priorities {
	// health comes before fansub: it was 7th of 8 in a lexicographic sort and was never reached
	// (resolution/fansub decided first), so a torrent with 12 seeders beat one with 400 for being
	// from a better-placed fansub.
	fansubs := []string{
		"subsplease", "erai-raws", "judas", "toonshub", "asw",
		"ember", "hd-zone", "kamig", "remix", "aniverse", "dub", "raw",
	}
	// H.264 first: plays directly on any player, no server-side transcode (which burns the subtitle
	// into the video and desyncs it). Whoever prefers a smaller file switches via the preset on the
	// priorities screen. "x265"/"x264" don't go in because ExtractCodec already canonicalizes them to
	// "hevc"/"h.264" — they would be inert tokens.
	codecs := []string{"h.264", "hevc", "av1", "xvid"}
	audio := []string{"flac", "dts-hd", "truehd", "ddp", "dts", "aac", "ac3", "mp3"}
	family := func(order, sources []string) FamilyRanking {
		return FamilyRanking{
			CriteriaOrder: order,
			Sources:       sources,
			Fansubs:       slices.Clone(fansubs),
			Codecs:        slices.Clone(codecs),
			Audio:         slices.Clone(audio),
			Languages:     slices.Clone(DefaultLanguages),
		}
	}
	return Priorities{
		// Only the canonical tokens ExtractResolution can return: "4k"/"uhd" become "2160p", "fhd"
		// becomes "1080p", "hd" becomes "720p". 4K below 720p is deliberate — 4K anime is almost
		// always an upscale of a 1080p master.
		Resolutions: []string{"1080p", "720p", "1440p", "2160p", "480p"},
		Families:    slices.Clone(Families),
		// The BD encodes before BDRemux, the untouched bitstream from the disc: a remux of a season is
		// tens of GiB for what an encode gives in a few (the user's choice, decisions/195). Audio ranks
		// BD only: it is where the tracks differ (FLAC), the place it had before the families. The
		// audio language comes first in every family, before health (the user's choice, decisions/233).
		BD:         family([]string{"language", "health", "source", "codec", "fansub", "audio", "size"}, []string{"bd", "bdrip", "bdremux"}),
		Web:        family([]string{"language", "health", "source", "codec", "fansub", "size"}, []string{"web-dl", "webrip"}),
		DVDTV:      family([]string{"language", "health", "source", "codec", "fansub", "size"}, []string{"tv", "dvd", "hdtv"}),
		IgnoreList: []string{"[dub]", "[raw]", "[hardcoded]", "[hc]", "re-encode"},
	}
}

// active holds the priorities in use. Initialized with the defaults in package
// init so the sort functions work even without SetPriorities (e.g. tests that
// call SortTorrentResults directly).
var active atomic.Pointer[Priorities]

func init() {
	d := DefaultPriorities()
	active.Store(&d)
}

// ActivePriorities returns the priorities in use (never nil).
func ActivePriorities() Priorities { return *active.Load() }

// SetPriorities applies new priorities and returns a function that restores the
// previous value (same pattern as MockNyaaHttpGet — avoids leaking global state in tests).
func SetPriorities(p Priorities) (restore func()) {
	prev := active.Load()
	active.Store(&p)
	return func() { active.Store(prev) }
}

// priorityIndex returns the index of token (lowercase) in list, or len(list)
// (worst) if missing. token is compared in lowercase.
func priorityIndex(list []string, token string) int {
	t := strings.ToLower(token)
	for i, v := range list {
		if v == t {
			return i
		}
	}
	return len(list)
}

// ShouldIgnore reports whether the release should be discarded for matching some
// item (substring, case-insensitive) of the active IgnoreList.
func ShouldIgnore(torrentName string) bool {
	nameLower := strings.ToLower(torrentName)
	for _, pat := range ActivePriorities().IgnoreList {
		if pat != "" && strings.Contains(nameLower, strings.ToLower(pat)) {
			return true
		}
	}
	return false
}

// familyCompare maps a family criterion → comparator (a better than b ⇒ <0), with the family's
// ranking r.
var familyCompare = map[string]func(r *FamilyRanking, a, b TorrentResult) int{
	"fansub": func(r *FamilyRanking, a, b TorrentResult) int {
		return fansubPriority(r.Fansubs, a.Name) - fansubPriority(r.Fansubs, b.Name)
	},
	"source": func(r *FamilyRanking, a, b TorrentResult) int {
		return priorityIndex(r.Sources, releaseSource(a.Name)) - priorityIndex(r.Sources, releaseSource(b.Name))
	},
	"codec": codecCompare,
	"audio": func(r *FamilyRanking, a, b TorrentResult) int {
		return priorityIndex(r.Audio, extractAudio(a.Name)) - priorityIndex(r.Audio, extractAudio(b.Name))
	},
	"language": func(r *FamilyRanking, a, b TorrentResult) int {
		return priorityIndex(r.Languages, ReleaseLanguage(a.Name)) - priorityIndex(r.Languages, ReleaseLanguage(b.Name))
	},
	"health": func(_ *FamilyRanking, a, b TorrentResult) int { return healthTier(b) - healthTier(a) }, // higher tier is better
	"size":   func(_ *FamilyRanking, a, b TorrentResult) int { return sizeCompare(a, b) },
}

// healthTierFloors are the floors of the health tiers: seeders 0–9 / 10–49 / 50+ ⇒ tier
// 0..2. min_seeders (default 3) already dropped 0–2, so 10 is the first split among
// survivors. 50 vs 5000 is the same download on a home connection (decisions/107).
var healthTierFloors = []int{10, 50}

// healthTier returns the torrent's health tier (higher = healthier).
//
// The criterion compares TIER, not the raw score, because the sort is lexicographic: with
// the raw score any 1-seeder difference already decided and no criterion after health was
// consulted. Comparing tier makes 400 seeders beat 12 and makes 150 vs 300 tie, leaving the
// next criterion (fansub) to decide — which is the intended behavior.
//
// A fixed tier instead of a ratio (e.g. "tie unless one has 2x the other") on purpose:
// ratio is not transitive (100 ~ 150 ~ 220, but 100 < 220) and sort.SliceStable with an
// intransitive comparator returns an arbitrary order.
func healthTier(r TorrentResult) int {
	seeders := ParseSeeders(r.Seeders)
	tier := 0
	for _, floor := range healthTierFloors {
		if seeders >= floor {
			tier++
		}
	}
	return tier
}

func boolBetter(a, b bool) int {
	if a == b {
		return 0
	}
	if a {
		return -1
	}
	return 1
}

// codecCompare breaks ties by codec. A name without a tag ("[SubsPlease] Anime - 07 (1080p)
// [HASH].mkv" doesn't say H.264 anywhere) ranks as the family's first codec instead of going to the
// end: priorityIndex treats an unknown token as worst, and every untagged release would lose to any
// tagged x265, the opposite of what the codec list configures. Data that couldn't be read is no
// reason to punish the release (decisions/069). It ranks as a codec, not as a tie with every codec:
// that tie was not transitive (HEVC ties untagged, untagged ties H.264, H.264 beats HEVC), and the
// stable sort then settled the circle by the order Nyaa returned the releases in.
func codecCompare(r *FamilyRanking, a, b TorrentResult) int {
	return codecRank(r, a) - codecRank(r, b)
}

// codecRank is t's place in the family's codec list: an untagged name takes the first place.
func codecRank(r *FamilyRanking, t TorrentResult) int {
	c := ExtractCodec(t.Name)
	if c == "" {
		return 0
	}
	return priorityIndex(r.Codecs, c)
}

// resCompare: both with a resolution → by index; whoever has a resolution beats whoever is nil;
// both nil → tie.
func resCompare(p *Priorities, a, b TorrentResult) int {
	switch {
	case a.Resolution != nil && b.Resolution != nil:
		return resolutionPriority(p, *a.Resolution) - resolutionPriority(p, *b.Resolution)
	case a.Resolution != nil:
		return -1
	case b.Resolution != nil:
		return 1
	default:
		return 0
	}
}

// sizeCompare: smaller is better. It needs no resolution check of its own: resolution compares
// first (compareReleases), so two releases reaching size rank the same there. Checking the
// resolution strings again made the criterion intransitive between resolutions the list ranks
// alike (an unread "" and an unlisted "540p"), and the pick then hung on input order. A size that
// couldn't be read (0) comes after every read one: it can't be shown smaller, and calling it a tie
// would break the order again (decisions/252).
func sizeCompare(a, b TorrentResult) int {
	if aRead, bRead := a.Size > 0, b.Size > 0; !aRead || !bRead {
		return boolBetter(aRead, bRead)
	}
	switch {
	case a.Size < b.Size:
		return -1
	case a.Size > b.Size:
		return 1
	}
	return 0
}

// releaseSource is the name's source in the Release vocabulary, an untagged name being WEB-DL:
// weekly SubsPlease and most WEB packs carry no source token, and "either side empty ⇒ tie" would
// make untagged WEB tie a tagged BD and throw the source away (decisions/107).
func releaseSource(name string) string {
	if s := canonicalSources[ExtractSource(name)]; s != "" {
		return s
	}
	return defaultSource
}

// sourceFamily is the family of a source token (any case); an unknown one is WEB, like an untagged
// name.
func sourceFamily(source string) string {
	s := strings.ToLower(source)
	for family, sources := range familySources {
		if slices.Contains(sources, s) {
			return family
		}
	}
	return FamilyWeb
}

// ReleaseFamily is the source family of a release name.
func ReleaseFamily(name string) string { return sourceFamily(releaseSource(name)) }

// ReleaseLanguage is the audio language of a release name, in the language list's vocabulary
// (decisions/233). A name with no audio marker reads as the Japanese original, never as unknown:
// most releases say nothing, and an unknown token would rank them below every dub.
func ReleaseLanguage(name string) string {
	langs := audioLanguages(name)
	ja, en := slices.Contains(langs, "ja"), slices.Contains(langs, "en")
	switch {
	case ja && en:
		return LanguageDual
	case en:
		return LanguageEN
	}
	return LanguageJA
}

// UpgradeLanguage brings a ranking stored before the language criterion up to date, once
// (decisions/233): each family whose stored object has no "languages" list gets the default
// language list and "language" first in its criteria order (the user's choice, 2026-12-06). raw is
// the stored ranking's JSON, a family it leaves out counting as stored before too, and so does a
// null list: the one-time queues.json import decodes and re-encodes each queue, which writes
// "languages": null. Nothing stored (empty or null) changes nothing. Every save writes "languages", so a ranking saved since is
// never touched again: unticking the criterion sticks. Only stored rankings go through here, never
// a PUT body, which is taken as written. Reports whether p changed.
func UpgradeLanguage(p *Priorities, raw []byte) bool {
	if p == nil || len(raw) == 0 || string(raw) == "null" {
		return false
	}
	var stored map[string]json.RawMessage
	if json.Unmarshal(raw, &stored) != nil {
		return false
	}
	changed := false
	for _, family := range Families {
		if fam, ok := storedKey(stored, family); ok {
			var keys map[string]json.RawMessage
			if json.Unmarshal(fam, &keys) == nil {
				if v, has := storedKey(keys, "languages"); has && string(v) != "null" {
					continue
				}
			}
		}
		r := p.Family(family)
		if r.Languages == nil {
			r.Languages = slices.Clone(DefaultLanguages)
			changed = true
		}
		if !slices.Contains(r.CriteriaOrder, "language") {
			r.CriteriaOrder = append([]string{"language"}, r.CriteriaOrder...)
			changed = true
		}
	}
	return changed
}

// storedKey finds key in a stored JSON object the way the decoder fills a struct field: the exact key,
// else one in other capitals. A hand-edited "BD" or "Languages" decodes into the ranking, so it
// must count here too.
func storedKey(object map[string]json.RawMessage, key string) (json.RawMessage, bool) {
	if v, ok := object[key]; ok {
		return v, true
	}
	for k, v := range object {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

// compareReleases is the ranking (decisions/195): uncensored, then resolution, then the family's
// place in Families, then — same family — that family's criteria in its order. a better than b ⇒ <0.
func compareReleases(p *Priorities, a, b TorrentResult) int {
	if d := boolBetter(isUncensored(a.Name), isUncensored(b.Name)); d != 0 {
		return d
	}
	if d := resCompare(p, a, b); d != 0 {
		return d
	}
	fa, fb := ReleaseFamily(a.Name), ReleaseFamily(b.Name)
	if fa != fb {
		return priorityIndex(p.Families, fa) - priorityIndex(p.Families, fb)
	}
	r := p.Family(fa)
	for _, c := range r.CriteriaOrder {
		cmp, ok := familyCompare[c]
		if !ok {
			continue
		}
		if d := cmp(r, a, b); d != 0 {
			return d
		}
	}
	return 0
}

// SortTorrentResults sorts releases with the active ranking: every kind (loose episodes, packs,
// movies) the same way, the source included (decisions/195).
func SortTorrentResults(results []TorrentResult) []TorrentResult {
	return SortTorrentResultsBy(ActivePriorities(), results)
}

// SortTorrentResultsBy is SortTorrentResults with a ranking of its own: a download queue's
// (decisions/164). A stable sort: releases the ranking can't tell apart keep their order.
func SortTorrentResultsBy(p Priorities, results []TorrentResult) []TorrentResult {
	sorted := make([]TorrentResult, len(results))
	copy(sorted, results)
	sort.SliceStable(sorted, func(i, j int) bool {
		return compareReleases(&p, sorted[i], sorted[j]) < 0
	})
	return sorted
}
