package daemon

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

func askFirstConfig() *files.Config {
	c := limitsConfig()
	c.AskFirst, c.AskFirstAboveGB = true, 50
	return c
}

func withReviewStore(t *testing.T) *files.ReviewStore {
	t.Helper()
	store := NewReviewStore(filepath.Join(t.TempDir(), ReviewsFileName))
	SetReviewStore(store)
	t.Cleanup(func() { SetReviewStore(nil) })
	return store
}

func bigAndSmallPacks() []nyaa.TorrentResult {
	r := "1080p"
	return []nyaa.TorrentResult{
		{Name: "[Big] Anime 01-12 [BD 1080p FLAC]", MagnetLink: fakeMagnet(1), Resolution: &r, Seeders: "100", Size: 80 << 30},
		{Name: "[Small] Anime 01-12 [BD 1080p]", MagnetLink: fakeMagnet(2), Resolution: &r, Seeders: "100", Size: 20 << 30},
	}
}

// The best pack is over ask_first_above_gb: nothing downloads, the pack is held as a large download
// for every episode it covers, and they report awaiting_approval (decisions/196). The smaller pack
// is not taken in its place.
func TestProcessAnimeEpisodes_AsksBeforeALargeDownload(t *testing.T) {
	withReviewStore(t)
	anime := animeWithEpisodes(12, anilist.MediaStatusFinished, true, "")
	searcher := searcherFor(bigAndSmallPacks(), nil, nil, nil)
	backend := torrents.NewFakeBackend()

	result := processAnimeEpisodes(askFirstConfig(), backend, anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})

	if len(result.newEpisodes) != 0 || len(backend.List()) != 0 {
		t.Fatalf("a download over the size must wait, got %d records and %d torrents", len(result.newEpisodes), len(backend.List()))
	}
	if len(result.held) != 1 || result.held[0].Kind != files.HeldKindLarge || result.held[0].Name != "[Big] Anime 01-12 [BD 1080p FLAC]" || len(result.held[0].Episodes) != 12 {
		t.Fatalf("held = %+v, want the big pack for the 12 episodes", result.held)
	}
	waiting := 0
	for _, is := range result.issues {
		if is.Code == IssueAwaitingApproval {
			waiting += len(is.Episodes)
		}
	}
	if waiting != 12 {
		t.Errorf("awaiting_approval for %d episodes, want 12", waiting)
	}
}

// Skip remembers the release: the next pack gets the window (decisions/196).
func TestProcessAnimeEpisodes_SkippedLargeDownloadLetsTheNextOneIn(t *testing.T) {
	store := withReviewStore(t)
	anime := animeWithEpisodes(12, anilist.MediaStatusFinished, true, "")
	first := processAnimeEpisodes(askFirstConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcherFor(bigAndSmallPacks(), nil, nil, nil), nil, shokoOwned{})
	if _, err := store.Sync(anime.Media.Id, first.held, first.missing); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Reject(first.held[0].ID, true, false); err != nil {
		t.Fatal(err)
	}

	result := processAnimeEpisodes(askFirstConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcherFor(bigAndSmallPacks(), nil, nil, nil), nil, shokoOwned{})
	if len(result.newEpisodes) == 0 || result.newEpisodes[0].EpisodeHash[len(result.newEpisodes[0].EpisodeHash)-4:] != "0002" {
		t.Fatalf("the smaller pack must go once the big one is skipped, got %+v", result.newEpisodes)
	}
	if len(result.held) != 0 {
		t.Errorf("nothing waits any more, held = %+v", result.held)
	}
}

// Off, or under the size, nothing asks.
func TestProcessAnimeEpisodes_AskFirstOffDownloadsTheBigPack(t *testing.T) {
	withReviewStore(t)
	anime := animeWithEpisodes(12, anilist.MediaStatusFinished, true, "")
	cfg := askFirstConfig()
	cfg.AskFirst = false
	result := processAnimeEpisodes(cfg, torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcherFor(bigAndSmallPacks(), nil, nil, nil), nil, shokoOwned{})
	if len(result.newEpisodes) != 12 || len(result.held) != 0 {
		t.Fatalf("with ask first off the big pack downloads: %d records, held %+v", len(result.newEpisodes), result.held)
	}
}

func TestAskFirst_KeepsSmallCandidatesAndNeverAddsALargeOneBelowThem(t *testing.T) {
	cfg := askFirstConfig()
	small := nyaa.TorrentResult{Name: "small", Size: 1 << 30}
	big := nyaa.TorrentResult{Name: "big", Size: 60 << 30}
	unknown := nyaa.TorrentResult{Name: "unknown"}
	kept, ask, _ := askFirst(cfg, 1, []nyaa.TorrentResult{small, big, unknown})
	if ask != nil || len(kept) != 2 || kept[0].Name != "small" || kept[1].Name != "unknown" {
		t.Fatalf("kept %v ask %v", kept, ask)
	}
	if _, ask, _ := askFirst(cfg, 1, []nyaa.TorrentResult{big, small}); ask == nil || ask.Name != "big" {
		t.Fatalf("the best candidate is big: it must ask, got %v", ask)
	}
}

// A queue's own pack ceiling replaces the global one, and packs above it are reported for the
// anime's page when no pack is taken (decisions/197).
func TestProcessAnimeEpisodes_PacksAboveTheCeilingAreReported(t *testing.T) {
	withReviewStore(t)
	anime := animeWithEpisodes(12, anilist.MediaStatusFinished, true, "")
	cfg := limitsConfig()
	cfg.MaxBatchTorrentSizeGB = 10
	result := processAnimeEpisodes(cfg, torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcherFor(bigAndSmallPacks(), nil, nil, nil), nil, shokoOwned{})
	i := slices.IndexFunc(result.issues, func(is Issue) bool { return is.Code == IssuePacksAboveSizeLimit })
	if i < 0 || result.issues[i].Candidates != 2 || result.issues[i].LimitGB != 10 {
		t.Fatalf("issues = %+v, want packs_above_size_limit for 2 packs at 10 GiB", result.issues)
	}

	limit := 100.0
	q := files.DownloadQueue{ID: "big", Limits: &files.QueueLimits{MaxBatchTorrentSizeGB: &limit}}
	result = processAnimeEpisodes(q.Limited(cfg), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcherFor(bigAndSmallPacks(), nil, nil, nil), nil, shokoOwned{})
	if len(result.newEpisodes) != 12 {
		t.Fatalf("with the queue's 100 GiB ceiling the big pack downloads, got %d records", len(result.newEpisodes))
	}
}
