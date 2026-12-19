package daemon

import (
	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"

	"errors"
	"fmt"
	"sort"
	"strings"
)

// TorrentCandidate is one ranked whole-title torrent the picker can show. Range comes from the
// name only — preview never fetches /view.
type TorrentCandidate struct {
	Name       string
	Magnet     string
	SizeBytes  int64
	Seeders    int
	Leechers   int
	Fansub     string
	Resolution string
	IsBatch    bool
	RangeStart int // ExtractBatchInfo from the NAME only. 0 = unknown. Do not fetch /view.
	RangeEnd   int
	NyaaID     int
	Category   string
	// AboveCeiling: a pack over the pack ceiling, listed after the ones that fit for "download
	// anyway" (decisions/197).
	AboveCeiling bool
	// Filter is the name of the best filter that accepts it, with its priority; empty with no filter
	// for the anime. Rejected: the anime has filters and none accepts it, FailedField saying where
	// it failed. Still selectable: a hand pick overrides the filters (decisions/200).
	Filter         string
	FilterPriority int
	Rejected       bool
	FailedField    string
}

const maxTorrentCandidates = 8

// PickerMedia is the AniList identity the picker header needs. Built from the GetMediaByID
// already done for the search — no second round-trip, no seasonYear.
type PickerMedia struct {
	Title      string
	CoverImage string
	Format     string
	Episodes   *int
}

type WholeTitlePreview struct {
	Query string
	Media PickerMedia
	Items []TorrentCandidate
}

func pickerMediaFrom(anime *anilist.MediaList) PickerMedia {
	return PickerMedia{
		Title:      getAnimeTitleSafe(*anime),
		CoverImage: anime.Media.CoverImage.Medium,
		Format:     string(anime.Media.Format),
		Episodes:   anime.Media.Episodes,
	}
}

// aliases are the anime's (AnimeAliases, decisions/173): searched after its titles and matched like them.
func PreviewWholeTitleTorrents(configs *files.Config, mediaID int, query string, aliases ...string) (WholeTitlePreview, error) {
	_, q := files.QueueOf(loadQueues(), mediaID)
	return previewWholeTitle(configs, mediaID, query, q, aliases)
}

// PreviewWholeTitleTorrentsInQueue is PreviewWholeTitleTorrents searched in queue's Nyaa categories
// and ranked by its priorities instead of the anime's own queue's: Add anime searches before the
// anime is in the queue it chose (decisions/164, decisions/180). An unknown queue searches and ranks
// as the default one.
func PreviewWholeTitleTorrentsInQueue(configs *files.Config, mediaID int, query, queue string, aliases ...string) (WholeTitlePreview, error) {
	q, _ := files.FindQueue(loadQueues(), queue)
	return previewWholeTitle(configs, mediaID, query, q, aliases)
}

func previewWholeTitle(configs *files.Config, mediaID int, query string, queue files.DownloadQueue, aliases []string) (WholeTitlePreview, error) {
	ranking, fallback := queue.Priorities, fallbackFor(queue.Limited(configs), searchSections(configs, queue))
	// The queue's own limits judge the list, as the pass does (decisions/197).
	configs = queue.Limited(configs)
	empty := WholeTitlePreview{}
	anime, err := anilist.GetMediaByID(mediaID, anilist.PriorityCritical)
	if err != nil && !errors.Is(err, anilist.ErrFromCache) {
		return empty, fmt.Errorf("failed to fetch anime %d from AniList: %w", mediaID, err)
	}
	if anime == nil {
		return empty, notOnAniList(mediaID)
	}
	media := pickerMediaFrom(anime)
	// The anime's filters walk the categories as in the pass: a category whose releases they all
	// refuse sends the search on (decisions/200).
	af := filtersFor(configs, mediaID, isAnimeMovie(*anime))
	if af != nil {
		fallback.counts = af.counts
	}

	used := strings.TrimSpace(query)
	// results are what the pass could take; above are the packs only the pack ceiling refuses,
	// offered after them for "download anyway" (decisions/197).
	var results, above []nyaa.TorrentResult
	if isAnimeMovie(*anime) {
		if used == "" {
			used, results, err = previewInSections(fallback, func(scope nyaa.Scope) (string, []nyaa.TorrentResult, error) {
				return previewSearchWithVariants(anime.Media.Title, matchNames{aliases: aliases}, func(title string) ([]nyaa.TorrentResult, error) {
					return nyaa.ScrapNyaaForMovie(scope, title, true)
				}, nyaa.SortTorrentResults)
			})
		} else {
			results, err = previewQueryInSections(fallback, func(scope nyaa.Scope) ([]nyaa.TorrentResult, error) {
				return nyaa.ScrapNyaaForMovie(scope, used, true)
			})
		}
		if err != nil {
			return WholeTitlePreview{Query: used, Media: media}, wrapNyaaSearchError(err)
		}
		results, _ = filterSearchResults(rankResults(results, ranking), configs.MaxEpisodeTorrentSizeGB, configs.MinSeeders)
	} else {
		season, part := seasonPartOf(anime.Media)
		if used == "" {
			used, results, err = previewInSections(fallback, func(scope nyaa.Scope) (string, []nyaa.TorrentResult, error) {
				return previewSearchWithVariants(anime.Media.Title, animeNames(anime.Media, aliases), func(title string) ([]nyaa.TorrentResult, error) {
					return nyaa.ScrapNyaaForAnime(scope, title, nil, season, part)
				}, nyaa.SortTorrentResults)
			})
		} else {
			results, err = previewQueryInSections(fallback, func(scope nyaa.Scope) ([]nyaa.TorrentResult, error) {
				return nyaa.ScrapNyaaForAnime(scope, used, nil, nil, nil)
			})
		}
		if err != nil {
			return WholeTitlePreview{Query: used, Media: media}, wrapNyaaSearchError(err)
		}
		// Ranked as the pass ranks this anime: the list is the pass's own choice offered to confirm
		// (decisions/160).
		ranked := rankResults(results, ranking)
		packs, _, _ := partitionSearchResults(configs, *anime, season, ranked)
		results = packs
		above = packsAboveCeiling(configs, *anime, season, ranked)
	}

	// Grouped by filter, then cut: the release the best filter takes must not fall off the list for
	// ranking ninth. The descriptions are read like the check's, one budget for the whole open
	// (decisions/216).
	af = af.withReads(maxDescriptionReads)
	items := capCandidates(filterGroups(af, results))
	for _, c := range capCandidates(filterGroups(af, above)) {
		c.AboveCeiling = true
		items = append(items, c)
	}
	return WholeTitlePreview{Query: used, Media: media, Items: items}, nil
}

// packsAboveCeiling is the packs of results the pass would take but for the pack ceiling: the
// season filter and the seeders floor still apply, only the size is lifted. Ranked as results.
func packsAboveCeiling(configs *files.Config, anime anilist.MediaList, season *int, results []nyaa.TorrentResult) []nyaa.TorrentResult {
	if configs == nil || configs.MaxBatchTorrentSizeGB <= 0 {
		return nil
	}
	lifted := *configs
	lifted.MaxBatchTorrentSizeGB = 0
	all, _, _ := partitionSearchResults(&lifted, anime, season, results)
	limit := int64(configs.MaxBatchTorrentSizeGB * (1 << 30))
	var out []nyaa.TorrentResult
	for _, tr := range all {
		if tr.Size > limit {
			out = append(out, tr)
		}
	}
	return out
}

// ErrNotOnAniList is the error of a media id AniList doesn't know: the API answers 404
// ANIME_NOT_FOUND on it, by errors.Is, never by its text.
var ErrNotOnAniList = errors.New("the anime does not exist on AniList")

// notOnAniList is ErrNotOnAniList for one media id, with the id in its message.
type notOnAniList int

func (e notOnAniList) Error() string {
	return fmt.Sprintf("anime %d does not exist on AniList", int(e))
}

func (notOnAniList) Is(target error) bool { return target == ErrNotOnAniList }

// PreviewEpisodeTorrents lists the torrents for one episode, the single-episode picker (v0.2.0):
// with no query, the pass's own single-episode search (searchNyaaForSingleEpisode, fallbacks
// included) ranked as the pass ranks; with a query, Nyaa searched for it and filtered to the
// episode. Every result is listed, the size and seeder limits included: a hand pick ignores them
// (decisions/160).
func PreviewEpisodeTorrents(configs *files.Config, mediaID, episode int, query string, aliases ...string) (WholeTitlePreview, error) {
	empty := WholeTitlePreview{}
	anime, err := anilist.GetMediaByID(mediaID, anilist.PriorityCritical)
	if err != nil && !errors.Is(err, anilist.ErrFromCache) {
		return empty, fmt.Errorf("failed to fetch anime %d from AniList: %w", mediaID, err)
	}
	if anime == nil {
		return empty, notOnAniList(mediaID)
	}
	media := pickerMediaFrom(anime)
	total := anilist.LastAiredEpisode(*anime)
	used := strings.TrimSpace(query)
	season, part := seasonPartOf(anime.Media)
	// Any row counts: the episode picker lists what a click may choose, limits aside (decisions/160).
	fallback := animeFallback(configs, mediaID).anyRow()
	var results []nyaa.TorrentResult
	if used == "" {
		results, _ = splitUnsure(searchNyaaForSingleEpisode(fallback, anilist.AiringNode{Episode: episode}, anime.Media, aliases, total))
		if len(results) == 0 {
			// The pass's search swallows Nyaa's errors: an empty list must still tell an outage from
			// "no release" (previewSearchWithVariants exists for the same reason). The first category
			// is the one every search asks.
			if _, _, err := previewSearchWithVariants(anime.Media.Title, matchNames{aliases: aliases}, func(title string) ([]nyaa.TorrentResult, error) {
				return nyaa.ScrapNyaa(fallback.scopes()[0], title, episode, season, part, total)
			}, nil); err != nil {
				return WholeTitlePreview{Media: media}, wrapNyaaSearchError(err)
			}
		}
	} else {
		// The typed query as is, but with the anime's season and part: the single-episode scrape
		// reads a missing season as season 1 and would drop a sequel's rows (decisions/108).
		results, err = previewQueryInSections(fallback, func(scope nyaa.Scope) ([]nyaa.TorrentResult, error) {
			return nyaa.ScrapNyaa(scope, used, episode, season, part, total)
		})
		if err != nil {
			return WholeTitlePreview{Query: used, Media: media}, wrapNyaaSearchError(err)
		}
	}
	results = rankResults(results, queueRanking(mediaID))
	return WholeTitlePreview{Query: used, Media: media, Items: capCandidates(filterGroups(filtersFor(configs, mediaID, isAnimeMovie(*anime)).withReads(maxDescriptionReads), results))}, nil
}

func wrapNyaaSearchError(err error) error {
	if errors.Is(err, nyaa.ErrNyaaUnavailable) {
		return fmt.Errorf("failed to search nyaa: %w", err)
	}
	return fmt.Errorf("failed to search nyaa: %w: %v", nyaa.ErrNyaaUnavailable, err)
}

// previewSearchWithVariants is the title-variant search for the picker: every variant, aliases last,
// the sure rows of all of them ranked together by rank, like the pass (decisions/076). Unlike
// searchNyaaWithVariants it surfaces a total Nyaa failure (every variant errored), so the picker can
// show "Nyaa down" instead of an empty list. Unsure rows are left out: a picker never lists them,
// they wait for review (decisions/172). The query it reports is the first variant, the one the
// picker shows to edit.
func previewSearchWithVariants(titles anilist.Title, names matchNames, searchFn nyaaSearchFunc, rank func([]nyaa.TorrentResult) []nyaa.TorrentResult) (string, []nyaa.TorrentResult, error) {
	variants := names.variants(titles)
	if len(variants) == 0 {
		return "", nil, nil
	}
	set := names.titleSet(titles)

	var lastErr error
	errored := 0
	var all []nyaa.TorrentResult
	for i, variant := range variants {
		logger.Logger.Debug().
			Str("title", variant).
			Int("attempt", i+1).
			Int("total_attempts", len(variants)).
			Msg("Preview search with title variant")

		result, err := searchFn(variant)
		if err != nil {
			logger.Logger.Debug().
				Err(err).
				Str("title", variant).
				Int("attempt", i+1).
				Msg("Error searching Nyaa for preview")
			lastErr = err
			errored++
			continue
		}
		sure, _ := splitUnsure(rejudgeUnsure(result, set))
		all = append(all, sure...)
	}
	if errored == len(variants) {
		return variants[0], nil, lastErr
	}
	all = withoutSeenMagnets(all)
	if len(all) > 0 && rank != nil {
		all = rank(all)
	}
	return variants[0], all, nil
}

// previewInSections is categoryFallback.run for the picker, so it offers releases from the category
// the pass would take from: the first category that found something wins, with the query it used.
// An error from Nyaa ends the walk: with nothing found before it, it is returned, so the picker
// says Nyaa is down instead of offering a later category's releases.
func previewInSections(fallback categoryFallback, search func(nyaa.Scope) (string, []nyaa.TorrentResult, error)) (string, []nyaa.TorrentResult, error) {
	firstUsed, first := "", []nyaa.TorrentResult(nil)
	for i, scope := range fallback.scopes() {
		used, results, err := search(scope)
		if i == 0 {
			firstUsed = used
		}
		if err == nil && fallback.found(results) {
			return used, results, nil
		}
		if first == nil && len(results) > 0 {
			firstUsed, first = used, results
		}
		if err != nil {
			if first != nil {
				return firstUsed, first, nil
			}
			return used, nil, err
		}
	}
	return firstUsed, first, nil
}

// previewQueryInSections is previewInSections for a typed query, which has no title variants.
func previewQueryInSections(fallback categoryFallback, search func(nyaa.Scope) ([]nyaa.TorrentResult, error)) ([]nyaa.TorrentResult, error) {
	_, results, err := previewInSections(fallback, func(scope nyaa.Scope) (string, []nyaa.TorrentResult, error) {
		results, err := search(scope)
		// A typed query's unsure rows are left out too: a picker lists sure candidates (decisions/172).
		sure, _ := splitUnsure(results)
		return "", sure, err
	})
	return results, err
}

// filterGroups is the picker's list grouped by the filter each release matches (decisions/200): best
// filter priority first, the ranking's order inside a group, the releases no filter accepts last
// with the field that refused them. With no filter for the anime it is the ranked list as is.
func filterGroups(af *animeFilters, results []nyaa.TorrentResult) []TorrentCandidate {
	items := toCandidates(results)
	if af == nil {
		return items
	}
	for i, tr := range results {
		v := af.judge(tr, episodesCovered(tr, af.movie))
		if v.ok {
			items[i].Filter, items[i].FilterPriority = v.filter.Name, v.priority
		} else {
			items[i].Rejected, items[i].FailedField = true, v.failed
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Rejected != items[j].Rejected {
			return !items[i].Rejected
		}
		return items[i].FilterPriority > items[j].FilterPriority
	})
	return items
}

// capCandidates keeps the first maxTorrentCandidates.
func capCandidates(items []TorrentCandidate) []TorrentCandidate {
	if len(items) > maxTorrentCandidates {
		return items[:maxTorrentCandidates]
	}
	return items
}

func toCandidates(results []nyaa.TorrentResult) []TorrentCandidate {
	if len(results) == 0 {
		return nil
	}
	out := make([]TorrentCandidate, len(results))
	for i, tr := range results {
		info := nyaa.ExtractBatchInfo(tr.Name)
		resolution := ""
		if tr.Resolution != nil {
			resolution = *tr.Resolution
		}
		out[i] = TorrentCandidate{
			Name:       tr.Name,
			Magnet:     tr.MagnetLink,
			SizeBytes:  tr.Size,
			Seeders:    nyaa.ParseSeeders(tr.Seeders),
			Leechers:   tr.Leechers,
			Fansub:     tr.Fansub,
			Resolution: resolution,
			IsBatch:    tr.IsBatch,
			RangeStart: info.StartEpisode,
			RangeEnd:   info.EndEpisode,
			NyaaID:     nyaa.ParseNyaaID(tr.DetailURL),
			Category:   tr.Category,
		}
	}
	return out
}
