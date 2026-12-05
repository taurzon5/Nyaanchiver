package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

func TestQueueOPED(t *testing.T) {
	server, _, store := queueServer(t)
	if w := queueCall(t, handleQueues(server), http.MethodPost, "/api/v1/queues", `{"name":"Finished"}`); w.Code != http.StatusCreated {
		t.Fatalf("create: %d", w.Code)
	}
	h := handleQueueOPED(server)
	if w := queueCall(t, h, http.MethodPut, "/", `{"on":true}`, "id", "finished"); w.Code != http.StatusOK {
		t.Fatalf("set: %d %s", w.Code, w.Body.String())
	}
	list, _ := store.All()
	if q, _ := files.FindQueue(list, "finished"); q.OPED == nil || !*q.OPED {
		t.Fatalf("saved %+v", q)
	}
	w := queueCall(t, handleQueues(server), http.MethodGet, "/api/v1/queues", "")
	var got struct{ Data []Queue }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Data) != 2 || got.Data[1].OPED == nil || !*got.Data[1].OPED {
		t.Fatalf("GET /queues: %s", w.Body.String())
	}
	if w := queueCall(t, h, http.MethodPut, "/", `{}`, "id", "finished"); w.Code != http.StatusBadRequest {
		t.Errorf("no on: %d", w.Code)
	}
	if w := queueCall(t, h, http.MethodPut, "/", `{"on":true}`, "id", files.DefaultQueueID); w.Code != http.StatusBadRequest {
		t.Errorf("default queue: %d", w.Code)
	}
	if w := queueCall(t, h, http.MethodDelete, "/", ``, "id", "finished"); w.Code != http.StatusOK {
		t.Fatalf("clear: %d", w.Code)
	}
	list, _ = store.All()
	if q, _ := files.FindQueue(list, "finished"); q.OPED != nil {
		t.Fatalf("still set: %+v", q)
	}
	if w := queueCall(t, h, http.MethodPut, "/", `{"on":false}`, "id", "nope"); w.Code != http.StatusNotFound {
		t.Errorf("unknown queue: %d", w.Code)
	}
}

func TestAnimeSettings_OPED(t *testing.T) {
	fm := &mockFileManager{configs: files.DefaultConfig()}
	server := &Server{State: daemon.NewState(), FileManager: fm}
	h := handleAnimeSettings(server)
	for _, c := range []struct {
		body string
		want *bool
	}{{`{"op_ed":"on"}`, new(true)}, {`{"op_ed":"off"}`, new(false)}, {`{"op_ed":"default"}`, nil}} {
		if w := queueCall(t, h, http.MethodPut, "/", c.body, "id", "7"); w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.body, w.Code, w.Body.String())
		}
		got := fm.animeSettings[7].OPED
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Fatalf("%s: saved %v", c.body, got)
		}
	}
	if w := queueCall(t, h, http.MethodPut, "/", `{"op_ed":"maybe"}`, "id", "7"); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid value: %d", w.Code)
	}
}

func TestAnimeOPED_StatusAndRefusal(t *testing.T) {
	dir := t.TempDir()
	store := files.NewOPEDStore(filepath.Join(dir, files.OPEDFileName))
	daemon.SetOPEDStore(store)
	t.Cleanup(func() { daemon.SetOPEDStore(nil) })
	backend := torrents.NewFakeBackend()
	backend.AddCompleted("op7", "/d")
	if _, err := store.Update(func(st *files.OPEDState) error {
		st.Records = []files.OPEDRecord{{MediaID: 7, Hash: "op7", Release: "[Grp] Show NCOP", Files: []string{"Show/NCOP.mkv"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	on := true
	fm := &mockFileManager{configs: files.DefaultConfig(), animeSettings: map[int]files.AnimeSettings{7: {OPED: &on}}}
	server := &Server{State: daemon.NewState(), FileManager: fm, Torrents: backend}
	h := handleAnimeOPED(server)

	w := queueCall(t, h, http.MethodGet, "/", "", "id", "7")
	var got struct{ Data daemon.OPEDStatus }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("GET: %d %s", w.Code, w.Body.String())
	}
	if !got.Data.Enabled || got.Data.Source != daemon.OPEDFromAnime || got.Data.Record == nil || !got.Data.InLibrary {
		t.Fatalf("status %+v", got.Data)
	}
	if w := queueCall(t, h, http.MethodPost, "/", "", "id", "7"); w.Code != http.StatusConflict {
		t.Fatalf("POST on a taken anime: %d %s", w.Code, w.Body.String())
	}
	if w := queueCall(t, h, http.MethodGet, "/", "", "id", "x"); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
}
