package daemon

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// An unsure row is never downloaded: the episode it was found for stays missing and the row is
// held for review (decisions/172). A sure row of another episode still downloads.
func TestProcessAnimeEpisodes_HoldsUnsureRowsInsteadOfDownloading(t *testing.T) {
	anime := animeWithEpisodes(2, anilist.MediaStatusReleasing, true, anilist.MediaFormatTV)
	rows := multipleFor(2, 0)
	rows[0].Name = "[HorribleSubs] Limits Test Anime re - 01 [1080p].mkv"
	rows[0].Unsure = true
	rows[0].Seeders = "50"
	rows[1].Seeders = "50"
	searcher := searcherFor(nil, rows, nil, nil)

	result := processAnimeEpisodes(limitsConfig(), torrents.NewFakeBackend(), anime, nil, nil, nil, map[files.EpisodeKey]bool{}, searcher, nil, shokoOwned{})

	for _, ep := range result.newEpisodes {
		if ep.EpisodeNumber == 1 {
			t.Fatalf("episode 1 was downloaded from an unsure release")
		}
	}
	if !slices.Contains(result.missing, 1) || slices.Contains(result.missing, 2) {
		t.Fatalf("missing = %v, want episode 1 only", result.missing)
	}
	if len(result.held) != 1 || result.held[0].Name != rows[0].Name || !slices.Equal(result.held[0].Episodes, []int{1}) {
		t.Fatalf("held = %+v, want the unsure release for episode 1", result.held)
	}
	if result.held[0].Title != "Limits Test Anime re" {
		t.Errorf("title = %q", result.held[0].Title)
	}
}

// Every title variant is searched and the union is ranked together (decisions/076): a dead sure
// match under the romaji no longer hides the live release under the English title.
func TestSearchNyaaWithVariants_SearchesEveryVariant(t *testing.T) {
	romaji, english := "Kousetsu Hyaku Monogatari", "Requiem from the Darkness"
	var asked []string
	results, _ := searchNyaaWithVariants(anilist.Title{Romaji: &romaji, English: &english}, matchNames{}, func(title string) ([]nyaa.TorrentResult, error) {
		asked = append(asked, title)
		if title == "kousetsu hyaku monogatari" {
			return []nyaa.TorrentResult{
				{Name: "[evilbean] Kousetsu Hyaku Monogatari DVDRip", MagnetLink: "dead", Seeders: "0"},
				{Name: "[X] Kousetsu Hyaku Monogatari Gaiden - 01", MagnetLink: "u1", Seeders: "5", Unsure: true},
			}, nil
		}
		if title == "requiem from the darkness" {
			return []nyaa.TorrentResult{{Name: "Requiem from the Darkness / Kyougoku Natsuhiko: Kousetsu Hyaku Monogatari", MagnetLink: "live", Seeders: "80"}}, nil
		}
		return []nyaa.TorrentResult{{Name: "[evilbean] Kousetsu Hyaku Monogatari DVDRip", MagnetLink: "dead", Seeders: "0"}}, nil
	}, nyaa.SortTorrentResults, "test")
	if want := buildTitleVariants(anilist.Title{Romaji: &romaji, English: &english}); !slices.Equal(asked, want) {
		t.Fatalf("asked %v, want every variant %v", asked, want)
	}
	if len(results) != 3 {
		t.Fatalf("results = %+v, want the three releases once each", results)
	}
	if results[0].MagnetLink != "live" {
		t.Errorf("first = %q, want the live release ranked first", results[0].MagnetLink)
	}
	if !slices.ContainsFunc(results, func(r nyaa.TorrentResult) bool { return r.MagnetLink == "u1" && r.Unsure }) {
		t.Error("the unsure row must come along, flagged")
	}
}

// An alias makes an unsure row sure, and it is searched after every other variant.
func TestSearchNyaaWithVariants_AliasMatchesOutright(t *testing.T) {
	romaji := "Dungeon Meshi"
	var asked []string
	results, _ := searchNyaaWithVariants(anilist.Title{Romaji: &romaji}, matchNames{aliases: []string{"Dungeon Meshi Food"}}, func(title string) ([]nyaa.TorrentResult, error) {
		asked = append(asked, title)
		return []nyaa.TorrentResult{{Name: "[X] Dungeon Meshi Food - 01", MagnetLink: "m1", Unsure: true}}, nil
	}, nil, "test")
	if len(results) != 1 || results[0].Unsure {
		t.Fatalf("results %+v: the alias should make the row sure", results)
	}
	if len(asked) == 0 || asked[len(asked)-1] != "Dungeon Meshi Food" {
		t.Fatalf("asked %v, want the alias searched last", asked)
	}
	if v := buildTitleVariants(anilist.Title{Romaji: &romaji}); slices.Contains(v, "Dungeon Meshi Food") {
		t.Fatal("aliases are not title variants of their own")
	}
}

// A synonym only holds: a row matching nothing but a synonym stays unsure.
func TestRejudgeUnsure_SynonymOnlyHolds(t *testing.T) {
	romaji := "Meitantei Conan"
	set := matchNames{synonyms: []string{"Case Closed"}}.titleSet(anilist.Title{Romaji: &romaji})
	rows := rejudgeUnsure([]nyaa.TorrentResult{{Name: "[X] Case Closed - 05", Unsure: true}}, set)
	if !rows[0].Unsure {
		t.Fatal("a synonym match must stay unsure")
	}
}

// acceptFM keeps anime settings and upserted episodes in memory.
type acceptFM struct {
	debugMockFileManager
	settings map[int]files.AnimeSettings
	upserted []files.EpisodeStruct
}

func (m *acceptFM) LoadAnimeSettings(id int) (*files.AnimeSettings, error) {
	if s, ok := m.settings[id]; ok {
		return &s, nil
	}
	return nil, nil
}

func (m *acceptFM) SaveAnimeSettings(id int, s files.AnimeSettings) error {
	m.settings[id] = s
	return nil
}

func (m *acceptFM) UpdateAnimeSettings(id int, change func(*files.AnimeSettings) bool) (files.AnimeSettings, error) {
	s := m.settings[id]
	if change(&s) {
		m.settings[id] = s
	}
	return s, nil
}

func (m *acceptFM) UpsertEpisodes(eps []files.EpisodeStruct) error {
	m.upserted = append(m.upserted, eps...)
	return nil
}

// Accept downloads the release, keeps its title as an alias and takes it off the list, with the
// other held releases of the same title (an alias now matches them outright).
func TestAcceptHeld_DownloadsAndLearnsAlias(t *testing.T) {
	const animeID = 97771
	store := NewReviewStore(filepath.Join(t.TempDir(), ReviewsFileName))
	SetReviewStore(store)
	t.Cleanup(func() { SetReviewStore(nil) })
	held := []files.HeldRelease{
		{ID: "97771-5", AnimeID: animeID, Name: "[HorribleSubs] Accept Anime re - 01 [1080p].mkv", Title: "Accept Anime re", Magnet: fakeMagnet(5), Episodes: []int{1}},
		{ID: "97771-6", AnimeID: animeID, Name: "[HorribleSubs] Accept Anime re - 02 [1080p].mkv", Title: "Accept Anime re", Magnet: fakeMagnet(6), Episodes: []int{2}},
	}
	if _, err := store.Sync(animeID, held, []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	media := `{"data":{"Media":{"id":97771,"status":"RELEASING","format":"TV","episodes":2,"title":{"english":"Accept Anime"},` +
		`"airingSchedule":{"nodes":[{"id":1,"episode":1,"timeUntilAiring":-100},{"id":2,"episode":2,"timeUntilAiring":-100}]}}}}`
	t.Cleanup(anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(media)), Header: make(http.Header)}, nil
	}))
	fm := &acceptFM{settings: map[int]files.AnimeSettings{}}

	records, alias, err := AcceptHeld(context.Background(), fm, torrents.NewFakeBackend(), limitsConfig(), "97771-5")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].EpisodeNumber != 1 || alias != "Accept Anime re" || len(fm.upserted) != 1 {
		t.Fatalf("records %+v alias %q upserted %d", records, alias, len(fm.upserted))
	}
	if got := fm.settings[animeID].MatchAliases(false); !slices.Equal(got, []string{"Accept Anime re"}) {
		t.Fatalf("aliases = %v, want the learned title, counted with typed aliases off", got)
	}
	if left, _ := store.List(0); len(left) != 0 {
		t.Fatalf("still held: %+v", left)
	}
}

// An accepted pack records the episodes it was held for through the pass's own pack mapping:
// batch records with the pack's range (decisions/079).
func TestAcceptHeld_PackMappedLikeThePass(t *testing.T) {
	const animeID = 97772
	store := NewReviewStore(filepath.Join(t.TempDir(), ReviewsFileName))
	SetReviewStore(store)
	t.Cleanup(func() { SetReviewStore(nil) })
	pack := files.HeldRelease{ID: "97772-7", AnimeID: animeID, Name: "[Grp] Accept Pack Anime Remastered (01-02) [BD 1080p] (Batch)", Title: "Accept Pack Anime Remastered", Magnet: fakeMagnet(7), IsBatch: true, Episodes: []int{1, 2}}
	if _, err := store.Sync(animeID, []files.HeldRelease{pack}, []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	media := `{"data":{"Media":{"id":97772,"status":"FINISHED","format":"TV","episodes":2,"title":{"english":"Accept Pack Anime"},` +
		`"airingSchedule":{"nodes":[{"id":1,"episode":1,"timeUntilAiring":-100},{"id":2,"episode":2,"timeUntilAiring":-100}]}}}}`
	t.Cleanup(anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(media)), Header: make(http.Header)}, nil
	}))
	fm := &acceptFM{settings: map[int]files.AnimeSettings{}}

	records, _, err := AcceptHeld(context.Background(), fm, torrents.NewFakeBackend(), limitsConfig(), "97772-7")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("records = %+v, want episodes 1 and 2", records)
	}
	for _, r := range records {
		if !r.IsBatch || r.BatchStart != 1 || r.BatchEnd != 2 || !r.ManuallyManaged {
			t.Errorf("record %+v, want a manual batch record 1-2", r)
		}
	}
}
