package daemon

import (
	"slices"
	"sync"
	"time"

	"AutoAnimeDownloader/src/internal/anilist"
	"AutoAnimeDownloader/src/internal/files"
	"AutoAnimeDownloader/src/internal/logger"
	"AutoAnimeDownloader/src/internal/nyaa"
)

// checkRows is what one check matches offline (decisions/190): the last day's stored sweeps for
// every anime, every stored sweep for an anime the check hasn't seen before (decisions/194), and
// the RSS feeds for an airing anime with the right-away download on (decisions/193). Built once
// per check, read by the parallel anime.
type checkRows struct {
	sweep *nyaa.Offline
	// sweepRows feeds the per-anime pools that add rows to it.
	sweepRows []nyaa.Row
	// feeds are the RSS rows by category, read at the check's start for the categories the
	// right-away anime search.
	feeds map[string][]nyaa.Row
	// known is the anime the queue has seen; nil = no queue: nothing is new.
	known map[int]bool

	allOnce sync.Once
	all     *nyaa.Offline
}

// rightAway reports whether queue's anime take an airing episode from the RSS feed: the queue's
// own setting, else config.json's (decisions/193).
func rightAway(configs *files.Config, queue files.DownloadQueue) bool {
	if queue.RightAway != nil {
		return *queue.RightAway
	}
	return configs.RightAwayAiring
}

func isAiring(anime anilist.MediaList) bool {
	return anime.Media.Status == anilist.MediaStatusReleasing
}

// newCheckRows reads what the check matches: the stored sweeps (no network) and, when an airing
// anime has the right-away download on, one RSS request per category its searches read.
func newCheckRows(configs *files.Config, animes []anilist.MediaList, queues []files.DownloadQueue, now time.Time) *checkRows {
	rows := sweepRows(now)
	c := &checkRows{sweep: nyaa.NewOffline(rows), sweepRows: rows, known: knownAnimes(), feeds: map[string][]nyaa.Row{}}
	var categories []string
	for _, a := range animes {
		if !isAiring(a) {
			continue
		}
		_, q := files.QueueOf(queues, a.Media.Id)
		if !rightAway(configs, q) {
			continue
		}
		// The first category only: offline searches judge no other (decisions/190).
		if cat := searchSections(configs, q).Normalized().Categories[0]; !slices.Contains(categories, cat) {
			categories = append(categories, cat)
		}
	}
	for _, cat := range categories {
		feed, err := nyaa.ReadFeed(cat)
		if err != nil {
			logger.Logger.Warn().Err(err).Str("category", cat).Msg("Failed to read Nyaa's RSS feed; the right-away download waits for the next check")
			continue
		}
		for i := range feed {
			feed[i].ReadAt = now
		}
		c.feeds[cat] = feed
	}
	return c
}

// isNew reports an anime the queue hasn't seen.
func (c *checkRows) isNew(id int) bool {
	return c.known != nil && !c.known[id]
}

// allRows is every stored sweep, read once per check, for the anime it hasn't seen.
func (c *checkRows) allRows() *nyaa.Offline {
	c.allOnce.Do(func() { c.all = nyaa.NewOffline(allSweepRows()) })
	return c.all
}

// offlineFor is the rows anime's searches judge in this check.
func (c *checkRows) offlineFor(configs *files.Config, anime anilist.MediaList, queue files.DownloadQueue) *nyaa.Offline {
	if c.isNew(anime.Media.Id) {
		return c.allRows()
	}
	if len(c.feeds) == 0 || !isAiring(anime) || !rightAway(configs, queue) {
		return c.sweep
	}
	rows := append(slices.Clone(c.sweepRows), c.feeds[searchSections(configs, queue).Normalized().Categories[0]]...)
	return nyaa.NewOffline(rows)
}

// offlineSearcher is the check's searcher for anime: queue's ranking and categories, judging the
// stored rows instead of Nyaa's pages. No miss backoff: nothing goes online. A pack's file list is
// still read from its Nyaa page when its name has no range: the page opened only when needed.
func (c *checkRows) offlineSearcher(configs *files.Config, anime anilist.MediaList, queue files.DownloadQueue, aliases []string, now time.Time) nyaaSearcher {
	fb := fallbackFor(configs, searchSections(configs, queue))
	fb.offline = c.offlineFor(configs, anime, queue)
	s := defaultNyaaSearcherFor(fb, aliases)
	s.ranking = queue.Priorities
	s.misses = nil
	if configs.AiringPick == files.AiringPickWait && isAiring(anime) {
		s = withAiringWait(s, anime, time.Duration(configs.AiringWaitHours)*time.Hour, now)
	}
	return s
}

// withAiringWait drops, for an airing episode, the rows read less than wait after it aired
// (decisions/192): a sweep read too soon after the episode only has its first releases, and the
// episode waits for a later read, a later sweep or the search queue.
func withAiringWait(s nyaaSearcher, anime anilist.MediaList, wait time.Duration, now time.Time) nyaaSearcher {
	airedAt := map[int]time.Time{}
	for _, n := range anilist.EpisodeList(anime, 1) {
		if n.AiringAt > 0 {
			airedAt[n.Episode] = time.Unix(n.AiringAt, 0)
		}
	}
	tooSoon := func(tr nyaa.TorrentResult, aired time.Time) bool {
		read := tr.ReadAt
		if read.IsZero() {
			read = now
		}
		return read.Sub(aired) < wait
	}
	anime0, single0 := s.searchAnime, s.searchSingleEpisode
	s.searchAnime = func(titles anilist.Title, synonyms []string, episodes []int) []nyaa.TorrentResult {
		return slices.DeleteFunc(anime0(titles, synonyms, episodes), func(tr nyaa.TorrentResult) bool {
			if tr.IsBatch || tr.Episode == nil {
				return false
			}
			aired, ok := airedAt[*tr.Episode]
			return ok && tooSoon(tr, aired)
		})
	}
	s.searchSingleEpisode = func(ep anilist.AiringNode, media anilist.Media, totalEpisodes int) []nyaa.TorrentResult {
		results := single0(ep, media, totalEpisodes)
		if ep.AiringAt <= 0 {
			return results
		}
		aired := time.Unix(ep.AiringAt, 0)
		return slices.DeleteFunc(results, func(tr nyaa.TorrentResult) bool { return tooSoon(tr, aired) })
	}
	return s
}
