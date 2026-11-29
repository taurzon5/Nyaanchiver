package files

import (
	"path/filepath"
	"testing"
)

func TestListSource_Validate(t *testing.T) {
	ok := []ListSource{
		{Account: "anilist:me", Status: "CURRENT"},
		{Account: "mal:me", Status: "PLANNING"},
		{Account: "anilist:me", CustomList: "Kids"},
		{AddedByHand: true},
	}
	for _, s := range ok {
		if err := s.Validate(); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	bad := []ListSource{
		{},
		{Account: "anilist:me"},
		{Account: "anilist:me", Status: "CURRENT", CustomList: "Kids"},
		{Account: "mal:me", CustomList: "Kids"},
		{Account: "me", Status: "CURRENT"},
		{Account: "anilist:me", Status: "WATCHING"},
		{Account: "anilist:me", AddedByHand: true},
	}
	for _, s := range bad {
		if err := s.Validate(); err == nil {
			t.Errorf("%+v must be refused", s)
		}
	}
}

func TestListStore_SavesAndIDsStayOnRename(t *testing.T) {
	s := NewListStore(filepath.Join(t.TempDir(), ListsFileName))
	if got, _ := s.All(); len(got) != 0 {
		t.Fatalf("a new store is empty, got %v", got)
	}
	if _, err := s.Update(func(l []AnimeList) ([]AnimeList, error) {
		id := ListID("Kids — dubbed", func(string) bool { return false })
		return append(l, AnimeList{ID: id, Name: "Kids — dubbed"}), nil
	}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.All()
	if len(got) != 1 || got[0].ID != "kids-dubbed" {
		t.Fatalf("got %+v", got)
	}
	if id := ListID("Kids dubbed", func(id string) bool { return id == "kids-dubbed" }); id != "kids-dubbed-2" {
		t.Errorf("taken id: %s", id)
	}
	if id := ListID("!!!", func(string) bool { return false }); id != "list" {
		t.Errorf("empty slug: %s", id)
	}
}
