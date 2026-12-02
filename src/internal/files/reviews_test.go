package files

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func heldOf(id string, anime int, name, title string, eps ...int) HeldRelease {
	return HeldRelease{ID: id, AnimeID: anime, Name: name, Title: title, Magnet: "m" + id, Episodes: eps}
}

func TestReviewStore_SyncHoldsRefreshesAndDropsCovered(t *testing.T) {
	s := NewReviewStore(filepath.Join(t.TempDir(), "reviews.json"), strings.ToLower)
	if n, err := s.Sync(1, []HeldRelease{heldOf("1-1", 1, "A - 01", "A", 1), heldOf("1-2", 1, "A - 02", "A", 2)}, []int{1, 2}); err != nil || len(n) != 2 {
		t.Fatalf("held %d, %v", len(n), err)
	}
	// Episode 1 came from elsewhere: its hold leaves; the other stays without a duplicate.
	if n, _ := s.Sync(1, []HeldRelease{heldOf("1-2", 1, "A - 02", "A", 2)}, []int{2}); len(n) != 0 {
		t.Fatalf("re-held %d", len(n))
	}
	held, _ := s.List(1)
	if len(held) != 1 || held[0].ID != "1-2" {
		t.Fatalf("held = %+v", held)
	}
	// Another anime's holds are not touched by this anime's pass.
	_, _ = s.Sync(2, []HeldRelease{heldOf("2-9", 2, "B - 01", "B", 1)}, []int{1})
	if _, _ = s.Sync(1, nil, nil); true {
		if all, _ := s.List(0); len(all) != 1 || all[0].AnimeID != 2 {
			t.Fatalf("all = %+v", all)
		}
	}
}

// Reject remembers the release, its title, both or neither.
func TestReviewStore_RejectChoices(t *testing.T) {
	s := NewReviewStore(filepath.Join(t.TempDir(), "reviews.json"), strings.ToLower)
	hold := func() {
		_, _ = s.Sync(1, []HeldRelease{heldOf("1-1", 1, "Re - 01", "Tokyo Ghoul re", 1), heldOf("1-2", 1, "Re - 02", "Tokyo Ghoul re", 2), heldOf("1-3", 1, "Other - 03", "Other", 3)}, []int{1, 2, 3})
	}
	hold()
	if n, err := s.Reject("1-1", false, false); err != nil || n != 1 {
		t.Fatalf("neither: removed %d, %v", n, err)
	}
	hold()
	if held, _ := s.List(1); len(held) != 3 {
		t.Fatalf("neither remembered nothing, so it is held again: %d", len(held))
	}
	if n, _ := s.Reject("1-1", true, false); n != 1 {
		t.Fatalf("release: removed %d", n)
	}
	hold()
	if held, _ := s.List(1); len(held) != 2 {
		t.Fatalf("a remembered release stays out: %+v", held)
	}
	if n, _ := s.Reject("1-2", false, true); n != 1 {
		t.Fatalf("title: removed %d", n)
	}
	hold()
	if held, _ := s.List(1); len(held) != 1 || held[0].ID != "1-3" {
		t.Fatalf("a remembered title keeps every release of it out: %+v", held)
	}
	rej, _ := s.Rejections(1)
	if len(rej) != 2 {
		t.Fatalf("rejections = %+v", rej)
	}
	if ok, _ := s.Forget(1, "", "Tokyo Ghoul re"); !ok {
		t.Fatal("forget the title")
	}
	hold()
	if held, _ := s.List(1); len(held) != 2 {
		t.Fatalf("after forgetting the title, only the remembered release stays out: %+v", held)
	}
	if _, err := s.Reject("nope", true, true); err != ErrReviewNotFound {
		t.Fatalf("err = %v", err)
	}
}

// Hold adds and refreshes but drops nothing: a click's hold knows only its own episodes, and the
// anime's other held rows stay (decisions/196). A rejected release isn't held again.
func TestReviewStore_HoldDropsNothing(t *testing.T) {
	s := NewReviewStore(filepath.Join(t.TempDir(), "reviews.json"), strings.ToLower)
	if _, err := s.Sync(7, []HeldRelease{{ID: "7-1", AnimeID: 7, Name: "unsure", Episodes: []int{3}}}, []int{3}); err != nil {
		t.Fatal(err)
	}
	added, err := s.Hold(7, []HeldRelease{{ID: "7-2", AnimeID: 7, Name: "big", Episodes: []int{5}, Kind: HeldKindLarge}})
	if err != nil || len(added) != 1 {
		t.Fatalf("added %+v, err %v", added, err)
	}
	if again, _ := s.Hold(7, []HeldRelease{{ID: "7-2", AnimeID: 7, Name: "big", Episodes: []int{6}, Kind: HeldKindLarge}}); len(again) != 0 {
		t.Errorf("a release already held is refreshed, not added: %+v", again)
	}
	list, _ := s.List(7)
	if len(list) != 2 {
		t.Fatalf("both rows stay, got %+v", list)
	}
	for _, h := range list {
		if h.Name == "big" && !slices.Equal(h.Episodes, []int{5, 6}) {
			t.Errorf("big episodes = %v, want [5 6]", h.Episodes)
		}
	}
}
