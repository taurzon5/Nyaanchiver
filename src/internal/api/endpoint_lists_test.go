package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// A list is made empty, saved whole (its id stays when renamed), validated, and deleted
// (decisions/199).
func TestLists_CreateSaveAndDelete(t *testing.T) {
	store := files.NewListStore(filepath.Join(t.TempDir(), files.ListsFileName))
	prev := daemon.ListStore()
	daemon.SetListStore(store)
	t.Cleanup(func() { daemon.SetListStore(prev) })
	fm := &mockFileManager{configs: &files.Config{}, standaloneAnimes: []int{7}}
	server := &Server{State: daemon.NewState(), FileManager: fm}

	w := queueCall(t, handleLists(server), http.MethodPost, "/api/v1/lists", `{"name":"Kids — dubbed"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	if w := queueCall(t, handleLists(server), http.MethodPost, "/api/v1/lists", `{"name":"kids — DUBBED"}`); w.Code != http.StatusConflict {
		t.Errorf("same name: %d", w.Code)
	}
	put := `{"name":"Kids","sources":[{"added_by_hand":true}],"anime":[9,9,0],"except":[7]}`
	if w := queueCall(t, handleList(server), http.MethodPut, "/", put, "id", "kids-dubbed"); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	saved, _ := store.All()
	if len(saved) != 1 || saved[0].ID != "kids-dubbed" || saved[0].Name != "Kids" || len(saved[0].Anime) != 1 {
		t.Fatalf("saved %+v", saved)
	}
	w = queueCall(t, handleLists(server), http.MethodGet, "/api/v1/lists", "")
	var resp struct {
		Data []AnimeList `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || len(resp.Data) != 1 {
		t.Fatalf("get: %s", w.Body.String())
	}
	if got := resp.Data[0].Members; len(got) != 1 || got[0] != 9 {
		t.Errorf("members = %v: 7 is added by hand but an exception", got)
	}
	bad := `{"name":"Kids","sources":[{"account":"mal:me","custom_list":"X"}]}`
	if w := queueCall(t, handleList(server), http.MethodPut, "/", bad, "id", "kids-dubbed"); w.Code != http.StatusBadRequest {
		t.Errorf("bad source: %d", w.Code)
	}
	if w := queueCall(t, handleList(server), http.MethodPut, "/", put, "id", "nope"); w.Code != http.StatusNotFound {
		t.Errorf("unknown list: %d", w.Code)
	}
	if w := queueCall(t, handleList(server), http.MethodDelete, "/", "", "id", "kids-dubbed"); w.Code != http.StatusOK {
		t.Fatalf("delete: %d", w.Code)
	}
	if saved, _ := store.All(); len(saved) != 0 {
		t.Errorf("still there: %+v", saved)
	}
}
