package daemon

import (
	"slices"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// checkRows is what one check matches offline (decisions/190): the last day's stored sweeps for
// every anime, every stored sweep for an anime the check hasn't seen before (decisions/194), the
// sweeps since an airing episode aired for an anime that waits for the full first-day set
// (decisions/192), and the RSS feeds for an airing anime with the right-away download on
// (decisions/193). Built once per check, read by the parallel anime.
type checkRows struct {
	now   time.Time
	sweep pool
	// feeds are the RSS rows by category, read at the check's start for the categories the
	// right-away anime search.
	feeds map[string][]nyaa.Row
	// known is the anime the queue has seen; nil = no queue: nothing is new.
	known map[int]bool
	// awaitingFirst is the anime that joined the queue as new and haven't had their first online
	// search yet (decisions/194).
	awaitingFirst map[int]bool

	allOnce  sync.Once
	all      pool
	waitOnce sync.Once
	wait     pool
}

// pool is a set of stored rows and the latest read of Nyaa they come from (a sweep that read no
// new upload counts): the airing wait asks whether that read came long enough after an episode
// aired (decisions/192).
type pool struct {
	rows    []nyaa.Row
	offline *nyaa.Offline
	read    time.Time
	// from is the oldest upload among the rows: the start of the window they cover. An episode that
	// aired before it may have its releases outside them (decisions/194).
	from time.Time
}

func newPool(rows []nyaa.Row, read time.Time) pool {
	p := pool{rows: rows, offline: nyaa.NewOffline(rows), read: read}
	for _, r := range rows {
		if !r.Date.IsZero() && (p.from.IsZero() || r.Date.Before(p.from)) {
			p.from = r.Date
		}
	}
	return p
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

// waitsForTheFullSet reports an anime whose airing episodes are picked only once Nyaa was read
// airing_wait_hours after they aired (decisions/192).
func waitsForTheFullSet(configs *files.Config, anime anilist.MediaList) bool {
	return configs.AiringPick == files.AiringPickWait && isAiring(anime)
}

// newCheckRows reads what the check matches: the stored sweeps (no network) and, when an airing
// anime has the right-away download on, one RSS request per category its searches read.
func newCheckRows(configs *files.Config, animes []anilist.MediaList, queues []files.DownloadQueue, now time.Time) *checkRows {
	c := &checkRows{now: now, sweep: sweepRows(now), feeds: map[string][]nyaa.Row{}}
	c.known, c.awaitingFirst = knownAnimes()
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
		c.feeds[cat] = feed
	}
	return c
}

// isNew reports an anime the queue hasn't seen.
func (c *checkRows) isNew(id int) bool {
	return c.known != nil && !c.known[id]
}

// allRows is every stored sweep, read once per check, for the anime it hasn't seen.
func (c *checkRows) allRows() pool {
	c.allOnce.Do(func() { c.all = allSweepRows() })
	return c.all
}

// waitRows is the sweeps read since an episode that is due now may have aired, for the anime that
// wait for the full first-day set (decisions/192). The first read at least wait after airing comes
// within a day of airing+wait (one sweep a day), and the check matches a day's sweeps: so the
// sweeps read since 2 days + wait ago hold every upload since such an episode aired, its first
// wave, read too soon to count on its own, included.
func (c *checkRows) waitRows(wait time.Duration) pool {
	c.waitOnce.Do(func() {
		c.wait = c.sweep
		if s := sweepStore.Load(); s != nil {
			if rows, readAt, err := s.Recent(c.now.Add(-2*sweepRematchWindow - wait)); err == nil {
				c.wait = newPool(animeRows(rows), readAt)
			}
		}
	})
	return c.wait
}

// offlineFor is the rows anime's searches judge in this check: their rows, when they were last read
// and the oldest upload among them (pool.from).
func (c *checkRows) offlineFor(configs *files.Config, anime anilist.MediaList, queue files.DownloadQueue) pool {
	base := c.sweep
	switch {
	case c.isNew(anime.Media.Id):
		base = c.allRows()
	case waitsForTheFullSet(configs, anime):
		base = c.waitRows(time.Duration(configs.AiringWaitHours) * time.Hour)
	}
	if !isAiring(anime) || !rightAway(configs, queue) {
		return base
	}
	feed, ok := c.feeds[searchSections(configs, queue).Normalized().Categories[0]]
	if !ok {
		return base
	}
	return newPool(append(slices.Clone(base.rows), feed...), c.now)
}

// offlineSearcher is the check's searcher for anime: queue's ranking and categories, judging the
// stored rows instead of Nyaa's pages. No miss backoff: nothing goes online. A pack's file list is
// still read from its Nyaa page when its name has no range: the page opened only when needed.
func (c *checkRows) offlineSearcher(configs *files.Config, anime anilist.MediaList, queue files.DownloadQueue, aliases []string) nyaaSearcher {
	fb := fallbackFor(queue.Limited(configs), searchSections(configs, queue))
	af := filtersFor(configs, anime.Media.Id, isAnimeMovie(anime))
	if af != nil {
		fb.counts = af.counts
	}
	rows := c.offlineFor(configs, anime, queue)
	fb.offline = rows.offline
	s := defaultNyaaSearcherFor(fb, aliases)
	s.ranking = queue.Priorities
	s.filters = af
	s.misses = nil
	if id := anime.Media.Id; c.isNew(id) || c.awaitingFirst[id] {
		// Until its first online search, a new anime's old episodes stay out of every check, not
		// only the first: a late re-upload in a later day's sweep is the same trap. The window is
		// what the store and the rows judged cover: every stored sweep, and the RSS feed on top for
		// a right-away anime, which covers its newest episode even before the first sweep.
		s = withinStoredWindow(s, anime, earliest(c.allRows().from, rows.from))
	}
	if waitsForTheFullSet(configs, anime) {
		s = withAiringWait(s, anime, time.Duration(configs.AiringWaitHours)*time.Hour, rows.read)
	}
	return s
}

// earliest is the earlier of two times, a zero one left out.
func earliest(a, b time.Time) time.Time {
	switch {
	case a.IsZero():
		return b
	case b.IsZero() || a.Before(b):
		return a
	}
	return b
}

// withinStoredWindow keeps a new anime's local look to the episodes that aired inside the window
// the stored sweeps cover, from on (decisions/194). An episode that aired before it, or has no
// airing date, had its releases uploaded before the store begins, so the store only holds its late
// re-uploads: 207329's October episodes took Doomdos' 2160p re-uploads (7 seeders) while Judas'
// 300-seeder releases sat outside it. Such an episode is left missing, and the search queue
// searches it online. Only the episodes after the watched ones count. While the anime has such an
// episode, no pack or movie is taken from the store either: the online search sees every one (a
// movie has no airing date, so it always goes online; EpisodeList gives one AniList lists no
// episode for its episode 1, decisions/242).
func withinStoredWindow(s nyaaSearcher, anime anilist.MediaList, from time.Time) nyaaSearcher {
	old := map[int]bool{}
	for _, n := range EpisodeList(anime, firstEpisodeToConsider(anime, nil)) {
		if n.AiringAt <= 0 || from.IsZero() || time.Unix(n.AiringAt, 0).Before(from) {
			old[n.Episode] = true
		}
	}
	if len(old) == 0 {
		return s
	}
	anime0, single0 := s.searchAnime, s.searchSingleEpisode
	s.searchAnime = func(media anilist.Media, episodes []int) []nyaa.TorrentResult {
		return slices.DeleteFunc(anime0(media, episodes), func(tr nyaa.TorrentResult) bool {
			return tr.IsBatch || tr.Episode == nil || old[*tr.Episode]
		})
	}
	s.searchSingleEpisode = func(ep anilist.AiringNode, media anilist.Media, totalEpisodes int) []nyaa.TorrentResult {
		if old[ep.Episode] {
			return nil
		}
		return single0(ep, media, totalEpisodes)
	}
	s.searchMovie = func(anilist.Title, bool) []nyaa.TorrentResult { return nil }
	return s
}

// withAiringWait holds back an airing episode until the rows were read at least wait after it
// aired (decisions/192): read is the latest read among them. Until then none of the episode's
// releases is picked; from then on all of them are, the first wave a sweep read too soon included,
// so the ranking chooses from the full first-day set. Packs are never held back.
func withAiringWait(s nyaaSearcher, anime anilist.MediaList, wait time.Duration, read time.Time) nyaaSearcher {
	airedAt := map[int]time.Time{}
	for _, n := range anilist.EpisodeList(anime, 1) {
		if n.AiringAt > 0 {
			airedAt[n.Episode] = time.Unix(n.AiringAt, 0)
		}
	}
	tooSoon := func(aired time.Time) bool { return read.Sub(aired) < wait }
	anime0, single0 := s.searchAnime, s.searchSingleEpisode
	s.searchAnime = func(media anilist.Media, episodes []int) []nyaa.TorrentResult {
		return slices.DeleteFunc(anime0(media, episodes), func(tr nyaa.TorrentResult) bool {
			if tr.IsBatch || tr.Episode == nil {
				return false
			}
			aired, ok := airedAt[*tr.Episode]
			return ok && tooSoon(aired)
		})
	}
	s.searchSingleEpisode = func(ep anilist.AiringNode, media anilist.Media, totalEpisodes int) []nyaa.TorrentResult {
		if ep.AiringAt > 0 && tooSoon(time.Unix(ep.AiringAt, 0)) {
			return nil
		}
		return single0(ep, media, totalEpisodes)
	}
	return s
}
