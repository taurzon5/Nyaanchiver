package daemon

import (
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/kitsu"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// Following a title without AniList (decisions/296): one Kitsu knows, or one known only by its name.
// Its record says all there is of it, and from there it is a followed title like any other: matched
// against every daily sweep and searched on Nyaa by the search queue.

// bookDetailsByID is Kitsu's lookup by id; the tests swap it with bookDetailsSearch.
var bookDetailsByID = kitsu.Get

// SetBookDetails replaces the Kitsu lookups, for the tests of other packages.
func SetBookDetails(search func(string) ([]kitsu.Manga, error), byID func(int) (*kitsu.Manga, error)) {
	bookDetailsSearch, bookDetailsByID = search, byID
}

// The sources of a title found by SearchBookTitles.
const (
	BookSourceAniList = "anilist"
	BookSourceKitsu   = "kitsu"
)

// ErrBookName refuses a title followed by name whose name has no letter or digit, or whose kind isn't
// one of the two.
var ErrBookName = errors.New("a title followed by name needs a name, and the kind manga or light_novel")

// ownBookMedia is a title followed without AniList as the books side reads a title: its record's
// name first, so its folder is the one the scans file the series under.
func ownBookMedia(t files.BookTitle) anilist.BookMedia {
	m := anilist.BookMedia{Id: t.MediaID, Format: anilist.MediaFormatManga, Title: anilist.Title{English: &t.Name},
		CoverImage: anilist.CoverImage{Large: t.Cover, Medium: t.Cover}}
	switch {
	case t.Kind == anilist.BookKindLightNovel:
		m.Format = anilist.MediaFormatNovel
	case t.OneShot:
		m.Format = anilist.MediaFormatOneShot
	}
	if len(t.Names) > 0 {
		m.Title.Romaji, m.Synonyms = &t.Names[0], t.Names[1:]
	}
	if t.Volumes > 0 {
		m.Volumes = &t.Volumes
	}
	return m
}

// kitsuBookTitle is the record of a Kitsu title: Kitsu's main title as its name (as the scans file
// it), its English one next, then the rest but the abbreviations, which match too much.
func kitsuBookTitle(id int, m kitsu.Manga) files.BookTitle {
	t := files.BookTitle{MediaID: files.KitsuBookIDBase + id, Name: m.Name(), Kind: kitsuBookKind(m), OneShot: m.Subtype == "oneshot",
		Volumes: m.FinishedVolumes(), Cover: m.Cover}
	seen := map[string]bool{bookTitleKey(t.Name): true}
	for _, a := range m.Abbreviated {
		seen[bookTitleKey(a)] = true
	}
	rest := slices.Clone(m.Names)
	slices.Sort(rest) // Kitsu's titles come from a map
	for _, n := range append([]string{m.English}, rest...) {
		if key := bookTitleKey(n); key != "" && !seen[key] {
			seen[key] = true
			t.Names = append(t.Names, strings.TrimSpace(n))
		}
	}
	return t
}

func kitsuBookKind(m kitsu.Manga) string {
	if m.Subtype == "novel" {
		return anilist.BookKindLightNovel
	}
	return anilist.BookKindManga
}

// matchKitsu is the hit of the kind with one of its names in want (bookTitleKey's), as strict as the
// AniList match (anilistScanTitle); nil when none has.
func matchKitsu(found []kitsu.Manga, want map[string]bool, kind string) *kitsu.Manga {
	for i := range found {
		if kitsuBookKind(found[i]) != scanBookKind(kind) {
			continue
		}
		for _, n := range found[i].Names {
			if want[bookTitleKey(n)] {
				return &found[i]
			}
		}
	}
	return nil
}

// followedTitle is a followed title by every name it is known by.
type followedTitle struct {
	id   int
	kind string
	keys map[string]bool // bookTitleKey's
}

func newFollowedTitle(t files.BookTitle, media *anilist.BookMedia) followedTitle {
	f := followedTitle{id: t.MediaID, kind: t.Kind, keys: bookNameKeys(append([]string{t.Name}, t.Names...))}
	if media != nil {
		_, names := bookTitles(*media)
		for k := range bookNameKeys(names) {
			f.keys[k] = true
		}
	}
	return f
}

// bookNameKeys is names as bookTitleKey compares them, the empty ones left out.
func bookNameKeys(names []string) map[string]bool {
	keys := map[string]bool{}
	for _, n := range names {
		if k := bookTitleKey(n); k != "" {
			keys[k] = true
		}
	}
	return keys
}

func shareKey(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

// followedTitles is every followed title by its names: its record's, and AniList's when it is one of
// AniList's and can be read (cached, as GET /books reads them).
func followedTitles(priority anilist.Priority) []followedTitle {
	store := bookStore.Load()
	if store == nil {
		return nil
	}
	all, err := store.All()
	if err != nil {
		return nil
	}
	titles, listed := followedBooks(all)
	views, _ := bookViews(titles, listed, priority)
	out := make([]followedTitle, len(views))
	for i, v := range views {
		out[i] = newFollowedTitle(v.BookTitle, v.Media)
	}
	return out
}

// followedByName is the id of the followed title of the kind that has one of names among its own,
// case and punctuation aside; 0 for none.
func followedByName(followed []followedTitle, names []string, kind string) int {
	keys := bookNameKeys(names)
	for _, f := range followed {
		if f.kind == kind && shareKey(f.keys, keys) {
			return f.id
		}
	}
	return 0
}

// followOwnBook saves a title followed without AniList. A title followed already under one of its
// names, whatever its source, is refused: the two would download the same volumes twice.
func followOwnBook(t files.BookTitle) (BookView, error) {
	store := bookStore.Load()
	if store == nil {
		return BookView{}, ErrNoBookStore
	}
	names := append([]string{t.Name}, t.Names...)
	if followedByName(followedTitles(anilist.PriorityCritical), names, t.Kind) != 0 {
		return BookView{}, ErrBookFollowed
	}
	t.ByHand, t.AddedAt = true, time.Now().UTC()
	if _, err := store.Update(func(all map[int]files.BookTitle) error {
		for { // two names never share an id: a taken one belongs to another title
			if _, taken := all[t.MediaID]; !taken {
				break
			}
			if t.MediaID < files.NamedBookIDBase {
				return ErrBookFollowed // Kitsu's own id: the same title under a new name
			}
			t.MediaID++
		}
		all[t.MediaID] = t
		return nil
	}); err != nil {
		return BookView{}, err
	}
	adoptBookDownloads(t.MediaID, names, t.Kind)
	m := ownBookMedia(t)
	return BookView{BookTitle: t, Media: &m, AutoDownloads: t.AutoDownloads()}, nil
}

// ownFollowOf is the title followed without AniList that is this one of AniList's, by its names and
// kind: the one its volumes go to (joinTwins). false for none.
func ownFollowOf(all map[int]files.BookTitle, media anilist.BookMedia) (files.BookTitle, bool) {
	_, names := bookTitles(media)
	keys := bookNameKeys(names)
	for _, t := range all {
		if files.IsOwnBookID(t.MediaID) && t.Kind == media.Kind() && shareKey(newFollowedTitle(t, nil).keys, keys) {
			return t, true
		}
	}
	return files.BookTitle{}, false
}

// adoptBookDownloads gives a title the user just followed the releases downloaded of it before: those
// of its kind recorded under one of its names for no followed title, whether a scan took them by name
// (id 0) or they came under another id (a reading list no longer read, a title unfollowed since).
// Without it their volumes would download again.
func adoptBookDownloads(mediaID int, names []string, kind string) {
	s := bookDownloadStore.Load()
	followed, err := FollowedBookIDs()
	if s == nil || err != nil {
		return
	}
	keys := bookNameKeys(names)
	adopted := 0
	if err := s.Update(func(all map[string]files.BookDownload) error {
		adopted = 0
		for hash, rec := range all {
			if rec.MediaID != mediaID && !followed[rec.MediaID] && scanBookKind(rec.Kind) == kind && keys[bookTitleKey(rec.Name)] {
				rec.MediaID = mediaID
				all[hash] = rec
				adopted++
			}
		}
		return nil
	}); err != nil {
		logger.Logger.Warn().Err(err).Int("media_id", mediaID).Msg("Books: failed to give a followed title its earlier downloads")
		return
	}
	if adopted > 0 {
		logger.Logger.Info().Int("media_id", mediaID).Int("count", adopted).Msg("Books: a followed title has its earlier downloads")
	}
}

// followKitsuBook follows a title by its Kitsu id.
func followKitsuBook(id int) (BookView, error) {
	m, err := bookDetailsByID(id)
	switch {
	case err != nil:
		return BookView{}, fmt.Errorf("read the title from Kitsu: %w", err)
	case m == nil || bookTitleKey(m.Name()) == "":
		return BookView{}, ErrBookNotFound
	}
	return followOwnBook(kitsuBookTitle(id, *m))
}

// FollowBookByName follows a title by its name and kind: Kitsu's when it knows one of exactly that
// name, so it brings the other names its releases go by; else the name alone.
func FollowBookByName(name, kind string) (BookView, error) {
	name = strings.TrimSpace(name)
	key := bookTitleKey(name)
	if key == "" || (kind != anilist.BookKindManga && kind != anilist.BookKindLightNovel) {
		return BookView{}, ErrBookName
	}
	found, err := bookDetailsSearch(name)
	if err != nil {
		logger.Logger.Info().Err(err).Str("title", name).Msg("Books: Kitsu couldn't be read; following the title by its name alone")
	}
	if m := matchKitsu(found, map[string]bool{key: true}, kind); m != nil {
		if id, err := strconv.Atoi(m.ID); err == nil {
			return followOwnBook(kitsuBookTitle(id, *m))
		}
	}
	h := fnv.New32a()
	h.Write([]byte(kind + "\x00" + key))
	return followOwnBook(files.BookTitle{MediaID: files.NamedBookIDBase + int(h.Sum32()%100_000_000), Name: name, Kind: kind})
}

// FoundBook is one title of a books search.
type FoundBook struct {
	Media  anilist.BookMedia
	Source string
	// Followed is the id it is followed under, 0 when it isn't.
	Followed int
}

// SearchBookTitles searches AniList and Kitsu at once. AniList's titles come first; a Kitsu one that is
// among them already, by name and kind, is left out. One site that can't be read leaves the other's
// titles; it fails only when both do.
func SearchBookTitles(term string) ([]FoundBook, error) {
	var fromAniList []anilist.BookMedia
	var fromKitsu []kitsu.Manga
	var aniErr, kitsuErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); fromAniList, aniErr = anilist.SearchBooks(term) }()
	go func() { defer wg.Done(); fromKitsu, kitsuErr = bookDetailsSearch(term) }()
	wg.Wait()
	if aniErr != nil && kitsuErr != nil {
		return nil, fmt.Errorf("search AniList: %w; search Kitsu: %w", aniErr, kitsuErr)
	}
	if err := errors.Join(aniErr, kitsuErr); err != nil {
		logger.Logger.Warn().Err(err).Str("term", term).Msg("Books search: one of the two sites couldn't be read")
	}
	followed := followedTitles(anilist.PriorityDisposable)
	out := make([]FoundBook, 0, len(fromAniList)+len(fromKitsu))
	have := map[string]bool{}
	for _, m := range fromAniList {
		f := FoundBook{Media: m, Source: BookSourceAniList}
		_, names := bookTitles(m)
		for _, n := range names {
			have[m.Kind()+":"+bookTitleKey(n)] = true
		}
		if slices.ContainsFunc(followed, func(t followedTitle) bool { return t.id == m.Id }) {
			f.Followed = m.Id
		} else if id := followedByName(followed, names, m.Kind()); files.IsOwnBookID(id) {
			f.Followed = id
		}
		out = append(out, f)
	}
	for _, k := range fromKitsu {
		id, err := strconv.Atoi(k.ID)
		if err != nil || bookTitleKey(k.Name()) == "" {
			continue
		}
		t := kitsuBookTitle(id, k)
		names := append([]string{t.Name}, t.Names...)
		if slices.ContainsFunc(names, func(n string) bool { return have[t.Kind+":"+bookTitleKey(n)] }) {
			continue
		}
		out = append(out, FoundBook{Media: ownBookMedia(t), Source: BookSourceKitsu, Followed: followedByName(followed, names, t.Kind)})
	}
	return out, nil
}

// followedReleases sets each release's FollowedID: the followed title it was filed under, or the one
// of its title's name and kind.
func followedReleases(releases []files.BookScanRelease) {
	followed := followedTitles(anilist.PriorityDisposable)
	for i := range releases {
		r := &releases[i]
		r.FollowedID = followedByName(followed, []string{r.Title}, scanBookKind(r.Kind))
		if r.MediaID != 0 && slices.ContainsFunc(followed, func(t followedTitle) bool { return t.id == r.MediaID }) {
			r.FollowedID = r.MediaID
		}
	}
}

// unreadBookStates are the followed titles missing from states, which AniList couldn't be read for,
// by their records' names: what the daily scan leaves alone still includes them.
func unreadBookStates(states []bookTitleState) []bookTitleState {
	store := bookStore.Load()
	if store == nil {
		return nil
	}
	all, err := store.All()
	if err != nil {
		return nil
	}
	read := map[int]bool{}
	for _, s := range states {
		read[s.media.Id] = true
		for _, id := range s.twins {
			read[id] = true
		}
	}
	titles, _ := followedBooks(all)
	var out []bookTitleState
	for _, t := range titles {
		if !read[t.MediaID] {
			media := unmatchedBookMedia(t.Name, scanFileKind(t.Kind))
			media.Id, media.Synonyms = t.MediaID, t.Names
			out = append(out, bookTitleState{title: t, media: media})
		}
	}
	return out
}

// scanFileKind is the file kind of a title's kind: scanBookKind the other way.
func scanFileKind(kind string) string {
	if kind == anilist.BookKindLightNovel {
		return nyaa.BookFileLightNovel
	}
	return nyaa.BookFileManga
}

// numberedByFiles gives a release named without its volumes ("BLAME! Master Edition"), or with bare
// numbers only ("The Apothecary Diaries 01-16"), the marked volumes of the files a download takes. A
// release with no number at all is volume 1 when it is a single file and the title a one-shot. false
// when it still has no number: neither its name nor its files say.
func numberedByFiles(rel *nyaa.BookRelease, bookFiles []nyaa.BookFile, oneShot bool) bool {
	if len(rel.Volumes) > 0 {
		return true
	}
	var taken []nyaa.BookFile
	for _, f := range bookFiles {
		if f.Ticked {
			taken = append(taken, f)
		}
	}
	if vols := heldVolumes(*rel, taken, nil, false); len(vols) > 0 {
		rel.Volumes, rel.Unmarked = vols, nil
		return true
	}
	if len(rel.Unmarked) > 0 {
		return true
	}
	if oneShot && len(taken) == 1 {
		rel.Volumes = []nyaa.NumberRange{{From: 1, To: 1}}
		return true
	}
	return false
}

// numberFollowed reads the files of a followed title's releases whose name gives no volume it can use,
// as the scans do (numberedByFiles), so what the daily scan leaves to the title is not lost. At most
// maxBookListReads lists, each kept once read; one Nyaa can't show stays as it is.
func numberFollowed(configs *files.Config, media anilist.BookMedia, cands []nyaa.BookCandidate) []nyaa.BookCandidate {
	kind := scanFileKind(media.Kind())
	ceiling := int64(configs.BookPackCeilingGB(kind) * (1 << 30))
	out := slices.Clone(cands)
	reads := 0
	for i := range out {
		c := &out[i]
		chapters := c.Release.VolumeChapter || len(c.Release.Chapters) > 0
		seeders, _ := strconv.Atoi(c.Seeders)
		if chapters || c.NyaaID == 0 || seeders < configs.MinSeeders || c.Size > ceiling || reads >= maxBookListReads ||
			len(candidateVolumes(media, *c)) > 0 {
			continue
		}
		reads++
		list, err := bookFileList(c.NyaaID)
		if err != nil {
			logger.Logger.Debug().Err(err).Str("release", c.Name).Msg("Books: couldn't read a release's files for its volumes")
			continue
		}
		if bookFiles, fileKind := nyaa.BookFiles(list, bookFormats(configs)); fileKind == kind {
			numberedByFiles(&c.Release, bookFiles, oneShotMedia(media))
		}
	}
	return out
}
