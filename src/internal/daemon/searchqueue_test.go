package daemon

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
)

// failSearchQueueSaves makes every write to the search_queue table in dir's database fail, as a
// full disk would.
func failSearchQueueSaves(t *testing.T, dir string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, state.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
		if _, err := db.Exec(`CREATE TRIGGER search_queue_full_` + op + ` BEFORE ` + op + ` ON search_queue
			BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`); err != nil {
			t.Fatal(err)
		}
	}
}

// A queued search whose result the queue can't save (a full disk) leaves its entry due: the worker
// waits before it looks again instead of running the same whole search a second later, forever.
func TestSearchQueueStep_UnsavedResultWaitsInsteadOfSearchingAgain(t *testing.T) {
	dir := t.TempDir()
	sq := files.NewSearchQueueStore(filepath.Join(dir, files.SearchQueueFileName))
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
	failSearchQueueSaves(t, dir)

	// No qBittorrent: the search can't run, and its result (wait queueErrorWait) can't be saved. The
	// library is a temp folder: the default's ~/Animes would be created by the library gate.
	cfg := files.DefaultConfig()
	cfg.CompletedAnimePath = t.TempDir()
	wait := searchQueueStep(context.Background(), StartLoopPayload{FileManager: &lifecycleFM{configs: cfg}}, now)

	if wait < queueErrorWait {
		t.Errorf("the worker looks again in %v, and would run the same search again", wait)
	}
}
