package daemon

import (
	"slices"
	"sync"
	"sync/atomic"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

// listStore is the lists made in the app (decisions/199), set at boot.
var listStore atomic.Pointer[files.ListStore]

// SetListStore sets the lists' store; nil leaves the daemon with no lists.
func SetListStore(s *files.ListStore) { listStore.Store(s) }

// ListStore is the store the API edits the lists through; nil when unset.
func ListStore() *files.ListStore { return listStore.Load() }

// loadLists is the lists; nil when there is no store or it can't be read, which reads as "no list".
func loadLists() []files.AnimeList {
	s := listStore.Load()
	if s == nil {
		return nil
	}
	list, err := s.All()
	if err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to read the lists; using the last good read")
		if last := lastLists.Load(); last != nil {
			return *last
		}
		return nil
	}
	lastLists.Store(&list)
	return list
}

// lastLists is the last good read of the lists: a read that fails keeps it, so a broken file
// doesn't turn the filters off for a check (decisions/200).
var lastLists atomic.Pointer[[]files.AnimeList]

// listMembership is which anime each account's status lists and custom lists held the last time a
// pass read them (decisions/199): what a list's sources resolve against. Like accountLists, an
// account whose fetch failed keeps its previous answer, and only the download statuses are read,
// so a source naming another status holds nothing.
type listMembership struct {
	mu       sync.RWMutex
	statuses map[string]map[string]map[int]bool // account -> list status -> media ids
	custom   map[string]map[string]map[int]bool // account -> custom list name -> media ids
}

var passMembership = &listMembership{}

// record replaces one account's membership with what its fetch just read. A nil custom keeps the
// account's previous custom-list membership: that part of the fetch failed.
func (m *listMembership) record(account string, statuses, custom map[string]map[int]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.statuses == nil {
		m.statuses = map[string]map[string]map[int]bool{}
		m.custom = map[string]map[string]map[int]bool{}
	}
	m.statuses[account] = statuses
	if custom != nil {
		m.custom[account] = custom
	}
}

// listScope is what a list resolves against besides the recorded membership: the anime added by
// hand, and the accounts in the config. A source naming an account no longer configured holds
// nothing, even while its last answer lingers in memory (decisions/126's rule).
type listScope struct {
	standalone []int
	accounts   []string
}

// newListScope is the scope for cfg and the standalone file.
func newListScope(cfg *files.Config, standalone []int) listScope {
	if cfg == nil {
		return listScope{standalone: standalone}
	}
	return listScope{standalone: standalone, accounts: configuredAccounts(cfg)}
}

func (sc listScope) counts(src files.ListSource) bool {
	return slices.Contains(sc.accounts, src.Account)
}

func (m *listMembership) holds(src files.ListSource, mediaID int) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	switch {
	case src.Status != "":
		return m.statuses[src.Account][src.Status][mediaID]
	case src.CustomList != "":
		return m.custom[src.Account][src.CustomList][mediaID]
	}
	return false
}

func (m *listMembership) members(src files.ListSource) []int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var set map[int]bool
	switch {
	case src.Status != "":
		set = m.statuses[src.Account][src.Status]
	case src.CustomList != "":
		set = m.custom[src.Account][src.CustomList]
	}
	out := make([]int, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	return out
}

func addMember(sets map[string]map[int]bool, key string, mediaID int) {
	if key == "" {
		return
	}
	if sets[key] == nil {
		sets[key] = map[int]bool{}
	}
	sets[key][mediaID] = true
}

// listHolds reports whether the list holds mediaID: an exception never, an anime picked one by one
// always, else any of its sources.
func listHolds(l files.AnimeList, mediaID int, sc listScope) bool {
	if slices.Contains(l.Except, mediaID) {
		return false
	}
	if slices.Contains(l.Anime, mediaID) {
		return true
	}
	for _, src := range l.Sources {
		if src.AddedByHand {
			if slices.Contains(sc.standalone, mediaID) {
				return true
			}
			continue
		}
		if sc.counts(src) && passMembership.holds(src, mediaID) {
			return true
		}
	}
	return false
}

// ListMembers is the media ids the list holds now, sorted, for cfg's accounts and the anime added by
// hand (standalone).
func ListMembers(l files.AnimeList, cfg *files.Config, standalone []int) []int {
	sc := newListScope(cfg, standalone)
	set := map[int]bool{}
	for _, id := range l.Anime {
		set[id] = true
	}
	for _, src := range l.Sources {
		if src.AddedByHand {
			for _, id := range sc.standalone {
				set[id] = true
			}
			continue
		}
		if !sc.counts(src) {
			continue
		}
		for _, id := range passMembership.members(src) {
			set[id] = true
		}
	}
	out := make([]int, 0, len(set))
	for id := range set {
		if !slices.Contains(l.Except, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// ListsOf is the ids of the lists that hold mediaID, in the lists' order.
func ListsOf(lists []files.AnimeList, mediaID int, cfg *files.Config, standalone []int) []string {
	sc := newListScope(cfg, standalone)
	var out []string
	for _, l := range lists {
		if listHolds(l, mediaID, sc) {
			out = append(out, l.ID)
		}
	}
	return out
}
