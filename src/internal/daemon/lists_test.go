package daemon

import (
	"slices"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

// listsConfig configures the two accounts withMembership records.
func listsConfig() *files.Config {
	return &files.Config{AnilistUsernames: []string{"me"}, MALUsernames: []string{"me"}}
}

func withMembership(t *testing.T) {
	t.Helper()
	prev := passMembership
	passMembership = &listMembership{}
	t.Cleanup(func() { passMembership = prev })
	passMembership.record("anilist:me",
		map[string]map[int]bool{"CURRENT": {1: true, 2: true}, "REPEATING": {3: true}},
		map[string]map[int]bool{"Kids": {2: true, 4: true}})
	passMembership.record("mal:me", map[string]map[int]bool{"CURRENT": {5: true}}, nil)
}

// A list is its sources, plus the anime picked one by one, minus the exceptions (decisions/199).
func TestListMembers_SourcesPickedAndExceptions(t *testing.T) {
	withMembership(t)
	l := files.AnimeList{
		ID: "kids",
		Sources: []files.ListSource{
			{Account: "anilist:me", CustomList: "Kids"},
			{Account: "mal:me", Status: "CURRENT"},
			{AddedByHand: true},
		},
		Anime:  []int{9},
		Except: []int{4},
	}
	got := ListMembers(l, listsConfig(), []int{7})
	if want := []int{2, 5, 7, 9}; !slices.Equal(got, want) {
		t.Fatalf("members = %v, want %v", got, want)
	}
	for id, want := range map[int]bool{2: true, 4: false, 5: true, 7: true, 9: true, 1: false} {
		if got := listHolds(l, id, newListScope(listsConfig(), []int{7})); got != want {
			t.Errorf("holds %d = %v, want %v", id, got, want)
		}
	}
	// A status the checks never read holds nothing.
	if got := ListMembers(files.AnimeList{Sources: []files.ListSource{{Account: "anilist:me", Status: "PLANNING"}}}, listsConfig(), nil); len(got) != 0 {
		t.Errorf("an unread status = %v", got)
	}
	// An account no longer in the config holds nothing, though its last answer lingers.
	if got := ListMembers(l, &files.Config{AnilistUsernames: []string{"me"}}, nil); !slices.Equal(got, []int{2, 9}) {
		t.Errorf("without the MAL account = %v, want [2 9]", got)
	}
}

// A custom-list read that failed (nil) keeps the account's previous custom-list membership; the
// statuses are replaced (decisions/199).
func TestListMembership_FailedCustomReadKeepsThePreviousAnswer(t *testing.T) {
	withMembership(t)
	passMembership.record("anilist:me", map[string]map[int]bool{"CURRENT": {1: true}}, nil)
	l := files.AnimeList{Sources: []files.ListSource{{Account: "anilist:me", CustomList: "Kids"}, {Account: "anilist:me", Status: "REPEATING"}}}
	if got := ListMembers(l, listsConfig(), nil); !slices.Equal(got, []int{2, 4}) {
		t.Errorf("members = %v, want the previous Kids members [2 4] and no REPEATING", got)
	}
	passMembership.record("anilist:me", map[string]map[int]bool{}, map[string]map[int]bool{})
	if got := ListMembers(l, listsConfig(), nil); len(got) != 0 {
		t.Errorf("a read that found no custom list empties it, got %v", got)
	}
}

func TestListsOf_InTheListsOrder(t *testing.T) {
	withMembership(t)
	lists := []files.AnimeList{
		{ID: "watching", Sources: []files.ListSource{{Account: "anilist:me", Status: "CURRENT"}}},
		{ID: "none"},
		{ID: "kids", Sources: []files.ListSource{{Account: "anilist:me", CustomList: "Kids"}}},
	}
	if got := ListsOf(lists, 2, listsConfig(), nil); !slices.Equal(got, []string{"watching", "kids"}) {
		t.Errorf("lists of 2 = %v", got)
	}
	if got := ListsOf(lists, 99, listsConfig(), nil); got != nil {
		t.Errorf("lists of 99 = %v", got)
	}
}
