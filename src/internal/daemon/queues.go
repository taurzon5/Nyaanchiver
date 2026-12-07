package daemon

import (
	"sync/atomic"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// queueStore is the queues table, set once at start (SetQueueStore). Package state for the same reason
// as releaseStore: the search sits deep in the pass and in the API's manual downloads and previews,
// and none of them carries State. Unset (tests, debug runs), every anime is in the default queue.
var queueStore atomic.Pointer[files.QueueStore]

// SetQueueStore is called once by the daemon's main.
func SetQueueStore(s *files.QueueStore) { queueStore.Store(s) }

// QueueStore is the store the API edits the queues through; nil when unset.
func QueueStore() *files.QueueStore { return queueStore.Load() }

// loadQueues is the queues in their order; nil when there is no store or it can't be read, which
// reads as "everything in the default queue".
func loadQueues() []files.DownloadQueue {
	s := queueStore.Load()
	if s == nil {
		return nil
	}
	list, err := s.All()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the download queues, using the default queue for every anime")
		return nil
	}
	return list
}

// queueRanking is mediaID's queue's own ranking, nil for the default queue (the active priorities).
func queueRanking(mediaID int) *nyaa.Priorities {
	_, q := files.QueueOf(loadQueues(), mediaID)
	return q.Priorities
}

// searchSections is the Nyaa categories a search for queue reads: the queue's own when it has some,
// else config.json's nyaa_sections (decisions/180). A nil config (tests, debug runs) searches as
// before the setting.
func searchSections(configs *files.Config, queue files.DownloadQueue) nyaa.Sections {
	switch {
	case queue.NyaaSections != nil:
		return *queue.NyaaSections
	case configs == nil:
		return nyaa.DefaultSections()
	}
	return configs.NyaaSections
}

// animeFallback is how a search for mediaID walks Nyaa's categories: its queue's (searchSections),
// with the pass's filters as "found something" (fallbackFor).
func animeFallback(configs *files.Config, mediaID int) categoryFallback {
	_, q := files.QueueOf(loadQueues(), mediaID)
	return fallbackFor(q.Limited(configs), searchSections(configs, q))
}

// animeConfig is configs with mediaID's queue's own limits in place of the global ones
// (decisions/197): what the pass, the search queue and Download now judge that anime's releases by.
func animeConfig(configs *files.Config, mediaID int) *files.Config {
	_, q := files.QueueOf(loadQueues(), mediaID)
	return q.Limited(configs)
}

// animeSearcher is queueSearcherFor the anime's queue.
func animeSearcher(configs *files.Config, anime anilist.MediaList, aliases ...string) nyaaSearcher {
	_, q := files.QueueOf(loadQueues(), anime.Media.Id)
	return queueSearcherFor(configs, q, anime, aliases...)
}

// queueSearcherFor searches as queue does for one anime: in the queue's Nyaa categories, ranked with
// its priorities (nil for the default queue: the active priorities), with the anime's filters
// judging the rows of every search, the pass keeping what they accept (decisions/200). aliases are
// the anime's (decisions/173).
func queueSearcherFor(configs *files.Config, queue files.DownloadQueue, anime anilist.MediaList, aliases ...string) nyaaSearcher {
	af := filtersFor(configs, anime.Media.Id, isAnimeMovie(anime))
	searcher := defaultNyaaSearcherFor(queueFallbackFor(configs, queue, af), aliases)
	searcher.ranking = queue.Priorities
	searcher.filters = af
	return searcher
}

// queueFallbackFor is how a search for queue walks Nyaa's categories, the anime's filters af (nil
// for none) saying what counts as found (decisions/200).
func queueFallbackFor(configs *files.Config, queue files.DownloadQueue, af *animeFilters) categoryFallback {
	fb := fallbackFor(queue.Limited(configs), searchSections(configs, queue))
	if af != nil {
		fb.counts = af.counts
	}
	return fb
}

// queueGroups splits the pass's anime by queue, in the queues' order: the pass searches one group
// after the other, so a later queue's searches wait for the earlier queues' (decisions/164). The
// download limit stays shared: a torrent found by a later queue still starts as soon as a slot is
// free. Within a group the anime keep the list's order.
func queueGroups(animes []anilist.MediaList, queues []files.DownloadQueue) [][]anilist.MediaList {
	if len(queues) <= 1 {
		return [][]anilist.MediaList{animes}
	}
	groups := make([][]anilist.MediaList, len(queues))
	for _, a := range animes {
		pos, _ := files.QueueOf(queues, a.Media.Id)
		groups[pos] = append(groups[pos], a)
	}
	out := groups[:0]
	for _, g := range groups {
		if len(g) > 0 {
			out = append(out, g)
		}
	}
	return out
}
