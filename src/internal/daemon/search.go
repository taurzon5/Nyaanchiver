package daemon

import (
	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// dropStats counts what the search filters discarded in one call.
//
// It exists because "the list came back empty" has three different causes and only the counter tells
// them apart: the last verification's report must be able to say "eight candidates, all above 3 GB"
// instead of "no torrent found" — which is true too, and is the least actionable answer of the three.
// Input is how many came in, BEFORE any filter.
type dropStats struct {
	Input     int
	BySize    int
	BySeeders int
	// ByFilters is what the anime's filters cut, FilterField the field that refused the most
	// (decisions/200). The filters run before the size and seeders limits.
	ByFilters   int
	FilterField string
}

type nyaaSearchFunc func(title string) ([]nyaa.TorrentResult, error)

type nyaaSearcher struct {
	// searchAnime takes the whole Media too: its relations decide the main-title search
	// (decisions/206).
	searchAnime func(media anilist.Media, episodes []int) []nyaa.TorrentResult
	// searchSingleEpisode takes the whole Media, so no caller can pass the synonyms or relations
	// empty and silently skip the offset and split-entry fallbacks.
	searchSingleEpisode func(ep anilist.AiringNode, media anilist.Media, totalEpisodes int) []nyaa.TorrentResult
	searchMovie         func(titles anilist.Title, isFormatMovie bool) []nyaa.TorrentResult
	// packRange reads a pack's REAL range from the Nyaa detail page. Separate from the searches
	// because it isn't one: it runs after the filter and the sorting, only for the pack the name
	// doesn't resolve, and only for the few the choice actually considers (see packSet).
	// totalEpisodes is the AniList entry total (isolated total+1 extras, decisions/113).
	packRange func(tr nyaa.TorrentResult, totalEpisodes int) (nyaa.BatchInfo, bool)
	// misses holds the per-episode searches that came back empty, so a dead episode isn't asked
	// again every check_interval (see searchMisses). nil = search every episode every time: the
	// manual download and the tests.
	misses *searchMisses
	// ranking is the anime's download queue's own ranking, nil for the default queue (the active
	// priorities). rankResults reads it (decisions/164).
	ranking *nyaa.Priorities
	// filters are the anime's filters, nil when none applies: processAnimeEpisodes keeps only what
	// they accept, best tier first (decisions/200).
	filters *animeFilters
}

// defaultNyaaSearcher searches Nyaa in the categories of fallback, the anime's queue's
// (queueSearcherFor).
func defaultNyaaSearcher(fallback categoryFallback) nyaaSearcher {
	return defaultNyaaSearcherFor(fallback, nil)
}

// defaultNyaaSearcherFor is defaultNyaaSearcher for an anime with aliases: they are searched after
// every other title and matched like its titles (decisions/173).
func defaultNyaaSearcherFor(fallback categoryFallback, aliases []string) nyaaSearcher {
	return nyaaSearcher{
		searchAnime: func(media anilist.Media, episodes []int) []nyaa.TorrentResult {
			return searchNyaaForAnime(fallback, media.Title, animeNames(media, aliases), episodes)
		},
		searchSingleEpisode: func(ep anilist.AiringNode, media anilist.Media, totalEpisodes int) []nyaa.TorrentResult {
			return searchNyaaForSingleEpisode(fallback, ep, media, aliases, totalEpisodes)
		},
		searchMovie: func(titles anilist.Title, isFormatMovie bool) []nyaa.TorrentResult {
			return searchNyaaForMovie(fallback, titles, matchNames{aliases: aliases}, isFormatMovie)
		},
		packRange: func(tr nyaa.TorrentResult, total int) (nyaa.BatchInfo, bool) {
			return nyaa.PackFileRange(tr.DetailURL, total)
		},
		misses: episodeMisses,
	}
}

const (
	missFirstWait = time.Hour
	missMaxWait   = 24 * time.Hour
)

// searchMisses remembers, per episode, when its per-episode search may run again after coming back
// empty. The wait doubles on each miss (1h, 2h, 4h ... up to 24h): a swarm that's dead now is dead
// ten minutes from now too, and asking again every check_interval was most of the pass's traffic
// against Nyaa (decisions/100). The anime search still runs every pass, so a pack or a live
// episode that shows up is caught there without waiting.
//
// Package state in memory, like stalledTorrents: a restart forgets the misses, and the price is
// one full search per episode.
type searchMisses struct {
	mu    sync.Mutex
	byKey map[files.EpisodeKey]searchMiss
}

type searchMiss struct {
	count   int
	retryAt time.Time
	// stats is what the last real search cut, so a skipped episode keeps the same report row.
	stats dropStats
}

var episodeMisses = &searchMisses{byKey: map[files.EpisodeKey]searchMiss{}}

// packDetail binds the AniList entry total into packRange. Nil when tests leave packRange unset,
// so packSet spends no detail budget.
func packDetail(searcher nyaaSearcher, totalEpisodes int) func(nyaa.TorrentResult) (nyaa.BatchInfo, bool) {
	if searcher.packRange == nil {
		return nil
	}
	return func(tr nyaa.TorrentResult) (nyaa.BatchInfo, bool) {
		return searcher.packRange(tr, totalEpisodes)
	}
}

// due reports whether the episode may be searched now, and the stats of its last miss.
func (m *searchMisses) due(key files.EpisodeKey, now time.Time) (bool, dropStats) {
	m.mu.Lock()
	defer m.mu.Unlock()
	miss, ok := m.byKey[key]
	return !ok || !now.Before(miss.retryAt), miss.stats
}

func (m *searchMisses) record(key files.EpisodeKey, now time.Time, stats dropStats) {
	m.mu.Lock()
	defer m.mu.Unlock()
	miss := m.byKey[key]
	miss.count++
	wait := missMaxWait
	if miss.count <= 5 {
		wait = min(missFirstWait<<(miss.count-1), missMaxWait)
	}
	miss.retryAt = now.Add(wait)
	miss.stats = stats
	m.byKey[key] = miss
}

func (m *searchMisses) clear(key files.EpisodeKey) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.byKey, key)
}

// filterBySize discards torrents above maxGB (GiB). maxGB <= 0 turns the filter off.
//
// It runs AFTER the priority sort and keeps the order, so the chosen one is still the best among
// those that fit. Size == 0 passes: it's nyaa.parseSize's value when Nyaa changes the column format,
// and discarding an unknown size would trade "sometimes downloads a big torrent" for "downloads
// nothing" — a parsing bug would become a silent standstill.
func filterBySize(results []nyaa.TorrentResult, maxGB float64) ([]nyaa.TorrentResult, int) {
	if maxGB <= 0 || len(results) == 0 {
		return results, 0
	}
	maxBytes := int64(maxGB * 1024 * 1024 * 1024)
	filtered := make([]nyaa.TorrentResult, 0, len(results))
	for _, tr := range results {
		if tr.Size == 0 {
			logger.Logger.Debug().Str("torrent", tr.Name).Msg("Size filter: unknown size, passing without check")
			filtered = append(filtered, tr)
			continue
		}
		if tr.Size > maxBytes {
			logger.Logger.Debug().
				Str("torrent", tr.Name).
				Int64("size_bytes", tr.Size).
				Int64("max_bytes", maxBytes).
				Msg("Size filter: discarding torrent above the size ceiling")
			continue
		}
		filtered = append(filtered, tr)
	}
	return filtered, len(results) - len(filtered)
}

// filterBySeeders discards torrents with fewer than minSeeders. minSeeders <= 0 turns the filter off.
//
// Same contract as filterBySize (runs after the sort, keeps the order). Here, unlike the size, an
// unreadable seeders count counts as 0 and is DISCARDED with any floor above 0 (the default is 3):
// Nyaa's seeders column is the only sign that someone is seeding, and a torrent without a seeder
// never downloads — letting it pass trades "doesn't pick this one" for "locks the episode on a dead
// torrent", which is exactly what happened with the only candidate for Naruto Shippuuden episode 3
// (0 peers).
func filterBySeeders(results []nyaa.TorrentResult, minSeeders int) ([]nyaa.TorrentResult, int) {
	if minSeeders <= 0 || len(results) == 0 {
		return results, 0
	}
	filtered := make([]nyaa.TorrentResult, 0, len(results))
	for _, tr := range results {
		if seeders := nyaa.ParseSeeders(tr.Seeders); seeders < minSeeders {
			logger.Logger.Debug().
				Str("torrent", tr.Name).
				Int("seeders", seeders).
				Int("min_seeders", minSeeders).
				Msg("Seeders filter: discarding torrent below the seeders floor")
			continue
		}
		filtered = append(filtered, tr)
	}
	return filtered, len(results) - len(filtered)
}

// filterSearchResults applies the two search filters (size ceiling + seeders floor) in the order the
// four search points need them, and returns what each one cut.
func filterSearchResults(results []nyaa.TorrentResult, maxGB float64, minSeeders int) ([]nyaa.TorrentResult, dropStats) {
	bySize, sizeDropped := filterBySize(results, maxGB)
	final, seedersDropped := filterBySeeders(bySize, minSeeders)
	return final, dropStats{Input: len(results), BySize: sizeDropped, BySeeders: seedersDropped}
}

func buildTitleVariants(titles anilist.Title) []string {
	var romaji, english, native string
	if titles.Romaji != nil {
		romaji = *titles.Romaji
	}
	if titles.English != nil {
		english = *titles.English
	}
	if titles.Native != nil {
		native = *titles.Native
	}
	return nyaa.GenerateSearchTitleVariants(romaji, english, native)
}

// matchNames are the names of an anime beyond its titles: its aliases (searched last, matched like a
// title) and its AniList synonyms (matched only to hold a release for review). decisions/172.
type matchNames struct {
	aliases  []string
	synonyms []string
	// mainTitles also searches each title cut at its first comma or colon (nyaa.MainTitleVariants):
	// only for an anime no other anime shares the name with, since a row matched against the cut
	// matches outright (decisions/206).
	mainTitles bool
}

// animeNames are a series' names for its searches: its own synonyms, its aliases, and the main-title
// cut when no other anime is related to it (decisions/206).
func animeNames(media anilist.Media, aliases []string) matchNames {
	return matchNames{aliases: aliases, synonyms: media.OwnSynonyms(), mainTitles: !media.HasRelatedAnime()}
}

// variants is what a search asks Nyaa for: the title variants, the main-title cuts when allowed,
// then the aliases (decisions/076, decisions/173, decisions/206).
func (n matchNames) variants(titles anilist.Title) []string {
	variants := buildTitleVariants(titles)
	if n.mainTitles {
		for _, short := range n.mainTitleCuts(titles) {
			if !slices.ContainsFunc(variants, func(v string) bool { return strings.EqualFold(v, short) }) {
				variants = append(variants, short)
			}
		}
	}
	return withAliasVariants(variants, n.aliases)
}

// titleSet is what a search's unsure rows are judged against again.
func (n matchNames) titleSet(titles anilist.Title) nyaa.TitleSet {
	var set nyaa.TitleSet
	for _, t := range []*string{titles.Romaji, titles.English, titles.Native} {
		if t != nil && *t != "" {
			set.Titles = append(set.Titles, *t)
		}
	}
	// The main-title cuts match like titles where they are searched (decisions/206): an unsure row
	// is judged against them too, and a "(Reborn as a Space Mercenary)" in a two-title name is
	// recognized as the anime's own name (decisions/207).
	if n.mainTitles {
		set.Titles = append(set.Titles, n.mainTitleCuts(titles)...)
	}
	set.Titles = append(set.Titles, n.aliases...)
	set.Synonyms = n.synonyms
	return set
}

// mainTitleCuts is the romaji and English titles cut at their first comma or colon
// (nyaa.MainTitleVariants).
func (n matchNames) mainTitleCuts(titles anilist.Title) []string {
	var romaji, english string
	if titles.Romaji != nil {
		romaji = *titles.Romaji
	}
	if titles.English != nil {
		english = *titles.English
	}
	return nyaa.MainTitleVariants(romaji, english)
}

// rejudgeUnsure gives each unsure row a second look against every name of the anime: the scraper
// judged it against the one title it searched, and an alias or another title may match it outright.
func rejudgeUnsure(results []nyaa.TorrentResult, set nyaa.TitleSet) []nyaa.TorrentResult {
	for i := range results {
		if results[i].Unsure && set.Verdict(results[i].Name) == nyaa.MatchSure {
			results[i].Unsure = false
		}
	}
	return results
}

// splitUnsure separates what may be downloaded from what is held for review.
func splitUnsure(results []nyaa.TorrentResult) (sure, unsure []nyaa.TorrentResult) {
	for _, r := range results {
		if r.Unsure {
			unsure = append(unsure, r)
		} else {
			sure = append(sure, r)
		}
	}
	return sure, unsure
}

func hasSure(results []nyaa.TorrentResult) bool {
	return slices.ContainsFunc(results, func(r nyaa.TorrentResult) bool { return !r.Unsure })
}

// searchNyaaWithVariants searches EVERY title variant, the anime's aliases last (decisions/173),
// and returns the union ranked together by rank (decisions/076), and whether Nyaa answered any of
// them: false when every variant errored, which categoryFallback must not read as "no release in
// this category". It used to stop at the first variant with a result; once more names matched, a
// variant whose only match was a dead release (0 seeders) stopped it before the variant that held
// the live one. Each variant's rows are judged again against every name of the anime
// (decisions/172); unsure ones come along, flagged, for review.
func searchNyaaWithVariants(titles anilist.Title, names matchNames, searchFn nyaaSearchFunc, rank func([]nyaa.TorrentResult) []nyaa.TorrentResult, logLabel string) ([]nyaa.TorrentResult, bool) {
	variants := names.variants(titles)
	set := names.titleSet(titles)
	answered := false
	var all []nyaa.TorrentResult
	// One id on every line of this search, so its variants read as one search among the others of
	// the check (decisions/222).
	log := logger.Logger.With().Str("search_id", logger.NewID()).Logger()
	started := time.Now()
	log.Debug().Int("variants", len(variants)).Msgf("Search for %s started", logLabel)

	for i, variant := range variants {
		log.Debug().
			Str("title", variant).
			Int("attempt", i+1).
			Int("total_attempts", len(variants)).
			Msgf("Searching %s with title variant", logLabel)

		result, err := searchFn(variant)
		if err != nil {
			log.Debug().
				Err(err).
				Str("title", variant).
				Int("attempt", i+1).
				Msgf("Error searching Nyaa for %s", logLabel)
			continue
		}
		answered = true
		if len(result) > 0 {
			log.Debug().
				Str("title", variant).
				Int("torrents_found", len(result)).
				Int("attempt", i+1).
				Msgf("Found %s torrents on Nyaa", logLabel)
		}
		all = append(all, rejudgeUnsure(result, set)...)
	}

	all = withoutSeenMagnets(all)
	if len(all) == 0 {
		log.Debug().Bool("answered", answered).Dur("duration", time.Since(started)).Msgf("Search for %s found nothing", logLabel)
		return nil, answered
	}
	if rank != nil {
		all = rank(all)
	}
	log.Info().
		Int("torrents_found", len(all)).
		Int("variants", len(variants)).
		Dur("duration", time.Since(started)).
		Msgf("Found %s torrents on Nyaa across every title variant", logLabel)
	return all, answered
}

// withAliasVariants appends the aliases a variant doesn't already ask for, case aside (Nyaa's search
// ignores it, decisions/076).
func withAliasVariants(variants, aliases []string) []string {
	for _, alias := range aliases {
		if !slices.ContainsFunc(variants, func(v string) bool { return strings.EqualFold(v, alias) }) {
			variants = append(variants, alias)
		}
	}
	return variants
}

// withoutSeenMagnets keeps the first row of each magnet: two variants can bring the same release.
// A row with no magnet (none from Nyaa; a hand-built one) is no duplicate of anything and stays.
func withoutSeenMagnets(results []nyaa.TorrentResult) []nyaa.TorrentResult {
	if len(results) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(results))
	out := results[:0:0]
	for _, r := range results {
		if r.MagnetLink == "" {
			out = append(out, r)
			continue
		}
		if !seen[r.MagnetLink] {
			seen[r.MagnetLink] = true
			out = append(out, r)
		}
	}
	return out
}

// categoryFallback is how one search walks Nyaa's categories (decisions/180): sections' categories
// in their fallback order (English-translated, non-English-translated, raw), a later one searched
// only when the earlier ones found nothing. "Nothing" is no row that keeps passes: a category of
// dead or oversized releases hasn't found anything the pass can take, and the old or niche anime
// the other categories are for are the ones whose English releases have died. keeps nil counts any
// row (anyRow, and the tests).
type categoryFallback struct {
	sections nyaa.Sections
	keeps    func([]nyaa.TorrentResult) bool
	// offline, when set, is the stored rows each category's search judges instead of Nyaa's pages:
	// the check's rematch of the sweep (decisions/190).
	offline *nyaa.Offline
	// batchGB, when batchSet, is the pack ceiling each category's search flags packs above: the
	// config's, a download queue's own when it has one (decisions/197).
	batchGB  float64
	batchSet bool
	// counts, when set, is the anime's filters: a row they refuse doesn't count toward a search's
	// pagination floor, nor as "found something" for the walk (decisions/200).
	counts func(nyaa.TorrentResult) bool
	// packsOnly, when set, counts only packs, toward each search's pagination floor and as "found
	// something" for the walk, and the singles of every category walked come along with what it
	// returns: the found files' search, which keeps the singles of its files' episodes and still
	// reads the pages and categories it read for the packs alone (decisions/278).
	packsOnly bool
	// unanswered, when set, is turned true when a category's search got no answer from Nyaa: what
	// the walk returns is then incomplete, which the found files must not read as "no torrent"
	// (decisions/215).
	unanswered *bool
	// walked, when set, gets each category whose search Nyaa answered, in order: the found files'
	// walk goes on from the next one in a later slot when nothing it brought matched a file
	// (decisions/279).
	walked *[]string
	// noIgnoreList keeps the releases the ignore list drops, in every category: the found files'
	// search, whose hashes decide and which downloads nothing (decisions/288). The check, the
	// pickers and the debug run never set it.
	noIgnoreList bool
}

// countsRow is what counts toward the floor and as found: the rows the anime's filters accept
// (counts), only the packs among them with packsOnly; nil counts every row.
func (f categoryFallback) countsRow() func(nyaa.TorrentResult) bool {
	if !f.packsOnly {
		return f.counts
	}
	return func(tr nyaa.TorrentResult) bool { return tr.IsBatch && (f.counts == nil || f.counts(tr)) }
}

// scopes is the categories to search, in order, each with the walk's pack ceiling and filters.
func (f categoryFallback) scopes() []nyaa.Scope {
	scopes := f.sections.Scopes()
	counts := f.countsRow()
	for i := range scopes {
		if f.batchSet {
			scopes[i] = scopes[i].WithBatchCeiling(f.batchGB)
		}
		if counts != nil {
			scopes[i] = scopes[i].WithCounts(counts)
		}
		if f.noIgnoreList {
			scopes[i] = scopes[i].WithoutIgnoreList()
		}
	}
	return scopes
}

// englishOnly is the search the app made before the categories: English-translated, any row.
var englishOnly = categoryFallback{sections: nyaa.DefaultSections()}

// fallbackFor walks sections with the pass's own filters as "found something": the seeders floor
// and the size ceiling of the row's kind (a pack's or an episode's). A nil config counts any row.
func fallbackFor(configs *files.Config, sections nyaa.Sections) categoryFallback {
	f := categoryFallback{sections: sections}
	if configs == nil {
		return f
	}
	minSeeders, maxEpisodeGB, maxBatchGB := configs.MinSeeders, configs.MaxEpisodeTorrentSizeGB, configs.MaxBatchTorrentSizeGB
	f.batchGB, f.batchSet = maxBatchGB, true
	f.keeps = func(results []nyaa.TorrentResult) bool {
		for _, tr := range results {
			maxGB := maxEpisodeGB
			if tr.IsBatch {
				maxGB = maxBatchGB
			}
			if minSeeders > 0 && nyaa.ParseSeeders(tr.Seeders) < minSeeders {
				continue
			}
			if maxGB > 0 && tr.Size > int64(maxGB*(1<<30)) {
				continue
			}
			return true
		}
		return false
	}
	return f
}

// anyRow is the walk where any row counts as found: a hand pick, since a click ignores the size and
// seeder limits (decisions/160) and must be offered the category's releases those limits cut, and
// the found files' online search, since matching files on disk downloads nothing (decisions/269).
func (f categoryFallback) anyRow() categoryFallback {
	f.keeps = nil
	return f
}

// found reports whether results hold something for the walk to stop at. Only sure rows count: an
// unsure one is held for review, never taken (decisions/172).
func (f categoryFallback) found(results []nyaa.TorrentResult) bool {
	sure, _ := splitUnsure(results)
	if counts := f.countsRow(); counts != nil {
		sure = slices.DeleteFunc(slices.Clone(sure), func(tr nyaa.TorrentResult) bool { return !counts(tr) })
	}
	return len(sure) > 0 && (f.keeps == nil || f.keeps(sure))
}

// run searches each category in order and returns the first one's results that found something.
// When none did, it returns the first non-empty results anyway, so the pass's filters still report
// what they cut. A category Nyaa didn't fully answer for ends the walk: its releases are unknown,
// and the next category's would be taken in place of a release that may exist.
//
// The unsure rows of every category walked come along with what it returns, for review
// (decisions/172), and with packsOnly its sure singles too (decisions/278).
func (f categoryFallback) run(search func(nyaa.Scope) ([]nyaa.TorrentResult, bool)) []nyaa.TorrentResult {
	var first, held []nyaa.TorrentResult
	withHeld := func(results []nyaa.TorrentResult) []nyaa.TorrentResult {
		return withoutSeenMagnets(append(results, held...))
	}
	scopes := f.scopes()
	if f.offline != nil {
		// Offline only the first category: "English found nothing" in a day of stored uploads is not
		// "nothing on Nyaa", and a raw from that day would beat an older English release for good.
		// The later categories are walked by the search queue's online search (decisions/190).
		scopes = []nyaa.Scope{scopes[0].WithOffline(f.offline)}
	}
	for _, scope := range scopes {
		results, answered := search(scope)
		if answered && f.walked != nil {
			*f.walked = append(*f.walked, scope.Category)
		}
		if f.found(results) {
			return withHeld(results)
		}
		sure, unsure := splitUnsure(results)
		held = append(held, unsure...)
		if f.packsOnly {
			// A category with no pack is walked past as before, and its singles stay candidates.
			held = append(held, sure...)
		} else if first == nil && len(sure) > 0 {
			first = sure
		}
		if !answered {
			if f.unanswered != nil {
				*f.unanswered = true
			}
			logger.Logger.Debug().Str("category", scope.Category).Msg("Nyaa didn't answer for this category; the later categories wait for the next search")
			return withHeld(first)
		}
	}
	return withHeld(first)
}

// scopeLabel names the search in the logs, with its category when it isn't English-translated.
func scopeLabel(label string, scope nyaa.Scope) string {
	if scope.Category == "" || scope.Category == nyaa.CategoryEnglish {
		return label
	}
	return label + " (" + scope.Category + ")"
}

// searchNyaaForSingleEpisode is the episode's search in each category, in the fallback order
// (categoryFallback). totalEpisodes goes to nyaa only to decide the query's zero-padding (0 =
// unknown). It comes from the list entry (anilist.LastAiredEpisode), not from Media, so it stays its
// own argument.
func searchNyaaForSingleEpisode(fallback categoryFallback, ep anilist.AiringNode, media anilist.Media, aliases []string, totalEpisodes int) []nyaa.TorrentResult {
	return fallback.run(func(scope nyaa.Scope) ([]nyaa.TorrentResult, bool) {
		return searchSingleEpisodeIn(scope, ep, media, aliases, totalEpisodes)
	})
}

// searchSingleEpisodeIn is the episode's search in one category, with the offset and split-entry
// fallbacks. It reports Nyaa as having answered only when every query that ran got an answer: an
// empty offset query says nothing about the episode's own number if that one errored.
func searchSingleEpisodeIn(scope nyaa.Scope, ep anilist.AiringNode, media anilist.Media, aliases []string, totalEpisodes int) ([]nyaa.TorrentResult, bool) {
	titles, relations, format := media.Title, media.Relations, media.Format
	season, part := seasonPartOf(media)
	names := animeNames(media, aliases)

	results, answered := searchNyaaWithVariants(titles, names, func(title string) ([]nyaa.TorrentResult, error) {
		return nyaa.ScrapNyaa(scope, title, ep.Episode, season, part, totalEpisodes)
	}, nyaa.SortTorrentResults, scopeLabel("single episode", scope))

	if hasSure(results) {
		return results, true
	}
	// Each fallback runs only while nothing sure was found; the unsure rows of every stage are kept
	// for review (decisions/172).
	held := results

	// Offset fallback: converts relative progress into the absolute number for fansubs with
	// continuous numbering. Only applies when part >= 2 (mandatory gate).
	if offset := ComputeEpisodeOffset(format, relations, part); offset > 0 {
		var ok bool
		results, ok = searchNyaaWithVariants(titles, names, func(title string) ([]nyaa.TorrentResult, error) {
			return nyaa.ScrapNyaa(scope, title, ep.Episode+offset, season, nil, totalEpisodes)
		}, nyaa.SortTorrentResults, scopeLabel("single episode (offset fallback)", scope))
		answered = answered && ok
		if hasSure(results) {
			return withoutSeenMagnets(append(results, held...)), true
		}
		held = append(held, results...)
	}

	// Split-entry fallback: AniList cut one show into "<Base> - 1st STAGE" and "<Base> - 2nd & 3rd
	// STAGE", groups release it as "<Base> - NN" counting on from the first entry
	// (decisions/131). No season or part: the base title has neither.
	if base, offset, ok := splitEntryContinuation(titles, relations); ok {
		var answeredSplit bool
		results, answeredSplit = searchNyaaWithVariants(anilist.Title{Romaji: &base}, names, func(title string) ([]nyaa.TorrentResult, error) {
			return nyaa.ScrapNyaa(scope, title, ep.Episode+offset, nil, nil, totalEpisodes)
		}, nyaa.SortTorrentResults, scopeLabel("single episode (split-entry fallback)", scope))
		answered = answered && answeredSplit
		if hasSure(results) {
			return withoutSeenMagnets(append(results, held...)), true
		}
		held = append(held, results...)
	}

	return withoutSeenMagnets(held), answered
}

// splitEntryContinuation finds the PREQUEL whose romaji title is this entry's with another " - "
// suffix ("<Base> - 1st STAGE" vs "<Base> - 2nd & 3rd STAGE"), and returns the shared base and the
// prequel's episode count. An ONA prequel counts whatever the entry's own format (ComputeEpisodeOffset
// counts one only under an ONA entry) — the shared base, not the format, is the evidence that both
// entries are one show — but a movie never does: it is not an episode of the count.
//
// Both suffixes must carry an ordinal, the prequel's must be 1 and the entry's later
// (decisions/131). A suffix without one ("Arc A-hen" / "Arc B-hen") names an arc that groups
// may number per entry, and shifting it would grab another season's episode. A prequel that is
// not the first ("2nd STAGE" before "3rd STAGE") holds only its own episodes, and the entries
// before it are out of reach (the relation nodes carry no relations of their own), so the offset
// would land on an episode of that prequel.
func splitEntryContinuation(titles anilist.Title, relations anilist.MediaRelations) (string, int, bool) {
	if titles.Romaji == nil {
		return "", 0, false
	}
	base, suffix, ok := nyaa.CutTitleSuffix(*titles.Romaji)
	if !ok {
		return "", 0, false
	}
	if n, ok := suffixOrdinal(suffix); !ok || n < 2 {
		return "", 0, false
	}
	for _, edge := range relations.Edges {
		node := edge.Node
		if edge.RelationType != "PREQUEL" || node.Episodes == nil || *node.Episodes <= 0 || node.Title.Romaji == nil ||
			!slices.Contains([]anilist.MediaFormat{anilist.MediaFormatTV, anilist.MediaFormatTVShort, anilist.MediaFormatONA}, node.Format) {
			continue
		}
		prequelBase, prequelSuffix, ok := nyaa.CutTitleSuffix(*node.Title.Romaji)
		if !ok || !strings.EqualFold(prequelBase, base) || strings.EqualFold(prequelSuffix, suffix) {
			continue
		}
		if n, ok := suffixOrdinal(prequelSuffix); ok && n == 1 {
			return base, *node.Episodes, true
		}
	}
	return "", 0, false
}

// reSuffixOrdinal reads the first ordinal of a title suffix: "2nd & 3rd STAGE" → 2, "Part 1" → 1,
// "First Season" → 1. A bare number is not one ("Arc 2-hen" could be anything).
var reSuffixOrdinal = regexp.MustCompile(`(?i)\b(?:(\d{1,2})(?:st|nd|rd|th)|(first|second|third)|(?:stage|part|season|cour)\s*(\d{1,2}))\b`)

func suffixOrdinal(suffix string) (int, bool) {
	m := reSuffixOrdinal.FindStringSubmatch(suffix)
	if m == nil {
		return 0, false
	}
	switch {
	case m[1] != "":
		n, err := strconv.Atoi(m[1])
		return n, err == nil
	case m[2] != "":
		return map[string]int{"first": 1, "second": 2, "third": 3}[strings.ToLower(m[2])], true
	default:
		n, err := strconv.Atoi(m[3])
		return n, err == nil
	}
}

func searchNyaaForMovie(fallback categoryFallback, titles anilist.Title, names matchNames, isFormatMovie bool) []nyaa.TorrentResult {
	return fallback.run(func(scope nyaa.Scope) ([]nyaa.TorrentResult, bool) {
		return searchNyaaWithVariants(titles, names, func(title string) ([]nyaa.TorrentResult, error) {
			return nyaa.ScrapNyaaForMovie(scope, title, isFormatMovie)
		}, nyaa.SortTorrentResults, scopeLabel("movie", scope))
	})
}

// searchNyaaForAnime is the single search per anime, per category: it returns packs and episodes in
// the same list (see nyaa.ScrapNyaaForAnime).
func searchNyaaForAnime(fallback categoryFallback, titles anilist.Title, names matchNames, episodes []int) []nyaa.TorrentResult {
	season, part := ExtractAnimeSeasonPart(titles, names.synonyms)
	return fallback.run(func(scope nyaa.Scope) ([]nyaa.TorrentResult, bool) {
		return searchNyaaWithVariants(titles, names, func(title string) ([]nyaa.TorrentResult, error) {
			return nyaa.ScrapNyaaForAnime(scope, title, episodes, season, part)
		}, nyaa.SortTorrentResults, scopeLabel("anime", scope))
	})
}

// rankResults sorts results again by a download queue's own ranking; with none they keep the
// scrape's order, which already sorted them with the active ranking (decisions/164). Every kind
// sorts the same way, the source included (decisions/195).
func rankResults(results []nyaa.TorrentResult, ranking *nyaa.Priorities) []nyaa.TorrentResult {
	if ranking == nil {
		return results
	}
	return nyaa.SortTorrentResultsBy(*ranking, results)
}
