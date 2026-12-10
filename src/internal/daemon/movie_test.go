package daemon

import (
	"slices"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// movieSearcherCounting is searcherFor with a movie search that counts its calls.
func movieSearcherCounting(movie []nyaa.TorrentResult, calls *int) nyaaSearcher {
	s := searcherFor(nil, nil, nil, movie)
	s.searchMovie = func(anilist.Title, bool) []nyaa.TorrentResult {
		*calls++
		return movie
	}
	return s
}

// A movie downloaded and still in qBittorrent gets no second torrent when a new upload shows up:
// the first one would be orphaned, and it is several GB (decisions/242).
func TestMovie_InQBittorrentGetsNoNewTorrent(t *testing.T) {
	anime := animeWithEpisodes(1, anilist.MediaStatusFinished, true, anilist.MediaFormatMovie)
	oldHash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	saved := []files.EpisodeStruct{{AnimeID: anime.Media.Id, EpisodeNumber: 1, EpisodeHash: oldHash, IsBatch: true}}
	inClient := []torrents.TorrentInfo{{Hash: oldHash}}
	calls := 0
	searcher := movieSearcherCounting([]nyaa.TorrentResult{{Name: "new movie release", MagnetLink: fakeMagnet(9004)}}, &calls)

	result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, inClient, saved, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})

	if len(result.newEpisodes) != 0 {
		t.Errorf("a movie in qBittorrent got a new torrent: %+v", result.newEpisodes)
	}
	if calls != 0 {
		t.Errorf("a movie the app has must not be searched, searched %d times", calls)
	}
}

// A released movie (disable_seeding) is in the library, not missing (decisions/119).
func TestMovie_ReleasedGetsNoNewTorrent(t *testing.T) {
	anime := animeWithEpisodes(1, anilist.MediaStatusFinished, true, anilist.MediaFormatMovie)
	saved := []files.EpisodeStruct{{AnimeID: anime.Media.Id, EpisodeNumber: 1, EpisodeHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", IsBatch: true, TorrentReleased: true}}
	searcher := searcherFor(nil, nil, nil, []nyaa.TorrentResult{{Name: "movie", MagnetLink: fakeMagnet(9006)}})

	result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, nil, saved, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})

	if len(result.newEpisodes) != 0 {
		t.Errorf("a released movie got a new torrent: %+v", result.newEpisodes)
	}
}

// A watched movie (progress 1) whose file is gone is neither downloaded nor reported missing.
func TestMovie_WatchedIsNotDownloaded(t *testing.T) {
	anime := animeWithEpisodes(1, anilist.MediaStatusFinished, true, anilist.MediaFormatMovie)
	anime.Progress = 1
	searcher := searcherFor(nil, nil, nil, []nyaa.TorrentResult{{Name: "movie", MagnetLink: fakeMagnet(9005)}})

	result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})

	if len(result.newEpisodes) != 0 || len(result.missing) != 0 {
		t.Errorf("watched movie: new=%+v missing=%v", result.newEpisodes, result.missing)
	}
}

// A new movie AniList lists no episode for takes nothing from the stored sweeps in its local look,
// like any movie: it has no airing date, so its releases may predate the store and it goes online
// (decisions/194, decisions/242). Its episode 1 stays missing for the search queue.
func TestMovie_WithNoEpisodeOnAniListIsLeftForTheOnlineSearch(t *testing.T) {
	anime := animeWithEpisodes(0, anilist.MediaStatusReleasing, false, anilist.MediaFormatMovie)
	stored := searcherFor(nil, nil, nil, []nyaa.TorrentResult{{Name: "late movie re-upload", MagnetLink: fakeMagnet(9008)}})
	searcher := withinStoredWindow(stored, anime, time.Now().Add(-30*24*time.Hour))

	result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})

	if len(result.newEpisodes) != 0 {
		t.Errorf("a new movie took a release from the store: %+v", result.newEpisodes)
	}
	if !slices.Contains(result.missing, 1) {
		t.Errorf("the movie's episode 1 must stay missing for the search queue, missing=%v", result.missing)
	}
}

// A movie AniList lists no episode for (in theaters: no total, no airing node) downloads once as
// episode 1, and the next pass checks that episode instead of downloading it again or leaving its
// record for the off-list cleanup.
func TestMovie_WithNoEpisodeOnAniListDownloadsOnce(t *testing.T) {
	anime := animeWithEpisodes(0, anilist.MediaStatusReleasing, false, anilist.MediaFormatMovie)
	searcher := searcherFor(nil, nil, nil, []nyaa.TorrentResult{{Name: "movie", MagnetLink: fakeMagnet(9007)}})
	backend := torrents.NewFakeBackend()

	first := processAnimeEpisodes(limitsConfig(), backend, anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})
	if len(first.newEpisodes) != 1 || first.newEpisodes[0].EpisodeNumber != 1 {
		t.Fatalf("the movie must download as episode 1, got %+v", first.newEpisodes)
	}

	second := processAnimeEpisodes(limitsConfig(), backend, anime, backend.List(), first.newEpisodes, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})
	if len(second.newEpisodes) != 0 {
		t.Errorf("the next pass downloaded the movie again: %+v", second.newEpisodes)
	}
	key := files.EpisodeKey{AnimeID: anime.Media.Id, Episode: 1}
	if !slices.Contains(second.checkedEpisodes, key) {
		t.Errorf("the movie's episode must be checked, or the off-list cleanup deletes it: checked %v", second.checkedEpisodes)
	}
}

const mediaForTheaterMovie601 = `{"data": {"Media": {
	"id": 601, "format": "MOVIE", "status": "RELEASING", "episodes": null,
	"title": {"english": "Theater Movie", "romaji": "Theater Movie"},
	"synonyms": [], "relations": {"edges": []},
	"coverImage": {"large": "", "medium": ""},
	"airingSchedule": {"nodes": []}
}}}`

// The anime page shows a movie AniList lists no episode for as episode 1 (decisions/242), and that
// row's buttons find it: a magnet given for it is recorded as episode 1 instead of "not found".
func TestMovie_WithNoEpisodeOnAniListTakesAMagnetForItsEpisode(t *testing.T) {
	defer mockAniListRouter(t, emptyAniListPage, mediaForTheaterMovie601)()

	ep, err := ManualDownloadEpisodeWithMagnet(&mockFileManagerForEpisodes{}, torrents.NewFakeBackend(), 601, 1, fakeMagnet(9009), standaloneTestConfig(), PickedRelease{})
	if err != nil {
		t.Fatalf("episode 1 of the movie: %v", err)
	}
	if ep.EpisodeNumber != 1 || ep.EpisodeHash == "" {
		t.Errorf("record = %+v, want episode 1 with its torrent", ep)
	}
}

// The anime-level Replace with a magnet records a movie AniList lists no episode for as its
// episode 1, the episode the page shows, instead of answering that no episode aired
// (decisions/242).
func TestMovie_WithNoEpisodeOnAniListTakesAnAnimeLevelMagnet(t *testing.T) {
	defer mockAniListRouter(t, emptyAniListPage, mediaForTheaterMovie601)()

	eps, err := ManualDownloadAnimeWithMagnet(&mockFileManagerForEpisodes{}, torrents.NewFakeBackend(), 601, fakeMagnet(9010), standaloneTestConfig(), PickedRelease{})
	if err != nil {
		t.Fatalf("the movie's magnet: %v", err)
	}
	if len(eps) != 1 || eps[0].EpisodeNumber != 1 || eps[0].EpisodeHash == "" || !eps[0].IsBatch {
		t.Errorf("records = %+v, want episode 1 with its torrent", eps)
	}
}

// movieMagnetRecords records episode 1 whenever no episode has aired, which is wider than
// EpisodeList's movie fallback (a movie AniList lists no episode for): it also covers a
// one-episode entry that is no movie (decisions/123) and a movie whose only listed episode hasn't
// aired by AniList's date. Pinned so the two are not merged into one.
func TestMovieMagnetRecords_EpisodeOneWheneverNothingAired(t *testing.T) {
	notAired := animeWithEpisodes(1, anilist.MediaStatusNotYetReleased, true, anilist.MediaFormatMovie)
	notAired.Media.AiringSchedule.Nodes[0].TimeUntilAiring = 3600
	ova := animeWithEpisodes(0, anilist.MediaStatusReleasing, false, anilist.MediaFormatOVA)
	one := 1
	ova.Media.Episodes = &one
	cases := []struct {
		name  string
		anime anilist.MediaList
		// listed is whether EpisodeList, the anime page's list, gives it an aired episode 1.
		listed bool
	}{
		{"movie with episode 1 aired", animeWithEpisodes(1, anilist.MediaStatusFinished, true, anilist.MediaFormatMovie), true},
		{"movie AniList lists no episode for", animeWithEpisodes(0, anilist.MediaStatusReleasing, false, anilist.MediaFormatMovie), true},
		{"movie whose episode 1 has not aired", notAired, false},
		{"one-episode OVA with nothing aired", ova, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			records := movieMagnetRecords(tc.anime, tc.anime.Media.Id, "Title", "hash", time.Now())
			if len(records) != 1 || records[0].EpisodeNumber != 1 || records[0].EpisodeHash != "hash" || records[0].IsBatch {
				t.Fatalf("records = %+v, want episode 1 alone", records)
			}
			listed := slices.ContainsFunc(EpisodeList(tc.anime, 1), func(n anilist.AiringNode) bool {
				return n.Episode == 1 && n.TimeUntilAiring <= 0
			})
			if listed != tc.listed {
				t.Errorf("EpisodeList gives an aired episode 1: %v, want %v (the case no longer tells the two apart)", listed, tc.listed)
			}
		})
	}
}
