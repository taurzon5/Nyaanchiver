package files

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sort"
	"sync"
	"time"
)

// HeldRelease is a release whose name came close to an anime's title without matching it
// (decisions/172): held for review on the anime's page and the To review page, never downloaded on
// its own. Accept downloads it and keeps Title as an alias of the anime; Reject forgets it.
type HeldRelease struct {
	// ID is "<anime id>-<nyaa id>", or "<anime id>-h<info hash>" for a row without a Nyaa page.
	ID        string `json:"id"`
	AnimeID   int    `json:"anime_id"`
	AnimeName string `json:"anime_name"`
	Cover     string `json:"cover,omitempty"`
	Name      string `json:"name"`
	// Title is the name's title part (nyaa.ReleaseTitle): what Accept keeps as an alias and what a
	// title-wide Reject remembers.
	Title      string    `json:"title"`
	Magnet     string    `json:"magnet"`
	DetailURL  string    `json:"detail_url,omitempty"`
	Size       int64     `json:"size,omitempty"`
	Seeders    int       `json:"seeders,omitempty"`
	UploadedAt time.Time `json:"uploaded_at,omitzero"`
	IsBatch    bool      `json:"is_batch,omitempty"`
	// Unlabeled is a pack known only by its size (nyaa.TorrentResult.UnlabeledPack): Accept maps
	// it as the pass does, its file list or nothing.
	Unlabeled bool `json:"unlabeled,omitempty"`
	// Episodes are the anime's episodes it was found for that were still missing after the pass.
	Episodes []int     `json:"episodes"`
	HeldAt   time.Time `json:"held_at"`
	// Kind is why it is held: "" for a name close to the title (decisions/172), HeldKindLarge for a
	// sure match over ask_first_above_gb waiting for the user's OK (decisions/196).
	Kind string `json:"kind,omitempty"`
}

// HeldKindLarge is a held release that matched outright but is bigger than ask_first_above_gb:
// Accept downloads it (no alias: its name already matches), Reject is Skip, which remembers its
// name so the pass takes the next candidate (decisions/196).
const HeldKindLarge = "large"

// Rejection is a Reject that is remembered: a release by its name, or every release whose title
// part is Title (TitleKey compares them).
type Rejection struct {
	AnimeID int       `json:"anime_id"`
	Name    string    `json:"name,omitempty"`
	Title   string    `json:"title,omitempty"`
	At      time.Time `json:"at"`
}

type reviewFile struct {
	Held     []HeldRelease `json:"held"`
	Rejected []Rejection   `json:"rejected"`
}

// ReviewStore is reviews.json: the releases held for review and the remembered rejections.
type ReviewStore struct {
	path string
	// titleKey turns a title into what two titles are compared by (nyaa.TitleKey). files can't call
	// nyaa's matcher on its own terms for this, so the daemon hands it in.
	titleKey func(string) string
	mu       sync.Mutex
}

// ErrReviewNotFound is an id no held release has.
var ErrReviewNotFound = errors.New("no release held for review with that id")

func NewReviewStore(path string, titleKey func(string) string) *ReviewStore {
	if titleKey == nil {
		titleKey = func(s string) string { return s }
	}
	return &ReviewStore{path: path, titleKey: titleKey}
}

func (s *ReviewStore) load() (reviewFile, error) {
	var f reviewFile
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if len(data) == 0 {
		return f, nil
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return reviewFile{}, fmt.Errorf("reviews.json: %w", err)
	}
	return f, nil
}

func (s *ReviewStore) save(f reviewFile) error {
	if f.Held == nil {
		f.Held = []HeldRelease{}
	}
	if f.Rejected == nil {
		f.Rejected = []Rejection{}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write reviews: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("write reviews: %w", err)
	}
	return nil
}

func (s *ReviewStore) rejected(f reviewFile, animeID int, name, title string) bool {
	key := s.titleKey(title)
	return slices.ContainsFunc(f.Rejected, func(r Rejection) bool {
		return r.AnimeID == animeID && ((r.Name != "" && r.Name == name) || (r.Title != "" && s.titleKey(r.Title) == key))
	})
}

// Sync records one anime's pass: held are the releases it found unsure for episodes still missing,
// missing those episodes. A release already held gets its seeders and episodes refreshed; a
// rejected one is not held again; a held release none of whose episodes is missing any more (the
// episode came from another release) is dropped. Returns the newly held ones.
func (s *ReviewStore) Sync(animeID int, held []HeldRelease, missing []int) ([]HeldRelease, error) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return nil, err
	}
	changed := false
	kept := f.Held[:0:0]
	for _, h := range f.Held {
		if h.AnimeID == animeID {
			h.Episodes = slices.DeleteFunc(slices.Clone(h.Episodes), func(e int) bool { return !slices.Contains(missing, e) })
			if len(h.Episodes) == 0 {
				changed = true
				continue
			}
		}
		kept = append(kept, h)
	}
	f.Held = kept
	added, more := s.add(&f, animeID, held)
	if !changed && !more {
		return nil, nil
	}
	if err := s.save(f); err != nil {
		return nil, err
	}
	return added, nil
}

// Hold adds one anime's held releases, or refreshes the ones already held, and drops nothing: a
// click's own hold (Find again, Get now) knows only its own episodes, unlike a pass's Sync
// (decisions/196). Returns the newly held ones.
func (s *ReviewStore) Hold(animeID int, held []HeldRelease) ([]HeldRelease, error) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return nil, err
	}
	added, changed := s.add(&f, animeID, held)
	if !changed {
		return nil, nil
	}
	if err := s.save(f); err != nil {
		return nil, err
	}
	return added, nil
}

// add holds each of held that isn't rejected, or refreshes its episodes and seeders when it is
// held already.
func (s *ReviewStore) add(f *reviewFile, animeID int, held []HeldRelease) (added []HeldRelease, changed bool) {
	for _, h := range held {
		if h.AnimeID != animeID || s.rejected(*f, animeID, h.Name, h.Title) {
			continue
		}
		i := slices.IndexFunc(f.Held, func(e HeldRelease) bool { return e.ID == h.ID || (e.AnimeID == animeID && e.Name == h.Name) })
		if i >= 0 {
			for _, e := range h.Episodes {
				if !slices.Contains(f.Held[i].Episodes, e) {
					f.Held[i].Episodes = append(f.Held[i].Episodes, e)
				}
			}
			sort.Ints(f.Held[i].Episodes)
			f.Held[i].Seeders = h.Seeders
			changed = true
			continue
		}
		sort.Ints(h.Episodes)
		f.Held = append(f.Held, h)
		added = append(added, h)
		changed = true
	}
	return added, changed
}

// Skipped reports whether the user skipped this release name for the anime (a remembered Reject),
// so the pass leaves it out and the next candidate goes (decisions/196).
func (s *ReviewStore) Skipped(animeID int, name string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(f.Rejected, func(r Rejection) bool { return r.AnimeID == animeID && r.Name != "" && r.Name == name })
}

// List returns the held releases, newest first; animeID 0 lists every anime's.
func (s *ReviewStore) List(animeID int) ([]HeldRelease, error) {
	if s == nil {
		return []HeldRelease{}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return nil, err
	}
	out := []HeldRelease{}
	for _, h := range f.Held {
		if animeID == 0 || h.AnimeID == animeID {
			out = append(out, h)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].HeldAt.After(out[j].HeldAt) })
	return out, nil
}

// Get returns one held release.
func (s *ReviewStore) Get(id string) (HeldRelease, error) {
	held, err := s.List(0)
	if err != nil {
		return HeldRelease{}, err
	}
	for _, h := range held {
		if h.ID == id {
			return h, nil
		}
	}
	return HeldRelease{}, ErrReviewNotFound
}

// Reject drops a held release. remember keeps its name out for that anime; byTitle keeps out every
// release whose title part is the same, and drops the other held releases with it. Neither: it only
// leaves the list, and the next search may hold it again (the user: "allow for both or either or
// none"). Returns how many held releases left the list.
func (s *ReviewStore) Reject(id string, remember, byTitle bool) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return 0, err
	}
	i := slices.IndexFunc(f.Held, func(h HeldRelease) bool { return h.ID == id })
	if i < 0 {
		return 0, ErrReviewNotFound
	}
	h := f.Held[i]
	now := time.Now().UTC()
	if remember {
		f.Rejected = append(f.Rejected, Rejection{AnimeID: h.AnimeID, Name: h.Name, At: now})
	}
	if byTitle && h.Title != "" {
		f.Rejected = append(f.Rejected, Rejection{AnimeID: h.AnimeID, Title: h.Title, At: now})
	}
	key := s.titleKey(h.Title)
	n := len(f.Held)
	f.Held = slices.DeleteFunc(f.Held, func(e HeldRelease) bool {
		return e.ID == id || (byTitle && e.AnimeID == h.AnimeID && s.titleKey(e.Title) == key)
	})
	return n - len(f.Held), s.save(f)
}

// Rejections lists an anime's remembered rejections, newest first.
func (s *ReviewStore) Rejections(animeID int) ([]Rejection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return nil, err
	}
	out := []Rejection{}
	for _, r := range f.Rejected {
		if r.AnimeID == animeID {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

// Forget undoes a rejection: the release name or the title (exactly as listed) may be held again.
func (s *ReviewStore) Forget(animeID int, name, title string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return false, err
	}
	n := len(f.Rejected)
	f.Rejected = slices.DeleteFunc(f.Rejected, func(r Rejection) bool {
		return r.AnimeID == animeID && ((name != "" && r.Name == name) || (title != "" && r.Title == title))
	})
	if len(f.Rejected) == n {
		return false, nil
	}
	return true, s.save(f)
}

// Accepted drops an accepted release and the anime's other held releases of the same title: an
// alias of that title now makes them sure matches, so the next pass takes them. Returns how many
// left the list.
func (s *ReviewStore) Accepted(id string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return 0, err
	}
	i := slices.IndexFunc(f.Held, func(h HeldRelease) bool { return h.ID == id })
	if i < 0 {
		return 0, ErrReviewNotFound
	}
	h := f.Held[i]
	key := s.titleKey(h.Title)
	n := len(f.Held)
	f.Held = slices.DeleteFunc(f.Held, func(e HeldRelease) bool {
		return e.ID == id || (e.AnimeID == h.AnimeID && h.Title != "" && s.titleKey(e.Title) == key)
	})
	return n - len(f.Held), s.save(f)
}
