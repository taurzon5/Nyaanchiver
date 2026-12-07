package daemon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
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

// A request that ends while it waits for a check does nothing: no search, no torrent.
func TestDownloadActionsGiveUpWhenTheRequestEndsDuringACheck(t *testing.T) {
	calls := countingEmptyNyaa(t)
	fm, backend, _ := findAgainSetup(t)
	before := len(backend.List())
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
