package daemon

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// filterStore is the filters (decisions/200), set at boot.
var filterStore atomic.Pointer[files.FilterStore]

// SetFilterStore sets the filters' store; nil leaves the daemon with no filters.
func SetFilterStore(s *files.FilterStore) { filterStore.Store(s) }

// FilterStore is the store the API edits the filters through; nil when unset.
func FilterStore() *files.FilterStore { return filterStore.Load() }

// standaloneSource reads the anime added by hand, for the lists' "added by hand" source. Set at
// boot (SetStandaloneSource); nil reads none, as in the tests.
var standaloneSource atomic.Pointer[func() ([]int, error)]

// SetStandaloneSource sets where the anime added by hand are read from.
func SetStandaloneSource(read func() ([]int, error)) { standaloneSource.Store(&read) }

// lastStandalone and lastFilters are the last good reads: a read that fails keeps them, so a
// broken file doesn't turn the filters off for a check (the user's choice, decisions/200).
var (
	lastStandalone atomic.Pointer[[]int]
	lastFilters    atomic.Pointer[[]files.Filter]
)

func standaloneIDs() []int {
	read := standaloneSource.Load()
	if read == nil {
		return nil
	}
	ids, err := (*read)()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the anime added by hand for the lists; using the last good read")
		if last := lastStandalone.Load(); last != nil {
			return *last
		}
		return nil
	}
	lastStandalone.Store(&ids)
	return ids
}

// loadFilters is the filters, or the last good read when the store can't be read now.
func loadFilters() []files.Filter {
	all, err := filterStore.Load().All()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the filters; using the last good read")
		if last := lastFilters.Load(); last != nil {
			return *last
		}
		return nil
	}
	lastFilters.Store(&all)
	return all
}

// animeFilters is the filters that apply to one anime: the enabled ones whose lists hold it, best
// priority first (decisions/200). nil when none does: the anime downloads as before the filters.
type animeFilters struct {
	filters []files.Filter
	movie   bool
	mode    string
	groups  []files.KnownGroup
	// subtitles: some filter reads the subtitle languages or kind, so a name that doesn't say its
	// languages has its description read (decisions/216).
	subtitles bool
	// reads is how many descriptions this judging may still fetch from Nyaa; nil fetches none and
	// uses only the readings kept (the pagination floor).
	reads *int
}

// maxDescriptionReads is how many release descriptions one search's judging fetches, best ranked
// first; the readings are kept, so the next search reads the next ones (decisions/216).
const maxDescriptionReads = 4

// withReads is af allowed to fetch up to n descriptions, for one judging of a search's results.
func (af *animeFilters) withReads(n int) *animeFilters {
	if af == nil {
		return nil
	}
	c := *af
	c.reads = &n
	return &c
}

// describedLanguages is the subtitle languages a release's Nyaa description lists, for a name that
// doesn't say them: "Multi-Subs" without naming them (read as "multi"), or a Non-English-translated
// release naming none. The name's named languages stay and "multi" is replaced by the listed ones;
// false when the name says them, the description lists none, or it can't be read (decisions/216).
func (af *animeFilters) describedLanguages(tr nyaa.TorrentResult, named []string) ([]string, bool) {
	// Only "Multi-Subs" or a Non-English-translated name naming none: a raw has no subtitles, and an
	// English-translated hardsub with no language is English (decisions/181).
	open := slices.Contains(named, "multi") || (len(named) == 0 && tr.Category == nyaa.CategoryNonEnglish)
	if !af.subtitles || !open {
		return nil, false
	}
	id := nyaa.ParseNyaaID(tr.DetailURL)
	langs, read := nyaa.DescriptionSubtitleLanguages(id, false)
	if !read && af.reads != nil && *af.reads > 0 {
		*af.reads--
		langs, read = nyaa.DescriptionSubtitleLanguages(id, true)
	}
	if !read || len(langs) == 0 {
		return nil, false
	}
	out := slices.DeleteFunc(slices.Clone(named), func(l string) bool { return l == "multi" })
	for _, l := range langs {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out, true
}

// filtersFor is the filters for mediaID, or nil when none applies (no store, no filter, or the
// anime in none of their lists).
func filtersFor(configs *files.Config, mediaID int, movie bool) *animeFilters {
	all := loadFilters()
	var enabled []files.Filter
	for _, f := range all {
		if f.Enabled && len(f.Lists) > 0 {
			enabled = append(enabled, f)
		}
	}
	if len(enabled) == 0 {
		return nil
	}
	in := ListsOf(loadLists(), mediaID, configs, standaloneIDs())
	var apply []files.Filter
	for _, f := range enabled {
		if slices.ContainsFunc(f.Lists, func(id string) bool { return slices.Contains(in, id) }) {
			apply = append(apply, f)
		}
	}
	if len(apply) == 0 {
		return nil
	}
	sort.SliceStable(apply, func(i, j int) bool { return apply[i].Priority > apply[j].Priority })
	af := &animeFilters{filters: apply, movie: movie, mode: files.NotStatedSmartAndGroups}
	af.subtitles = slices.ContainsFunc(apply, func(f files.Filter) bool { return !f.SubtitleLanguages.IsZero() || !f.Subtitles.IsZero() })
	if configs != nil {
		if configs.FiltersWhenNotStated != "" {
			af.mode = configs.FiltersWhenNotStated
		}
		af.groups = configs.KnownGroups
	}
	return af
}

// verdict is what the filters said of one release: the filter that took it (best priority) or, when
// none did, the field that refused it under the best filter.
type verdict struct {
	ok       bool
	filter   *files.Filter
	priority int
	failed   string
}

// judge runs every filter on the release, best priority first; the first that accepts it is its
// tier. episodes is how many episodes it covers (0 = unknown), for size_gb_per_episode.
func (af *animeFilters) judge(tr nyaa.TorrentResult, episodes int) verdict {
	return af.judgeFor(tr, episodes, false)
}

// judgeFor is judge; forFloor leaves the seeders range out, for the pagination floor: Nyaa's pages
// come sorted by seeders, so a row refused only for too few seeders has no better one further down
// and must not send the search to more pages (decisions/080).
func (af *animeFilters) judgeFor(tr nyaa.TorrentResult, episodes int, forFloor bool) verdict {
	v := verdict{}
	for i := range af.filters {
		f := &af.filters[i]
		if forFloor && !f.Seeders.IsZero() {
			g := *f
			g.Seeders = files.Range{}
			f = &g
		}
		if field := af.refuses(f, tr, episodes); field == "" {
			return verdict{ok: true, filter: f, priority: f.Priority}
		} else if v.failed == "" {
			v.failed = field
		}
	}
	return v
}

// releaseKind is the kind a filter's Kinds names for tr.
func (af *animeFilters) releaseKind(tr nyaa.TorrentResult) string {
	switch {
	case af.movie:
		return files.FilterKindMovie
	case tr.IsBatch:
		return files.FilterKindPack
	}
	return files.FilterKindEpisode
}

// releaseView is a release's field values as a filter reads them: nil is "the name doesn't say".
type releaseView map[string][]string

// viewOf reads tr's fields under mode (decisions/201). The smart defaults of ParseRelease count as
// stated in the two smart modes; in smart_and_groups a known group fills what is still unstated or
// only assumed; in the two not_stated modes an assumed value is unstated.
func (af *animeFilters) viewOf(tr nyaa.TorrentResult, mode string) releaseView {
	r := nyaa.ParseRelease(tr.Name, tr.Category)
	// Release.Assumed names its own fields ("source"); the filter's are plural ("sources").
	assumedFields := make([]string, 0, len(r.Assumed))
	for _, a := range r.Assumed {
		if a == "source" {
			a = "sources"
		}
		assumedFields = append(assumedFields, a)
	}
	assumed := func(field string) bool { return slices.Contains(assumedFields, field) }
	one := func(s string) []string {
		if s == "" {
			return nil
		}
		return []string{strings.ToLower(s)}
	}
	v := releaseView{
		"resolutions":        one(r.Resolution),
		"sources":            one(r.Source),
		"services":           one(r.Service),
		"video_codecs":       one(r.VideoCodec),
		"audio_codecs":       one(r.AudioCodec),
		"audio_channels":     one(r.AudioChannels),
		"audio_languages":    r.AudioLanguages,
		"subtitle_languages": r.SubtitleLanguages,
		"containers":         one(r.Container),
		"release_groups":     one(r.Group),
	}
	if r.BitDepth > 0 {
		v["bit_depths"] = []string{strconv.Itoa(r.BitDepth)}
	}
	stripped := mode == files.NotStatedPasses || mode == files.NotStatedFails
	if stripped {
		for _, field := range assumedFields {
			v[field] = nil
		}
	}
	if mode == files.NotStatedSmartAndGroups {
		if g := knownGroup(af.groups, r.Group); g != nil {
			fill := func(field string, value []string) {
				if len(value) > 0 && (len(v[field]) == 0 || assumed(field)) {
					v[field] = value
				}
			}
			fill("services", one(g.Service))
			fill("sources", one(g.Source))
			fill("video_codecs", one(g.VideoCodec))
			fill("audio_codecs", one(g.AudioCodec))
			fill("audio_channels", one(g.AudioChannels))
			fill("audio_languages", g.AudioLanguages)
			fill("subtitle_languages", g.SubtitleLanguages)
		}
	}
	// A name that doesn't say its subtitle languages: its description's, when it lists them
	// (decisions/216). An English-translated name with none is English by its category
	// (decisions/181) and isn't read.
	if !assumed("subtitle_languages") {
		if langs, ok := af.describedLanguages(tr, r.SubtitleLanguages); ok {
			v["subtitle_languages"] = langs
		}
	}
	// A hardsub is stated; softsubs are what a release with subtitle languages and no hardsub
	// marker has, as stated as those languages are.
	switch {
	case r.Hardsub:
		v["subtitles"] = []string{"hardsub"}
	case len(v["subtitle_languages"]) > 0:
		v["subtitles"] = []string{"softsub"}
	}
	// Tags the name and the row always say, present or not.
	other := []string{}
	if r.Uncensored {
		other = append(other, "uncensored")
	}
	if r.Repack || r.Version > 1 {
		other = append(other, "repack")
	}
	if tr.IsBatch || r.Batch {
		other = append(other, "batch")
	}
	if tr.Trusted {
		other = append(other, "trusted")
	}
	if tr.Remake {
		other = append(other, "remake")
	}
	v["other"] = other
	return v
}

func knownGroup(groups []files.KnownGroup, group string) *files.KnownGroup {
	if group == "" {
		return nil
	}
	for i := range groups {
		if strings.EqualFold(groups[i].Group, group) {
			return &groups[i]
		}
	}
	return nil
}

// refuses is the first field of f that refuses tr ("" when f accepts it), cheap checks first.
func (af *animeFilters) refuses(f *files.Filter, tr nyaa.TorrentResult, episodes int) string {
	if len(f.Kinds) > 0 && !slices.Contains(f.Kinds, af.releaseKind(tr)) {
		return "kinds"
	}
	mode := af.mode
	if f.WhenNotStated != "" {
		mode = f.WhenNotStated
	}
	fails := mode == files.NotStatedFails
	if !namePasses(f.Releases, tr.Name) {
		return "releases"
	}
	view := af.viewOf(tr, mode)
	sets := []struct {
		name string
		set  files.ValueSet
	}{
		{"resolutions", f.Resolutions}, {"sources", f.Sources}, {"services", f.Services},
		{"video_codecs", f.VideoCodecs}, {"bit_depths", f.BitDepths}, {"audio_codecs", f.AudioCodecs},
		{"audio_channels", f.AudioChannels}, {"audio_languages", f.AudioLanguages},
		{"subtitle_languages", f.SubtitleLanguages}, {"subtitles", f.Subtitles},
		{"containers", f.Containers}, {"release_groups", f.ReleaseGroups}, {"other", f.Other},
	}
	for _, s := range sets {
		if !setPasses(s.set, view[s.name], s.name == "release_groups", fails) {
			return s.name
		}
	}
	if !rangePasses(f.Seeders, float64(nyaa.ParseSeeders(tr.Seeders)), true, fails) {
		return "seeders"
	}
	perEpisode, known := 0.0, episodes > 0 && tr.Size > 0
	if known {
		perEpisode = float64(tr.Size) / float64(1<<30) / float64(episodes)
	}
	if !rangePasses(f.SizeGBPerEpisode, perEpisode, known, fails) {
		return "size_gb_per_episode"
	}
	return ""
}

// setPasses is one ValueSet against the release's values (nil = not stated). Except wins.
func setPasses(set files.ValueSet, values []string, wildcards, fails bool) bool {
	if set.IsZero() {
		return true
	}
	if values == nil {
		return !fails
	}
	match := func(pattern, value string) bool {
		if wildcards {
			return wildcardMatch(pattern, value)
		}
		return strings.EqualFold(pattern, value)
	}
	for _, x := range set.Except {
		for _, value := range values {
			if match(x, value) {
				return false
			}
		}
	}
	if len(set.Match) == 0 {
		return true
	}
	has := func(pattern string) bool {
		return slices.ContainsFunc(values, func(value string) bool { return match(pattern, value) })
	}
	if set.Logic == "all" {
		return !slices.ContainsFunc(set.Match, func(p string) bool { return !has(p) })
	}
	return slices.ContainsFunc(set.Match, has)
}

// rangePasses is one Range against a number; an unknown number passes unless fails.
func rangePasses(r files.Range, x float64, known, fails bool) bool {
	if r.IsZero() {
		return true
	}
	if !known {
		return !fails
	}
	return (r.Min == nil || x >= *r.Min) && (r.Max == nil || x <= *r.Max)
}

// compiledPatterns caches every pattern a filter compiles: a check judges each row of each search.
var compiledPatterns sync.Map // pattern -> *regexp.Regexp (nil when it doesn't compile)

func compiled(pattern string) *regexp.Regexp {
	if re, ok := compiledPatterns.Load(pattern); ok {
		return re.(*regexp.Regexp)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		re = nil
	}
	compiledPatterns.Store(pattern, re)
	return re
}

// namePasses is the whole-name check: wildcards, or regular expressions.
func namePasses(p files.NamePatterns, name string) bool {
	matches := func(pattern string) bool {
		if p.Regex {
			re := compiled(pattern)
			return re != nil && re.MatchString(name)
		}
		return wildcardMatch(pattern, name)
	}
	if slices.ContainsFunc(p.Except, matches) {
		return false
	}
	return len(p.Match) == 0 || slices.ContainsFunc(p.Match, matches)
}

// wildcardMatch matches the whole value against pattern, case-insensitive: * is any run of
// characters, ? is one.
func wildcardMatch(pattern, value string) bool {
	var b strings.Builder
	b.WriteString("(?is)^")
	for _, r := range pattern {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	re := compiled(b.String())
	return re != nil && re.MatchString(value)
}

// filterCut is what apply cut: how many, and the field that refused the most.
type filterCut struct {
	count int
	field string
}

// apply keeps the releases a filter accepts, ordered by their tier (best filter priority first),
// the ranking's order kept inside a tier (decisions/200). nil af keeps everything as it is.
func (af *animeFilters) apply(results []nyaa.TorrentResult) ([]nyaa.TorrentResult, filterCut) {
	if af == nil || len(results) == 0 {
		return results, filterCut{}
	}
	af = af.withReads(maxDescriptionReads)
	type judged struct {
		tr       nyaa.TorrentResult
		priority int
	}
	var kept []judged
	refused := map[string]int{}
	for _, tr := range results {
		v := af.judge(tr, episodesCovered(tr, af.movie))
		if !v.ok {
			refused[v.failed]++
			continue
		}
		kept = append(kept, judged{tr, v.priority})
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].priority > kept[j].priority })
	out := make([]nyaa.TorrentResult, len(kept))
	for i, k := range kept {
		out[i] = k.tr
	}
	cut := filterCut{count: len(results) - len(kept)}
	best := 0
	for field, n := range refused {
		if n > best || (n == best && field < cut.field) {
			cut.field, best = field, n
		}
	}
	return out, cut
}

// counts reports whether a row can count toward the pagination floor: some filter accepts it, the
// seeders range aside (decisions/080's trap again: a row no filter takes would end the descent
// early). nil af counts every row.
func (af *animeFilters) counts(tr nyaa.TorrentResult) bool {
	return af == nil || af.judgeFor(tr, episodesCovered(tr, af.movie), true).ok
}

// episodesCovered is how many episodes a release covers by its name: 1 for an episode or a movie,
// the range of a pack, 0 when a pack's range is unknown.
func episodesCovered(tr nyaa.TorrentResult, movie bool) int {
	if movie || !tr.IsBatch {
		return 1
	}
	info := nyaa.ExtractBatchInfo(tr.Name)
	if info.EndEpisode > 0 && info.EndEpisode >= info.StartEpisode {
		return info.EndEpisode - info.StartEpisode + 1
	}
	return 0
}

// Filter is a filter that applies to an anime, as its page lists it.
type Filter struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Priority int    `json:"priority"`
}

// AnimeListsAndFilters is the ids of the lists that hold mediaID and the enabled filters that apply
// to it, best priority first (decisions/200).
func AnimeListsAndFilters(configs *files.Config, mediaID int, standalone []int) ([]string, []Filter) {
	lists := ListsOf(loadLists(), mediaID, configs, standalone)
	if lists == nil {
		lists = []string{}
	}
	all, _ := filterStore.Load().All()
	out := []Filter{}
	for _, f := range all {
		if f.Enabled && slices.ContainsFunc(f.Lists, func(id string) bool { return slices.Contains(lists, id) }) {
			out = append(out, Filter{ID: f.ID, Name: f.Name, Priority: f.Priority})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Priority > out[j].Priority })
	return lists, out
}

// DropListFromFilters takes a deleted list out of every filter that names it.
func DropListFromFilters(listID string) error {
	s := filterStore.Load()
	if s == nil {
		return nil
	}
	_, err := s.Update(func(all []files.Filter) ([]files.Filter, error) {
		for i := range all {
			all[i].Lists = slices.DeleteFunc(all[i].Lists, func(id string) bool { return id == listID })
		}
		return all, nil
	})
	return err
}
