package daemon

import (
	"path/filepath"
	"testing"
	"time"
)

// Jobs enqueued within one tick of a coarse clock (Windows) get ids of their own: finishing one
// removes only that one, not its siblings.
func TestEnqueue_JobsWithinOneClockTickGetIDsOfTheirOwn(t *testing.T) {
	tick := time.Now()
	clock := jobIDClock
	jobIDClock = func() time.Time { return tick }
	t.Cleanup(func() { jobIDClock = clock })
	q := NewJobQueue(&mockFileManagerForEpisodes{}, filepath.Join(t.TempDir(), "jobs.json"))

	q.EnqueueOrganize("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	q.EnqueueOrganize("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) != 2 {
		t.Fatalf("want 2 jobs, got %d", len(q.jobs))
	}
	q.removeJobLocked(q.jobs[0].ID)

	if len(q.jobs) != 1 {
		t.Errorf("finishing one job removed %d", 2-len(q.jobs))
	}
}
