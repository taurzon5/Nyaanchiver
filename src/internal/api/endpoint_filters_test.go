package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// A filter is made on no list, saved whole against the lists that exist, listed for the anime its
// lists hold, and a deleted list leaves the filters that named it (decisions/200).
func TestFilters_CreateSaveForAnimeAndDelete(t *testing.T) {
	dir := t.TempDir()
	ls := files.NewListStore(filepath.Join(dir, files.ListsFileName))
	fs := files.NewFilterStore(filepath.Join(dir, files.FiltersFileName))
	prevL, prevF := daemon.ListStore(), daemon.FilterStore()
	daemon.SetListStore(ls)
	daemon.SetFilterStore(fs)
	t.Cleanup(func() { daemon.SetListStore(prevL); daemon.SetFilterStore(prevF) })
	if _, err := ls.Update(func([]files.AnimeList) ([]files.AnimeList, error) {
		return []files.AnimeList{{ID: "mine", Name: "Mine", Anime: []int{21}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	server := &Server{State: daemon.NewState(), FileManager: &mockFileManager{configs: &files.Config{}}}

	w := queueCall(t, handleFilters(server), http.MethodPost, "/api/v1/filters", `{"name":"Dual audio BD"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	put := `{"name":"Dual audio BD","enabled":true,"lists":["mine"],"priority":20,"audio_languages":{"match":["ja","en"],"logic":"all"}}`
	if w := queueCall(t, handleFilter(server), http.MethodPut, "/", put, "id", "dual-audio-bd"); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	if w := queueCall(t, handleFilter(server), http.MethodPut, "/", `{"name":"x","lists":["nope"]}`, "id", "dual-audio-bd"); w.Code != http.StatusBadRequest {
		t.Errorf("unknown list: %d", w.Code)
	}
	if w := queueCall(t, handleFilter(server), http.MethodPut, "/", `{"name":"x","kinds":["season"]}`, "id", "dual-audio-bd"); w.Code != http.StatusBadRequest {
		t.Errorf("bad kind: %d", w.Code)
	}
	w = queueCall(t, handleAnimeFilters(server), http.MethodGet, "/", "", "id", "21")
	var resp struct {
		Data AnimeFilters `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || len(resp.Data.Lists) != 1 || len(resp.Data.Filters) != 1 || resp.Data.Filters[0].Priority != 20 {
		t.Fatalf("for anime: %s", w.Body.String())
	}
	if w := queueCall(t, handleList(server), http.MethodDelete, "/", "", "id", "mine"); w.Code != http.StatusOK {
		t.Fatalf("delete list: %d", w.Code)
	}
	all, _ := fs.All()
	if len(all) != 1 || len(all[0].Lists) != 0 {
		t.Errorf("the deleted list must leave the filter: %+v", all)
	}
	if w := queueCall(t, handleFilter(server), http.MethodDelete, "/", "", "id", "dual-audio-bd"); w.Code != http.StatusOK {
		t.Fatalf("delete filter: %d", w.Code)
	}
}
