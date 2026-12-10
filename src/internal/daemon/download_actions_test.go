package daemon

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// runningCheck holds the check lock as a running check does, until the returned func lets go.
func runningCheck(t *testing.T) (end func()) {
	t.Helper()
	verificationMu.Lock()
	ended := false
	end = func() {
		if !ended {
			ended = true
			verificationMu.Unlock()
		}
	}
	t.Cleanup(end)
	return end
}

// Get now clicked while a check that takes the same episode runs: it waits for the check's save
// and then finds the episode downloaded, instead of adding a second torrent the check's save would
// take the record from (decisions/243).
func TestGetEpisodeNowWaitsForARunningCheck(t *testing.T) {
	fm, backend, _ := findAgainSetup(t)
	endCheck := runningCheck(t)

	done := make(chan error, 1)
	go func() {
		_, err := GetEpisodeNow(context.Background(), fm, backend, fm.configs, 42, 1)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("Get now ran beside the check: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	// The check's final save.
	fm.saved = append(fm.saved, files.EpisodeStruct{AnimeID: 42, EpisodeNumber: 1, EpisodeHash: findOldHash})
	endCheck()

	select {
	case err := <-done:
		if !errors.Is(err, ErrEpisodeNotWaiting) {
			t.Errorf("after the check took the episode: want ErrEpisodeNotWaiting, got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Get now never ran after the check ended")
	}
}

// waitsForTheCheck runs action while a check holds the lock, checks it doesn't run beside the check,
// and that it runs once the check ends.
func waitsForTheCheck(t *testing.T, action func() error) {
	t.Helper()
	endCheck := runningCheck(t)
	done := make(chan error, 1)
	go func() { done <- action() }()
	select {
	case err := <-done:
		t.Fatalf("ran beside the check: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	endCheck()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("after the check: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("never ran after the check ended")
	}
}

// holdForAcceptance puts one release of anime 97771 on the review list and answers AniList for it.
func holdForAcceptance(t *testing.T) (id string) {
	t.Helper()
	store := NewReviewStore(filepath.Join(t.TempDir(), ReviewsFileName))
	SetReviewStore(store)
	t.Cleanup(func() { SetReviewStore(nil) })
	held := files.HeldRelease{ID: "97771-5", AnimeID: 97771, Name: "[HorribleSubs] Accept Anime re - 01 [1080p].mkv", Title: "Accept Anime re", Magnet: fakeMagnet(5), Episodes: []int{1}}
	if _, err := store.Sync(97771, []files.HeldRelease{held}, []int{1}); err != nil {
		t.Fatal(err)
	}
	media := `{"data":{"Media":{"id":97771,"status":"RELEASING","format":"TV","episodes":2,"title":{"english":"Accept Anime"},` +
		`"airingSchedule":{"nodes":[{"id":1,"episode":1,"timeUntilAiring":-100},{"id":2,"episode":2,"timeUntilAiring":-100}]}}}}`
	t.Cleanup(anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(media)), Header: make(http.Header)}, nil
	}))
	return held.ID
}

// Accepting a held release waits for a running check: the check's end of pass would re-hold the
// release the user just accepted, and its save would take the episode from the user's torrent
// (decisions/243).
func TestAcceptHeldWaitsForARunningCheck(t *testing.T) {
	id := holdForAcceptance(t)
	fm := &acceptFM{settings: map[int]files.AnimeSettings{}}
	waitsForTheCheck(t, func() error {
		_, _, err := AcceptHeld(context.Background(), fm, torrents.NewFakeBackend(), libraryConfig(t), id)
		return err
	})
	if len(fm.upserted) != 1 {
		t.Errorf("want the accepted episode recorded once the check ended, got %+v", fm.upserted)
	}
}

// A standalone added with a magnet waits for a running check, as Download now does: the check may
// have the anime too, and its save would point the episodes at its own torrents (decisions/243).
func TestDownloadStandaloneAnimeWithMagnetWaitsForARunningCheck(t *testing.T) {
	defer mockAniListRouter(t, emptyAniListPage, mediaForFrierenSeason2)()
	fm := &mockFileManagerForEpisodes{}
	waitsForTheCheck(t, func() error {
		_, err := DownloadStandaloneAnimeWithMagnet(context.Background(), fm, torrents.NewFakeBackend(), standaloneTestConfig(), 700,
			standaloneMagnet, PickedRelease{Name: "[SubsPlease] Frieren Season 2 (01-12) [1080p]"})
		return err
	})
	if len(fm.savedEpisodes) == 0 {
		t.Error("want the pack's episodes recorded once the check ended")
	}
}

// A request that ends while it waits for a check does nothing: no search, no torrent.
func TestDownloadActionsGiveUpWhenTheRequestEndsDuringACheck(t *testing.T) {
	calls := countingEmptyNyaa(t)
	fm, backend, _ := findAgainSetup(t)
	before := len(backend.List())
	reviewID := holdForAcceptance(t)
	runningCheck(t)

	actions := map[string]func(ctx context.Context) error{
		"get now": func(ctx context.Context) error {
			_, err := GetEpisodeNow(ctx, fm, backend, fm.configs, 42, 1)
			return err
		},
		"find again an episode": func(ctx context.Context) error {
			_, err := FindAgainEpisodeNow(ctx, fm, backend, fm.configs, 42, 1)
			return err
		},
		"find again an anime": func(ctx context.Context) error {
			_, err := FindAgainAnimeNow(ctx, fm, backend, nil, fm.configs, 42)
			return err
		},
		"download now": func(ctx context.Context) error {
			_, err := DownloadStandaloneAnime(ctx, fm, backend, fm.configs, 42, nil)
			return err
		},
		"accept a held release": func(ctx context.Context) error {
			_, _, err := AcceptHeld(ctx, fm, backend, fm.configs, reviewID)
			return err
		},
		"add a standalone with a magnet": func(ctx context.Context) error {
			_, err := DownloadStandaloneAnimeWithMagnet(ctx, fm, backend, fm.configs, 42, fakeMagnet(9), PickedRelease{})
			return err
		},
	}
	for name, action := range actions {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		err := action(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: want the request's end, got %v", name, err)
		}
	}
	if *calls != 0 || len(backend.List()) != before || len(fm.upserted) != 0 {
		t.Errorf("a request that ended during the check did something: %d Nyaa requests, %d torrents, %d saves",
			*calls, len(backend.List())-before, len(fm.upserted))
	}
}
