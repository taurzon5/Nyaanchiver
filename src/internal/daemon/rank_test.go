package daemon

import (
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

func twoPacksWEBThenBD() []nyaa.TorrentResult {
	r1080 := "1080p"
	return []nyaa.TorrentResult{
		{Name: "[SubsPlease] Anime 01-12 (1080p) WEB-DL", MagnetLink: fakeMagnet(1), Resolution: &r1080, Seeders: "400"},
		{Name: "[Group] Anime 01-12 [BD] [1080p]", MagnetLink: fakeMagnet(2), Resolution: &r1080, Seeders: "60"},
	}
}

// Without a queue ranking the daemon keeps the scrape's order, which SortTorrentResults already
// ranked with the active priorities, source included, for a finished series and an airing one
// alike (decisions/195): no second sort that only a FINISHED series gets.
func TestProcessAnimeEpisodes_KeepsTheScrapesOrderWhateverTheStatus(t *testing.T) {
	for _, status := range []anilist.MediaStatus{anilist.MediaStatusFinished, anilist.MediaStatusReleasing} {
		anime := animeWithEpisodes(12, status, true, "")
		searcher := searcherFor(twoPacksWEBThenBD(), nil, nil, nil)
		result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})
		if len(result.newEpisodes) == 0 {
			t.Fatalf("%s: expected a pack download", status)
		}
		if !strings.HasSuffix(result.newEpisodes[0].EpisodeHash, "0001") {
			t.Fatalf("%s must keep the scrape's order, hash %s", status, result.newEpisodes[0].EpisodeHash)
		}
	}
}

// A queue's own ranking sorts again, for every status: with the BD family first (the default), the
// BD pack wins over the healthier WEB one the scrape put first.
func TestProcessAnimeEpisodes_QueueRankingPrefersBDPack(t *testing.T) {
	ranking := nyaa.DefaultPriorities()
	for _, status := range []anilist.MediaStatus{anilist.MediaStatusFinished, anilist.MediaStatusReleasing} {
		anime := animeWithEpisodes(12, status, true, "")
		searcher := searcherFor(twoPacksWEBThenBD(), nil, nil, nil)
		searcher.ranking = &ranking
		result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})
		if len(result.newEpisodes) == 0 {
			t.Fatalf("%s: expected a pack download", status)
		}
		if !strings.HasSuffix(result.newEpisodes[0].EpisodeHash, "0002") {
			t.Fatalf("%s must pick the BD pack, hash %s", status, result.newEpisodes[0].EpisodeHash)
		}
	}
}

func TestRankResults_SingleEpisodeFallback(t *testing.T) {
	r1080 := "1080p"
	ep := 1
	singles := []nyaa.TorrentResult{
		{Name: "[SubsPlease] Anime - 01 (1080p) WEB-DL", MagnetLink: fakeMagnet(1), Resolution: &r1080, Seeders: "400", Episode: &ep},
		{Name: "[Group] Anime - 01 [BD] [1080p]", MagnetLink: fakeMagnet(2), Resolution: &r1080, Seeders: "60", Episode: &ep},
	}
	anime := animeWithEpisodes(1, anilist.MediaStatusFinished, true, "")
	searcher := searcherFor(nil, nil, singles, nil)
	ranking := nyaa.DefaultPriorities()
	searcher.ranking = &ranking
	result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})
	if len(result.newEpisodes) != 1 {
		t.Fatalf("want 1 episode, got %d", len(result.newEpisodes))
	}
	if !strings.HasSuffix(result.newEpisodes[0].EpisodeHash, "0002") {
		t.Fatalf("the single-episode fallback must rank with the queue's ranking and pick BD, hash %s", result.newEpisodes[0].EpisodeHash)
	}
}
