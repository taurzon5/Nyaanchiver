package daemon

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// libraryConfig is limitsConfig with a library on disk, so a download action passes the library
// gate (decisions/284).
func libraryConfig(t *testing.T) *files.Config {
	c := limitsConfig()
	c.CompletedAnimePath = t.TempDir()
	return c
}

// goneLibrary is a library on record whose folder is missing: a drive that isn't mounted.
func goneLibrary(t *testing.T) (*files.Config, *torrents.FakeBackend) {
	t.Helper()
	cfg := standaloneTestConfig()
	cfg.CompletedAnimePath = filepath.Join(t.TempDir(), "Animes")
	backend := torrents.NewFakeBackend()
	backend.LibraryRecorded = true
	return cfg, backend
}

// LibraryReady is the check's gate: a library on record that is missing is refused and not
// created, a first run creates it, and one that can't be written to is refused. The refusal keeps
// the gate's own message (decisions/276, decisions/284).
func TestLibraryReady_IsTheChecksGate(t *testing.T) {
	t.Run("missing on record", func(t *testing.T) {
		cfg, backend := goneLibrary(t)
		err := LibraryReady(cfg, backend)
		if !errors.Is(err, ErrLibraryUnavailable) || !errors.Is(err, files.ErrLibraryMissing) {
			t.Fatalf("err = %v; want ErrLibraryUnavailable over files.ErrLibraryMissing", err)
		}
		if !strings.HasPrefix(err.Error(), files.ErrLibraryMissing.Error()) || !strings.Contains(err.Error(), cfg.CompletedAnimePath) {
			t.Errorf("message %q; want the gate's own, naming the folder", err)
		}
		if _, err := os.Stat(cfg.CompletedAnimePath); !os.IsNotExist(err) {
			t.Fatalf("the gate created the library on record: %v", err)
		}
	})
	t.Run("first run", func(t *testing.T) {
		cfg, backend := goneLibrary(t)
		backend.LibraryRecorded = false
		if err := LibraryReady(cfg, backend); err != nil {
			t.Fatalf("a first run: %v", err)
		}
		if _, err := os.Stat(cfg.CompletedAnimePath); err != nil {
			t.Fatalf("a first run must create the library: %v", err)
		}
	})
	t.Run("there but not the library on record", func(t *testing.T) {
		cfg, backend := goneLibrary(t)
		if err := os.Mkdir(cfg.CompletedAnimePath, 0o755); err != nil {
			t.Fatal(err)
		}
		backend.LibraryHeld = true
		err := LibraryReady(cfg, backend)
		if !errors.Is(err, ErrLibraryUnavailable) || !errors.Is(err, torrents.ErrLibraryNotOnRecord) {
			t.Fatalf("err = %v; want ErrLibraryUnavailable over torrents.ErrLibraryNotOnRecord (decisions/290)", err)
		}
		for _, want := range []string{cfg.CompletedAnimePath, "Is its drive mounted?", "Use as new library", "nyaanchiver library adopt"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("message %q does not say %q", err, want)
			}
		}
		backend.LibraryHeld = false
		if err := LibraryReady(cfg, backend); err != nil {
			t.Fatalf("the library on record: %v", err)
		}
	})
	t.Run("not writable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes anywhere")
		}
		cfg, backend := goneLibrary(t)
		if err := os.Mkdir(cfg.CompletedAnimePath, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(cfg.CompletedAnimePath, 0o755) })
		err := LibraryReady(cfg, backend)
		if !errors.Is(err, ErrLibraryUnavailable) || errors.Is(err, files.ErrLibraryMissing) {
			t.Fatalf("err = %v; want ErrLibraryUnavailable for a folder it can't write", err)
		}
	})
}

// Every user action that adds a torrent into the library is refused while the library on record is
// missing, before anything is searched, added or recorded: qBittorrent would create the library on
// the system disk under the empty mount point, and the next check read it as a swap and clear the
// records (decisions/284).
func TestDownloadActions_RefuseALibraryThatIsMissing(t *testing.T) {
	ctx := context.Background()
	fm := &mockFileManagerForEpisodes{}
	actions := map[string]func(t *testing.T, cfg *files.Config, b torrents.TorrentBackend) error{
		"download episode": func(_ *testing.T, cfg *files.Config, b torrents.TorrentBackend) error {
			_, err := ManualDownloadEpisode(fm, b, 601, 1, cfg)
			return err
		},
		"episode magnet": func(_ *testing.T, cfg *files.Config, b torrents.TorrentBackend) error {
			_, err := ManualDownloadEpisodeWithMagnet(fm, b, 601, 1, fakeMagnet(9101), cfg, PickedRelease{})
			return err
		},
		"anime magnet": func(_ *testing.T, cfg *files.Config, b torrents.TorrentBackend) error {
			_, err := ManualDownloadAnimeWithMagnet(fm, b, 601, fakeMagnet(9102), cfg, PickedRelease{})
			return err
		},
		"find again episode": func(_ *testing.T, cfg *files.Config, b torrents.TorrentBackend) error {
			_, err := FindAgainEpisodeNow(ctx, fm, b, cfg, 601, 1)
			return err
		},
		"find again anime": func(_ *testing.T, cfg *files.Config, b torrents.TorrentBackend) error {
			_, err := FindAgainAnimeNow(ctx, fm, b, nil, cfg, 601)
			return err
		},
		"standalone download now": func(_ *testing.T, cfg *files.Config, b torrents.TorrentBackend) error {
			_, err := DownloadStandaloneAnime(ctx, fm, b, cfg, 601, nil)
			return err
		},
		"standalone magnet": func(_ *testing.T, cfg *files.Config, b torrents.TorrentBackend) error {
			_, err := DownloadStandaloneAnimeWithMagnet(ctx, fm, b, cfg, 601, fakeMagnet(9103), PickedRelease{})
			return err
		},
		"accept held": func(t *testing.T, cfg *files.Config, b torrents.TorrentBackend) error {
			id := holdForAcceptance(t)
			_, _, err := AcceptHeld(ctx, &acceptFM{settings: map[int]files.AnimeSettings{}}, b, cfg, id)
			return err
		},
		"op/ed": func(t *testing.T, cfg *files.Config, b torrents.TorrentBackend) error {
			withOPEDStores(t)
			_, err := searchOPED(fm, b, cfg, opedAnime(7, "Show"), true)
			return err
		},
		"redownload missing files": func(_ *testing.T, cfg *files.Config, b torrents.TorrentBackend) error {
			_, err := RedownloadMissingFiles(cfg, b, nil, nil)
			return err
		},
	}
	for name, act := range actions {
		t.Run(name, func(t *testing.T) {
			cfg, backend := goneLibrary(t)
			err := act(t, cfg, backend)
			if !errors.Is(err, ErrLibraryUnavailable) || !errors.Is(err, files.ErrLibraryMissing) {
				t.Fatalf("err = %v; want the library refused as missing", err)
			}
			if got := backend.List(); len(got) != 0 || len(backend.Metafiles) != 0 {
				t.Errorf("added a torrent with the library missing: %+v %v", got, backend.Metafiles)
			}
			if calls := backend.EnsureCalls(); len(calls) != 0 {
				t.Errorf("connected to qBittorrent at the missing library: %v", calls)
			}
			if _, err := os.Stat(cfg.CompletedAnimePath); !os.IsNotExist(err) {
				t.Errorf("created the library on record: %v", err)
			}
		})
	}
}

// The search queue's worker holds an anime's search back while the library on record is missing:
// nothing searched or added, the entry still due and charged nothing, a look again within a minute,
// and the search runs on the look that finds the library back (decisions/284).
func TestSearchQueueStep_HoldsBackWhileTheLibraryIsMissing(t *testing.T) {
	emptyNyaa(t)
	t.Cleanup(anilist.MockAniListDo(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{}}`)), Header: make(http.Header)}, nil
	}))
	sq := files.NewSearchQueueStore(filepath.Join(t.TempDir(), files.SearchQueueFileName))
	SetSearchQueueStore(sq)
	t.Cleanup(func() { SetSearchQueueStore(nil) })
	anime := animeWithEpisodes(1, anilist.MediaStatusReleasing, true, anilist.MediaFormatTV)
	RememberCheckedAnimes([]anilist.MediaList{anime})
	t.Cleanup(func() { RememberCheckedAnimes(nil) })
	now := time.Now()
	if _, err := sq.Update(func(st *files.SearchQueueState) {
		st.Entries = []files.SearchQueueEntry{{MediaID: anime.Media.Id, Name: "Limits Test Anime", Reason: files.SearchReasonMissing,
			Episodes: []int{1}, JoinedAt: now.Add(-time.Hour)}}
	}); err != nil {
		t.Fatal(err)
	}
	_, backend := goneLibrary(t)
	// The default's search budget and windows, so the slot is now.
	cfg := files.DefaultConfig()
	cfg.CompletedAnimePath = filepath.Join(t.TempDir(), "Animes")
	fm := &lifecycleFM{configs: cfg}
	p := StartLoopPayload{FileManager: fm, Backend: backend}

	wait := searchQueueStep(context.Background(), p, now)

	if wait > time.Minute {
		t.Errorf("the worker looks for the library again in %v", wait)
	}
	if fm.passRan() || len(backend.EnsureCalls()) != 0 {
		t.Fatal("the worker searched with the library missing")
	}
	st, err := sq.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Entries) != 1 || !st.Entries[0].RetryAt.IsZero() || st.Used != 0 {
		t.Errorf("the held entry was moved or charged: %+v used=%d", st.Entries, st.Used)
	}
	if _, err := os.Stat(cfg.CompletedAnimePath); !os.IsNotExist(err) {
		t.Fatalf("the worker created the library on record: %v", err)
	}

	if err := os.MkdirAll(cfg.CompletedAnimePath, 0o755); err != nil {
		t.Fatal(err)
	}
	searchQueueStep(context.Background(), p, now)
	if !fm.passRan() {
		t.Error("the held search did not run with the library back")
	}
}

// A library that goes between the worker's look and the search (which may wait out a check) is
// refused by the search's own gate, and the entry stays due, charged nothing, as at the look: not
// pushed back queueErrorWait like a search that could not run (decisions/284).
func TestRunQueuedSearch_LibraryGoneSinceTheLookLeavesTheEntryDue(t *testing.T) {
	t.Cleanup(func() { queueHeldForLibrary.Store(false) })
	_, sq := withOPEDStores(t)
	anime := animeWithEpisodes(1, anilist.MediaStatusReleasing, true, anilist.MediaFormatTV)
	RememberCheckedAnimes([]anilist.MediaList{anime})
	t.Cleanup(func() { RememberCheckedAnimes(nil) })
	now := time.Now()
	entries := []files.SearchQueueEntry{
		{MediaID: anime.Media.Id, Name: "Limits Test Anime", Reason: files.SearchReasonMissing, Episodes: []int{1}, JoinedAt: now.Add(-time.Hour)},
		{MediaID: anime.Media.Id, Name: "Limits Test Anime", Reason: files.SearchReasonOPED, JoinedAt: now.Add(-time.Hour)},
	}
	if _, err := sq.Update(func(st *files.SearchQueueState) { st.Entries = entries }); err != nil {
		t.Fatal(err)
	}
	cfg, backend := goneLibrary(t)
	fm := &lifecycleFM{configs: cfg}
	p := StartLoopPayload{FileManager: fm, Backend: backend}

	for _, e := range entries {
		runQueuedSearch(context.Background(), p, cfg, e)
	}

	st, err := sq.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Entries) != 2 || st.Used != 0 {
		t.Fatalf("entries %+v, used %d; want both kept, nothing charged", st.Entries, st.Used)
	}
	for _, e := range st.Entries {
		if !e.RetryAt.IsZero() {
			t.Errorf("%s entry pushed back to %v", e.Reason, e.RetryAt)
		}
	}
	if fm.passRan() || len(backend.EnsureCalls()) != 0 {
		t.Error("searched with the library gone")
	}
}

// AdoptLibrary is the user's word that the held folder is the new library: it is refused for one that
// isn't held or isn't there, and otherwise latches the swap the next check consumes (decisions/290).
func TestAdoptLibrary(t *testing.T) {
	cfg, backend := goneLibrary(t)
	if err := AdoptLibrary(cfg, backend); !errors.Is(err, ErrLibraryUnavailable) || !errors.Is(err, files.ErrLibraryMissing) {
		t.Fatalf("adopting a missing folder = %v; want the gate's missing-library refusal", err)
	}
	if err := os.Mkdir(cfg.CompletedAnimePath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := AdoptLibrary(cfg, backend); !errors.Is(err, torrents.ErrLibraryNotHeld) {
		t.Fatalf("adopting the library on record = %v; want ErrLibraryNotHeld", err)
	}
	backend.LibraryHeld = true
	if err := AdoptLibrary(cfg, backend); err != nil {
		t.Fatalf("AdoptLibrary: %v", err)
	}
	if len(backend.Adopted) != 1 || backend.Adopted[0] != cfg.CompletedAnimePath || !backend.ConsumeRootSwap() {
		t.Fatalf("adopted %v, swap latched: want the library path adopted and the swap latched", backend.Adopted)
	}
	if err := LibraryReady(cfg, backend); err != nil {
		t.Fatalf("the gate after the adoption: %v", err)
	}
}
