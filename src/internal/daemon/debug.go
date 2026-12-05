package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// DebugSummary is the machine-readable summary of a RunAnimeDebug pass,
// written to summary.json by the caller.
type DebugSummary struct {
	AnimeID   int                  `json:"anime_id"`
	AnimeName string               `json:"anime_name"`
	Episodes  []EpisodeDebugResult `json:"episodes"`
}

// EpisodeDebugResult is the per-episode outcome. MagnetsFound is only
// meaningful when WouldSearch is true — episodes skipped (not aired,
// already watched, etc.) always report 0. The skip reason itself is in
// debug.jsonl (shouldSkipEpisode already logs it), not duplicated here.
//
// Picked is the torrent the real pass would download first — the top candidate after ranking. It
// is what the golden set (golden_test.go) pins: "found something" is not the outcome that breaks,
// "found the right one" is.
type EpisodeDebugResult struct {
	Episode      int    `json:"episode"`
	WouldSearch  bool   `json:"would_search"`
	MagnetsFound int    `json:"magnets_found"`
	Picked       string `json:"picked,omitempty"`
	// AwaitingApproval: Picked is over ask_first_above_gb, so the pass would hold it for the user's
	// OK instead of adding it (decisions/196). Picked stays the release, so the golden set keeps
	// pinning the search and the match, not the size switch.
	AwaitingApproval bool `json:"awaiting_approval,omitempty"`
	// InShoko: the user already has it in Shoko, so the pass would not search for it (decisions/147).
	InShoko bool `json:"in_shoko,omitempty"`
}

// RunAnimeDebug reproduces the real search/match pipeline for a single anime
// and logs the AniList response, every raw Nyaa row, and which results
// matched — without touching the torrent client or episodes.json. No download
// is attempted. Returns a DebugSummary for the caller to persist alongside the
// log trace.
//
// ponytail: episodes are always treated as not-yet-downloaded (no
// episodes.json / torrent-client check). Add it if this tool starts producing
// false positives in practice.
func RunAnimeDebug(animeId int, configs *files.Config, fileManager FileManagerInterface, inShoko *ShokoService) (*DebugSummary, error) {
	logger.Logger.Warn().Msg("Debug mode: episodes are always treated as not-yet-downloaded. Results may differ from a real run for that reason.")

	details, err := resolveAnimeDetails(fileManager, animeId, configs)
	if err != nil {
		return nil, err
	}

	if raw, err := json.Marshal(details.mediaList); err == nil {
		logger.Logger.Info().RawJSON("anilist_response", raw).Msg("Fetched anime from AniList")
	}

	anime := details.mediaList
	animeTitle := details.title

	summary := &DebugSummary{AnimeID: animeId, AnimeName: animeTitle}

	// Mirrors processAnimeEpisodes: the synthetic list, not the raw schedule nodes. Iterating
	// AiringSchedule.Nodes here would report a pipeline the daemon doesn't run — on One Piece,
	// "searched 1123..1147" when production searches from 1. savedEpisodes is nil on purpose: debug
	// already states it treats every episode as not downloaded, and without it firstEpisodeToConsider
	// resolves to Progress+1.
	episodes := anilist.EpisodeList(anime, firstEpisodeToConsider(anime, nil))

	maxEpisodes := effectiveMax(configs, episodes)

	// The SAME function as production: debug reported the wrong pipeline back when this part was a
	// copy kept in sync by hand. savedEpisodes/torrents/keepSet/blocked are empty because debug
	// already states it treats every episode as not downloaded.
	// The episodes in Shoko leave the list as in the pass (decisions/147), read from the last sync:
	// a dry run doesn't sync.
	var animeSettings files.AnimeSettings
	if all, err := fileManager.LoadAllAnimeSettings(); err == nil {
		animeSettings = all[animeId]
	}
	owned := inShoko.OwnedFromLastSync(configs, anime, animeSettings)
	pending := withoutOwnedElsewhere(episodes, owned, anime.Media.Id, nil)
	maxEpisodes = effectiveMax(configs, pending)
	sel := selectEpisodes(configs, maxEpisodes, anime, pending, nil, nil, nil, nil, nil)

	wouldSearch := make(map[int]bool, len(sel.toDownload))
	for _, ep := range sel.toDownload {
		wouldSearch[ep.Episode] = true
	}
	for _, ep := range episodes {
		_, inShokoEp := owned[ep.Episode]
		summary.Episodes = append(summary.Episodes, EpisodeDebugResult{
			Episode:     ep.Episode,
			WouldSearch: wouldSearch[ep.Episode],
			InShoko:     inShokoEp,
		})
	}
	episodesToDownload := sel.toDownload

	logger.Logger.Info().
		Str("anime", animeTitle).
		Int("episodes_would_search", len(episodesToDownload)).
		Msg("Episodes selected for search (before Nyaa)")

	if len(episodesToDownload) == 0 {
		logger.Logger.Warn().
			Str("anime", animeTitle).
			Msg("No episodes selected to search — check progress/excluded-list/airing-time in the AniList response above")
		return summary, nil
	}

	searcher := animeSearcher(configs, anime, AnimeAliases(fileManager, configs, anime.Media.Id)...)
	// The anime's queue's own limits, as the pass judges it (decisions/197).
	configs = animeConfig(configs, anime.Media.Id)
	synonyms := anime.Media.OwnSynonyms()
	season, part := ExtractAnimeSeasonPart(anime.Media.Title, synonyms)

	// Same flow as production, without the second selection: debug has no saved records to account for
	// (it already states it treats every episode as not downloaded). The one re-selection is the
	// Shoko episodes a chosen pack brings, when the anime keeps them (decisions/149).
	var magnetsForEpisodes map[int]resolvedMagnets
	if isAnimeMovie(anime) {
		episodesToDownload, magnetsForEpisodes, _ = resolveMovie(configs, anime, animeTitle, episodesToDownload, searcher)
	}
	if magnetsForEpisodes == nil {
		// Unsure rows are held for review by the pass, never candidates (decisions/172).
		found, _ := splitUnsure(searcher.searchAnime(anime.Media, episodeNumbers(episodesToDownload)))
		// The anime's filters, as in the pass; each refused release is logged with its field
		// (decisions/200).
		logFilterVerdicts(searcher.filters, animeTitle, found)
		accepted, _ := searcher.filters.apply(rankResults(found, searcher.ranking))
		packs, singles, _ := partitionSearchResults(configs, anime, season, accepted)
		if windowPacks, ok := packsForWindow(packs, mediaTotalEpisodes(anime), episodesToDownload); !isAnimeMovie(anime) && ok {
			firstPending := episodesToDownload[0].Episode
			// Same numbering axis as production: without it debug would report "no pack covers" for every
			// entry whose pack is numbered by season or by series (packAxis).
			axis := newPackAxis(anime, part, resolveSeriesIndex([]int{animeId}, nil), mediaTotalEpisodes(anime))
			// A pack the user skipped leaves the window to the next one, as in the pass (decisions/196).
			windowPacks = withoutUserSkipped(anime.Media.Id, windowPacks)
			if batches := chooseCoveringPacks(configs, nil, nil, windowPacks, packDetail(searcher, mediaTotalEpisodes(anime)), axis, firstPending, packWindowEnd(configs, episodesToDownload)); batches.len() > 0 {
				// The episodes in Shoko the pack brings join it when the anime keeps them, through
				// the same checks as the pass's second selection (decisions/149); their row keeps
				// would_search false.
				if configs.KeepsShokoPackEpisodes(animeSettings) {
					walk := withShokoEpisodesInPacks(episodesToDownload, episodes, owned, axis, batches)
					episodesToDownload = selectEpisodes(configs, len(episodes)+1, anime, walk, nil, nil, nil, nil, nil).toDownload
				}
				episodesToDownload, magnetsForEpisodes = assignBatches(animeTitle, axis, episodesToDownload, batches)
			}
		}
		if magnetsForEpisodes == nil {
			magnetsForEpisodes = magnetsByEpisode(singles, episodesToDownload)
		}
	}

	// Series size, only so the search can decide the zero-padding of the episode query.
	seriesLength := anilist.LastAiredEpisode(anime)

	type searchResult struct {
		found    int
		picked   string
		awaiting bool
	}
	resultByEpisode := make(map[int]searchResult, len(episodesToDownload))
	for _, ep := range episodesToDownload {
		resolved := magnetsForEpisodes[ep.Episode]
		// The pass's ask-first gate (decisions/196): a skipped release is left out, and a best
		// candidate over the size is what the pass would hold.
		magnets, ask, _ := askFirst(configs, anime.Media.Id, resolved.candidates)

		// Same fallback as processAnimeEpisodes: the multi search carries no episode number in the query,
		// and in a long series the first pages sorted by seeders are only the recent episodes.
		// searchSingleEpisode is what carries the zero-padding (decisions/056). Without this call
		// debug reported "0 magnets" on One Piece/Naruto because it hadn't searched, not because Nyaa
		// didn't have them.
		if len(magnets) == 0 && ask == nil {
			found, _ := splitUnsure(searcher.searchSingleEpisode(ep, anime.Media, seriesLength))
			logFilterVerdicts(searcher.filters, animeTitle, found)
			accepted, _ := searcher.filters.apply(rankResults(found, searcher.ranking))
			magnets, _ = filterSearchResults(accepted, configs.MaxEpisodeTorrentSizeGB, configs.MinSeeders)
			magnets, ask, _ = askFirst(configs, anime.Media.Id, magnets)
		}

		r := searchResult{found: len(magnets)}
		switch {
		case ask != nil:
			r.found, r.picked, r.awaiting = len(magnets)+1, ask.Name, true
			logger.Logger.Info().Str("anime", animeTitle).Int("episode", ep.Episode).Str("torrent", ask.Name).Msg("Debug: the pass would hold this release for the user's OK (ask_first_above_gb)")
		case len(magnets) > 0:
			r.picked = magnets[0].Name
		}
		resultByEpisode[ep.Episode] = r
		logger.Logger.Info().
			Str("anime", animeTitle).
			Int("episode", ep.Episode).
			Int("magnets_found", len(magnets)).
			Msg("Debug result for episode")
	}

	for i := range summary.Episodes {
		if r, ok := resultByEpisode[summary.Episodes[i].Episode]; ok {
			summary.Episodes[i].MagnetsFound = r.found
			summary.Episodes[i].Picked = r.picked
			summary.Episodes[i].AwaitingApproval = r.awaiting
		}
	}

	return summary, nil
}

var debugDirPattern = regexp.MustCompile(`^\.debug_(\d+)_(\d+)$`)

// NextDebugDir returns the next available ".debug_<animeId>_N" directory
// name (not yet created) for animeId inside baseDir, scanning for existing
// ones so repeated debug runs don't clobber each other's output.
func NextDebugDir(baseDir string, animeId int) (string, error) {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return "", fmt.Errorf("failed to read directory %s: %w", baseDir, err)
	}

	max := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		m := debugDirPattern.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		id, err := strconv.Atoi(m[1])
		if err != nil || id != animeId {
			continue
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		if n > max {
			max = n
		}
	}

	return fmt.Sprintf(".debug_%d_%d", animeId, max+1), nil
}

// WriteDebugSummary marshals summary to <dir>/summary.json.
func WriteDebugSummary(dir string, summary *DebugSummary) error {
	data, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal debug summary: %w", err)
	}

	path := filepath.Join(dir, "summary.json")
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write debug summary: %w", err)
	}

	return nil
}

// logFilterVerdicts logs what the anime's filters said of each release: the filter that took it, or
// the field that refused it (decisions/200). Nothing with no filter.
func logFilterVerdicts(af *animeFilters, animeTitle string, results []nyaa.TorrentResult) {
	if af == nil {
		return
	}
	for _, tr := range results {
		v := af.judge(tr, episodesCovered(tr, af.movie))
		if v.ok {
			logger.Logger.Info().Str("anime", animeTitle).Str("torrent", tr.Name).Str("filter", v.filter.Name).Int("priority", v.priority).Msg("Debug: filter accepts")
			continue
		}
		logger.Logger.Info().Str("anime", animeTitle).Str("torrent", tr.Name).Str("field", v.failed).Msg("Debug: no filter accepts")
	}
}
