package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// A queue gets its own right-away setting and gives it back; the default queue is the global
// setting.
func TestQueueRightAway(t *testing.T) {
	server, _, store := queueServer(t)
	if w := queueCall(t, handleQueues(server), http.MethodPost, "/api/v1/queues", `{"name":"Airing"}`); w.Code != http.StatusCreated {
		t.Fatalf("create: %d", w.Code)
	}
	h := handleQueueRightAway(server)
	if w := queueCall(t, h, http.MethodPut, "/", `{"on":true}`, "id", "airing"); w.Code != http.StatusOK {
		t.Fatalf("set: %d %s", w.Code, w.Body.String())
	}
	list, _ := store.All()
	if q, _ := files.FindQueue(list, "airing"); q.RightAway == nil || !*q.RightAway {
		t.Fatalf("saved %+v", q)
	}
	if w := queueCall(t, h, http.MethodPut, "/", `{}`, "id", "airing"); w.Code != http.StatusBadRequest {
		t.Errorf("no on: %d", w.Code)
	}
	if w := queueCall(t, h, http.MethodPut, "/", `{"on":true}`, "id", files.DefaultQueueID); w.Code != http.StatusBadRequest {
		t.Errorf("default queue: %d", w.Code)
	}
	if w := queueCall(t, h, http.MethodDelete, "/", ``, "id", "airing"); w.Code != http.StatusOK {
		t.Fatalf("clear: %d", w.Code)
	}
	list, _ = store.All()
	if q, _ := files.FindQueue(list, "airing"); q.RightAway != nil {
		t.Fatalf("still set: %+v", q)
	}
	if w := queueCall(t, h, http.MethodPut, "/", `{"on":false}`, "id", "nope"); w.Code != http.StatusNotFound {
		t.Errorf("unknown queue: %d", w.Code)
	}
}

func TestSweepAndSearchQueueStatus(t *testing.T) {
	dir := t.TempDir()
	daemon.SetSweepStore(files.NewSweepStore(filepath.Join(dir, files.SweepsDirName)))
	daemon.SetSearchQueueStore(files.NewSearchQueueStore(filepath.Join(dir, files.SearchQueueFileName)))
	t.Cleanup(func() { daemon.SetSweepStore(nil); daemon.SetSearchQueueStore(nil) })
	server := &Server{State: daemon.NewState(), FileManager: &mockFileManager{configs: files.DefaultConfig()}}

	w := queueCall(t, handleSweep(server), http.MethodGet, "/api/v1/sweep", "")
	var sweep struct{ Data daemon.SweepStatus }
	if err := json.Unmarshal(w.Body.Bytes(), &sweep); err != nil || w.Code != http.StatusOK {
		t.Fatalf("GET /sweep: %d %s", w.Code, w.Body.String())
	}
	if sweep.Data.Last != nil || len(sweep.Data.Categories) != 1 || sweep.Data.Categories[0] != "english" {
		t.Fatalf("sweep status %+v", sweep.Data)
	}
	w = queueCall(t, handleSearchQueue(server), http.MethodGet, "/api/v1/search-queue", "")
	var queue struct{ Data daemon.SearchQueueStatus }
	if err := json.Unmarshal(w.Body.Bytes(), &queue); err != nil || w.Code != http.StatusOK {
		t.Fatalf("GET /search-queue: %d %s", w.Code, w.Body.String())
	}
	if queue.Data.Budget != 200 || queue.Data.BudgetLeft != 200 || queue.Data.Spacing != 432 || queue.Data.Entries == nil {
		t.Fatalf("queue status %+v", queue.Data)
	}
	if w := queueCall(t, handleSearchQueue(server), http.MethodPost, "/", ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /search-queue: %d", w.Code)
	}
}

// A queue gets its own limits, part by part, and gives them back; the default queue is the global
// setting (decisions/197).
func TestQueueLimits(t *testing.T) {
	server, _, store := queueServer(t)
	if w := queueCall(t, handleQueues(server), http.MethodPost, "/api/v1/queues", `{"name":"BD"}`); w.Code != http.StatusCreated {
		t.Fatalf("create: %d", w.Code)
	}
	h := handleQueueLimits(server)
	if w := queueCall(t, h, http.MethodPut, "/", `{"max_batch_torrent_size_gb":300,"min_seeders":1}`, "id", "bd"); w.Code != http.StatusOK {
		t.Fatalf("set: %d %s", w.Code, w.Body.String())
	}
	list, _ := store.All()
	q, _ := files.FindQueue(list, "bd")
	if q.Limits == nil || *q.Limits.MaxBatchTorrentSizeGB != 300 || *q.Limits.MinSeeders != 1 || q.Limits.MaxEpisodeTorrentSizeGB != nil {
		t.Fatalf("saved %+v", q.Limits)
	}
	limited := q.Limited(&files.Config{MaxBatchTorrentSizeGB: 100, MaxEpisodeTorrentSizeGB: 5, MinSeeders: 3})
	if limited.MaxBatchTorrentSizeGB != 300 || limited.MinSeeders != 1 || limited.MaxEpisodeTorrentSizeGB != 5 {
		t.Errorf("limited = %+v", limited)
	}
	if w := queueCall(t, h, http.MethodPut, "/", `{"min_seeders":-1}`, "id", "bd"); w.Code != http.StatusBadRequest {
		t.Errorf("negative: %d", w.Code)
	}
	if w := queueCall(t, h, http.MethodPut, "/", `{"min_seeders":1}`, "id", files.DefaultQueueID); w.Code != http.StatusBadRequest {
		t.Errorf("default queue: %d", w.Code)
	}
	if w := queueCall(t, h, http.MethodDelete, "/", ``, "id", "bd"); w.Code != http.StatusOK {
		t.Fatalf("clear: %d", w.Code)
	}
	list, _ = store.All()
	if q, _ := files.FindQueue(list, "bd"); q.Limits != nil {
		t.Fatalf("still set: %+v", q.Limits)
	}
	if w := queueCall(t, h, http.MethodPut, "/", `{}`, "id", "nope"); w.Code != http.StatusNotFound {
		t.Errorf("unknown queue: %d", w.Code)
	}
}
