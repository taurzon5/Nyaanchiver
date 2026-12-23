package daemon

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
	"github.com/taurzon5/Nyaanchiver/src/internal/torrents"
)

// The automatic volumes (the books spec, build step 3, slice 5): a followed title's missing volumes
// are picked by the fixed rule from its releases, found by an online search (the shared search
// queue, a books worker of its own) or offline in the daily sweep's English Literature rows
// (decisions/232).

// bookSearchEvery is how long a title waits for its next online search: volumes come out every few
// months, and the daily sweep brings the new ones in between.
const bookSearchEvery = 7 * 24 * time.Hour

// maxBookListReads caps the file lists one search of a title reads from Nyaa (each list is kept
// once read, decisions/163).
const maxBookListReads = 6

// bookSearchResult is a title's last search, in memory: what GET /books says of it.
type bookSearchResult struct {
	At      time.Time
	Missing []int
	Added   []string
	Err     string
}

var lastBookSearches sync.Map // media id → bookSearchResult

// ownedBookVolumes are the volumes a title has: those its book torrents hold (still in qBittorrent
// or released into the folder) and, with book_count_existing, those whose files are in its series
// folders already, read from the file names (a bare number by seriesFolderBareVolumes). side are its
// side volumes (volume 0, a decimal one), read file by file: the records' merged ranges lose a
// decimal next to its volume (decisions/241).
func ownedBookVolumes(configs *files.Config, backend torrents.TorrentBackend, media anilist.BookMedia, kind string) (owned map[int]bool, side map[float64]bool) {
	owned, side = map[int]bool{}, map[float64]bool{}
	downloads, vols := bookDownloadsOf(backend, media.Id, media.Name(), kind)
	addRanges(owned, vols)
	for _, d := range downloads {
		if d.State != "gone" {
			addRecordSideVolumes(side, d.BookDownload)
		}
	}
	if !configs.BookCountExisting {
		return owned, side
	}
	var bare []bareBookFile
	for _, d := range existingBookDirs(configs, backend, media.Id, media.Name(), kind) {
		entries, err := os.ReadDir(d.path)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || strings.HasSuffix(e.Name(), ".part") {
				continue
			}
			rel := nyaa.ParseBookRelease(e.Name())
			if rel.VolumeChapter || (d.flat && !flatFileIsOfKind(d, kind, e, rel)) {
				continue
			}
			addRanges(owned, rel.Volumes)
			addSideVolumes(side, rel.Volumes)
			if len(rel.Volumes) == 0 && len(rel.Unmarked) > 0 {
				if info, err := e.Info(); err == nil {
					bare = append(bare, bareBookFile{numbers: rel.Unmarked, sizeBytes: info.Size()})
				}
			}
		}
	}
	for _, numbers := range seriesFolderBareVolumes(media, bare) {
		addRanges(owned, numbers)
		addSideVolumes(side, numbers)
	}
	return owned, side
}

// flatFileIsOfKind says whether a file of a series straight in a books folder is a volume of the
// title's kind: a same-named series of the other kind may be there too (decisions/295). A comic
// archive is manga only. An EPUB or a PDF is a novel's in a folder for novels only, and in one for
// manga only a manga's when it is the size of a volume. In any other folder it is never a manga's
// (none is downloaded automatically), and a novel's only when it can't be a manga's: marked as a
// volume, with no chapter, below a manga volume's size. Any other file (a cover image) is no volume.
func flatFileIsOfKind(d existingBookDir, kind string, e os.DirEntry, rel nyaa.BookRelease) bool {
	switch k, _ := nyaa.BookFileKind(e.Name()); k {
	case nyaa.BookFileManga:
		return kind == nyaa.BookFileManga
	case nyaa.BookFileLightNovel:
		novel := kind == nyaa.BookFileLightNovel
		switch {
		case d.onlyKind && novel:
			return true
		case !d.onlyKind && !novel:
			return false
		case !d.onlyKind && (len(rel.Volumes) == 0 || len(rel.Chapters) > 0):
			return false // a manga's chapter is as small as a novel
		}
		info, err := e.Info()
		if err != nil {
			return false
		}
		volumes := map[int]bool{}
		addRanges(volumes, rel.Volumes)
		if len(volumes) == 0 {
			addRanges(volumes, rel.Unmarked)
		}
		mangaSized := info.Size()/int64(max(len(volumes), 1)) >= minMangaVolumeBytes
		return mangaSized != novel
	}
	return false
}

// bareBookFile is a series folder's file that numbers itself with bare numbers only (Title 01.cbz).
type bareBookFile struct {
	numbers   []nyaa.NumberRange
	sizeBytes int64
}

// seriesFolderBareVolumes are the volumes a series folder's bare-numbered files hold, read as a
// pack's are (decisions/241) with AniList's volume count as the span: only when every bare number
// fits 1 to the count, and then each volume-sized file counts. A number past the count says they may
// be chapters, and none counts; without a count none does either. Unsure, a volume is downloaded
// again rather than skipped (decisions/265).
func seriesFolderBareVolumes(media anilist.BookMedia, bare []bareBookFile) [][]nyaa.NumberRange {
	if media.Volumes == nil || *media.Volumes <= 0 || len(bare) == 0 {
		return nil
	}
	span := map[int]bool{}
	addRanges(span, []nyaa.NumberRange{{From: 1, To: float64(*media.Volumes)}})
	asFiles := make([]nyaa.BookFile, len(bare))
	for i, f := range bare {
		asFiles[i] = nyaa.BookFile{Unmarked: f.numbers, Ticked: true}
	}
	if !bareNumbersAreVolumes(asFiles, span) {
		return nil
	}
	var out [][]nyaa.NumberRange
	for _, f := range bare {
		whole := map[int]bool{}
		addRanges(whole, f.numbers)
		if volumeSized(media, max(len(whole), 1), f.sizeBytes) {
			out = append(out, f.numbers)
		}
	}
	return out
}

// addSideVolumes adds the side volumes among ranges to set: a single volume 0, or a decimal one
// (v10.5), which AniList's count leaves out (decisions/241).
func addSideVolumes(set map[float64]bool, ranges []nyaa.NumberRange) {
	for _, r := range ranges {
		if r.From == r.To && (r.From == 0 || r.From != math.Trunc(r.From)) {
			set[r.From] = true
		}
	}
}

// addRecordSideVolumes adds the side volumes a book torrent's files hold, read as a pick reads
// them: a file's marked volumes, or its bare numbers when the record's volumes span them all
// (bareNumbersAreVolumes). A chapter pack's 000 or 15.5 is no side volume (decisions/241).
func addRecordSideVolumes(side map[float64]bool, rec files.BookDownload) {
	span := map[int]bool{}
	addRanges(span, rec.Volumes)
	parsed := make([]nyaa.BookFile, len(rec.Files))
	for i, f := range rec.Files {
		rel := nyaa.ParseBookRelease(path.Base(f))
		parsed[i] = nyaa.BookFile{Name: f, Volumes: rel.Volumes, Unmarked: rel.Unmarked, VolumeChapter: rel.VolumeChapter, Ticked: true}
	}
	bareAreVolumes := bareNumbersAreVolumes(parsed, span)
	for _, f := range parsed {
		vols := f.Volumes
		if f.VolumeChapter {
			vols = nil // one chapter of a side volume is not it, as on disk (decisions/226)
		}
		if len(vols) == 0 && bareAreVolumes {
			vols = f.Unmarked
		}
		addSideVolumes(side, vols)
	}
}

// bareNumbersAreVolumes says a picked release's files that number themselves with bare numbers
// only number its volumes: there are some, and each number is within the release's volumes (a
// decimal past the last one, a volume 0 included). Then each such file is skipped or taken by its
// volume, as a marked one is. Otherwise the numbers may be chapters, and those files are taken as
// the release's name says (decisions/241).
func bareNumbersAreVolumes(bookFiles []nyaa.BookFile, releaseVolumes map[int]bool) bool {
	vols := sortedKeys(releaseVolumes)
	if len(vols) == 0 {
		return false
	}
	first, last := float64(vols[0]), float64(vols[len(vols)-1])
	found := false
	for _, f := range bookFiles {
		if !f.Ticked || len(f.Volumes) > 0 || len(f.Unmarked) == 0 {
			continue
		}
		found = true
		for _, r := range f.Unmarked {
			isVolumeZero := r.From == 0 && r.To == 0
			if (r.From < first && !isVolumeZero) || r.To >= last+1 {
				return false
			}
		}
	}
	return found
}

// addRanges adds every whole volume of the ranges to set (a range of more than 1000 is no volume
// range and is left out).
func addRanges(set map[int]bool, ranges []nyaa.NumberRange) {
	for _, r := range ranges {
		if r.To-r.From > 1000 {
			continue
		}
		for v := int(math.Ceil(r.From)); float64(v) <= r.To; v++ {
			set[v] = true
		}
	}
}

// readProgress is the volumes read on the title's lists: the lowest, so no reader misses one.
func readProgress(lists []ReadingSource) int {
	if len(lists) == 0 {
		return 0
	}
	low := lists[0].ProgressVolumes
	for _, l := range lists[1:] {
		low = min(low, l.ProgressVolumes)
	}
	return low
}

// wantedBookVolumes are the volumes a title should have and doesn't: 1 to AniList's count for a
// finished title, else every volume its releases offer; less those owned and, without
// book_read_volumes, those read.
func wantedBookVolumes(configs *files.Config, media anilist.BookMedia, lists []ReadingSource, owned map[int]bool, offered map[int]bool) map[int]bool {
	want := map[int]bool{}
	hasCount := media.Volumes != nil && *media.Volumes > 0
	if hasCount {
		for v := 1; v <= *media.Volumes; v++ {
			want[v] = true
		}
	}
	// A title with no AniList id has Kitsu's count (decisions/294), which can stand for one part of
	// a series: Chainsaw Man's main entry is its first part, finished at 11 volumes, with 20 out.
	// There the count only adds; what the releases offer is wanted too.
	if !hasCount || !aniListBook(media.Id) {
		for v := range offered {
			want[v] = true
		}
	}
	read := 0
	if !configs.BookReadVolumes {
		read = readProgress(lists)
	}
	for v := range want {
		if owned[v] || v <= read {
			delete(want, v)
		}
	}
	return want
}

// volumeFits says whether a bare number is a volume of the title (the caller's half of
// decisions/226, the user's choice of 2026-12-05): within AniList's volume count and volume-sized,
// a manga volume being at least 20 MiB and a light novel's at most 60.
func volumeFits(media anilist.BookMedia, n nyaa.NumberRange, count int, sizeBytes int64) bool {
	if media.Volumes == nil || *media.Volumes == 0 || n.To > float64(*media.Volumes) || n.From < 0 || count == 0 {
		return false
	}
	return volumeSized(media, count, sizeBytes)
}

// volumeSized says whether sizeBytes is the size of count of the title's volumes: a manga volume
// being at least 20 MiB and a light novel's at most 60 (the user's choice of 2026-12-05).
func volumeSized(media anilist.BookMedia, count int, sizeBytes int64) bool {
	per := sizeBytes / int64(count)
	if media.Kind() == anilist.BookKindLightNovel {
		return per <= 60<<20
	}
	return per >= minMangaVolumeBytes
}

// minMangaVolumeBytes is the smallest a manga volume is (the user's choice of 2026-12-05).
const minMangaVolumeBytes = 20 << 20

// candidateVolumes are the volumes a release's name says it holds: its marked volumes, or its bare
// numbers when they fit as volumes. A chapter release holds none (step 3 takes volumes only), one
// that names its volume too.
func candidateVolumes(media anilist.BookMedia, c nyaa.BookCandidate) map[int]bool {
	vols := map[int]bool{}
	if c.Release.VolumeChapter {
		return vols
	}
	addRanges(vols, c.Release.Volumes)
	if len(vols) > 0 || len(c.Release.Unmarked) == 0 {
		return vols
	}
	bare := map[int]bool{}
	addRanges(bare, c.Release.Unmarked)
	for _, n := range c.Release.Unmarked {
		if !volumeFits(media, n, len(bare), c.Size) {
			return map[int]bool{}
		}
	}
	return bare
}

// heldVolumes are the volumes a release's taken files hold; left are its files not taken. A file that
// is one chapter of its volume (VolumeChapter) counts only when the release is that volume cut into
// chapters: more than one file of the volume and none left out, and a name that gives it, or a release
// with no number whose files are all chapters (a series; its last volume may be unfinished, so it
// counts only when the name says the series is complete). A one-shot is its one chapter. Otherwise the
// volume would be recorded as owned and never download (decisions/226).
func heldVolumes(rel nyaa.BookRelease, taken, left []nyaa.BookFile, oneShot bool) []nyaa.NumberRange {
	named := map[int]bool{}
	if !rel.VolumeChapter {
		addRanges(named, rel.Volumes)
	}
	chapterFiles := map[nyaa.NumberRange]int{}
	series, last := len(rel.Volumes)+len(rel.Chapters)+len(rel.Unmarked) == 0, 0.0
	for _, f := range taken {
		switch {
		case f.VolumeChapter:
			chapterFiles[f.Volumes[0]]++
			last = max(last, f.Volumes[0].To)
		case len(f.Volumes) > 0:
			series = false
		}
	}
	for _, f := range left {
		if f.VolumeChapter && f.Ticked {
			delete(chapterFiles, f.Volumes[0])
		}
	}
	holds := func(f nyaa.BookFile) bool {
		if !f.VolumeChapter || oneShot {
			return true
		}
		v := f.Volumes[0]
		return chapterFiles[v] > 1 && (named[int(v.From)] || (series && (rel.Completed || v.To < last)))
	}
	var vols []nyaa.NumberRange
	for _, f := range taken {
		if holds(f) {
			vols = append(vols, f.Volumes...)
		}
	}
	return nyaa.MergeNumberRanges(vols)
}

// onlyChapters says a pick's taken files are chapters and not the volumes its release's name gives:
// each names a chapter of another volume, or a chapter alone while the name has bare numbers only
// (they may be the chapters'), or one file is one chapter (decisions/226).
func onlyChapters(rel nyaa.BookRelease, taken []nyaa.BookFile) bool {
	marked := 0
	for _, f := range taken {
		if f.VolumeChapter {
			marked++
		} else if len(f.Chapters) == 0 || len(f.Volumes) > 0 {
			return false
		}
	}
	one := len(taken) == 1 && len(taken[0].Chapters) == 1 && taken[0].Chapters[0].From == taken[0].Chapters[0].To
	return marked == len(taken) || len(rel.Volumes) == 0 || one
}

// bookKindHint is what a release's name says its kind is, "" when it doesn't: the file list decides.
func bookKindHint(rel nyaa.BookRelease) string {
	for _, f := range rel.Formats {
		switch f {
		case "epub", "pdf", "mobi", "azw3":
			return nyaa.BookFileLightNovel
		case "cbz", "cbr":
			return nyaa.BookFileManga
		}
	}
	if rel.LightNovel {
		return nyaa.BookFileLightNovel
	}
	return ""
}

// bookPick is one release the fixed rule took, with the files to skip.
type bookPick struct {
	cand    nyaa.BookCandidate
	kind    string
	covers  []int
	skip    []string
	files   []nyaa.BookFile
	taken   []string
	volumes []nyaa.NumberRange
	size    int64
	format  string
}

// pickBookReleases is the fixed rule (the books spec, section 6, "rule"): of the releases that pass
// (the title's kind, a wanted volume, seeders, the pack ceiling), the one covering the most wanted
// volumes, then the most bytes per volume; then again for what is still wanted, until nothing covers
// a wanted volume. filesOf reads a release's file list (at most maxBookListReads of them); a file
// holding only volumes not wanted is skipped, but a side volume (0, a decimal) the title doesn't
// have in ownedSide comes along (decisions/241). Pure but for filesOf: the tests drive it.
func pickBookReleases(configs *files.Config, media anilist.BookMedia, cands []nyaa.BookCandidate, want map[int]bool,
	ownedSide map[float64]bool, filesOf func(nyaaID int) ([]nyaa.TorrentFile, error)) []bookPick {
	kind := nyaa.BookFileManga
	if media.Kind() == anilist.BookKindLightNovel {
		kind = nyaa.BookFileLightNovel
	}
	type cand struct {
		c    nyaa.BookCandidate
		vols map[int]bool
		bad  bool
	}
	var pool []*cand
	ceiling := int64(configs.BookPackCeilingGB(kind) * (1 << 30))
	for _, c := range cands {
		if h := bookKindHint(c.Release); h != "" && h != kind {
			continue
		}
		if seeders, _ := strconv.Atoi(c.Seeders); seeders < configs.MinSeeders || (c.Size > 0 && c.Size > ceiling) || c.NyaaID == 0 {
			continue
		}
		if vols := candidateVolumes(media, c); len(vols) > 0 {
			pool = append(pool, &cand{c: c, vols: vols})
		}
	}
	covered := func(c *cand) int {
		n := 0
		for v := range c.vols {
			if want[v] {
				n++
			}
		}
		return n
	}
	haveSide := maps.Clone(ownedSide)
	if haveSide == nil {
		haveSide = map[float64]bool{}
	}
	var picks []bookPick
	reads := 0
	for len(want) > 0 {
		var best *cand
		for _, c := range pool {
			if c.bad || covered(c) == 0 {
				continue
			}
			if best == nil {
				best = c
				continue
			}
			cn, bn := covered(c), covered(best)
			cp, bp := c.c.Size/int64(len(c.vols)), best.c.Size/int64(len(best.vols))
			if cn > bn || (cn == bn && cp > bp) {
				best = c
			}
		}
		if best == nil || reads >= maxBookListReads {
			break
		}
		reads++
		best.bad = true // taken or refused: never twice
		list, err := filesOf(best.c.NyaaID)
		if err != nil {
			continue
		}
		bookFiles, fileKind := nyaa.BookFiles(list, bookFormats(configs))
		if fileKind != kind {
			continue
		}
		p := bookPick{cand: best.c, kind: kind, files: bookFiles}
		bareAreVolumes := bareNumbersAreVolumes(bookFiles, best.vols)
		var vols []nyaa.NumberRange
		var takenFiles []nyaa.BookFile
		for _, f := range bookFiles {
			take := f.Ticked
			fileVols := f.Volumes
			if len(fileVols) == 0 && bareAreVolumes {
				fileVols = f.Unmarked
			}
			if take && len(fileVols) > 0 {
				take = takesBookFile(fileVols, want, haveSide)
				if take && !f.VolumeChapter {
					addSideVolumes(haveSide, fileVols)
				}
			}
			if !take {
				p.skip = append(p.skip, f.Name)
				continue
			}
			p.taken = append(p.taken, f.Name)
			p.size += f.SizeBytes
			takenFiles = append(takenFiles, f)
			if !f.VolumeChapter {
				vols = append(vols, fileVols...)
			}
			if p.format == "" {
				p.format = f.Format
			}
		}
		if len(p.taken) == 0 {
			continue
		}
		oneShot := media.Format == anilist.MediaFormatOneShot
		vols = append(vols, heldVolumes(best.c.Release, takenFiles, nil, oneShot)...)
		if len(vols) == 0 && !oneShot && onlyChapters(best.c.Release, takenFiles) {
			continue // whatever its name says
		}
		p.volumes = nyaa.MergeNumberRanges(vols)
		if len(p.volumes) == 0 {
			// The files don't name their volumes: the release's name says them.
			for v := range best.vols {
				p.volumes = append(p.volumes, nyaa.NumberRange{From: float64(v), To: float64(v)})
			}
			p.volumes = nyaa.MergeNumberRanges(p.volumes)
		}
		for v := range best.vols {
			if want[v] {
				p.covers = append(p.covers, v)
				delete(want, v)
			}
		}
		slices.Sort(p.covers)
		picks = append(picks, p)
	}
	return picks
}

// takesBookFile says a picked release's file is taken: it holds a wanted volume, or a side volume
// the title doesn't have yet (decisions/241).
func takesBookFile(fileVols []nyaa.NumberRange, want map[int]bool, haveSide map[float64]bool) bool {
	whole := map[int]bool{}
	addRanges(whole, fileVols)
	if slices.ContainsFunc(sortedKeys(whole), func(v int) bool { return want[v] }) {
		return true
	}
	side := map[float64]bool{}
	addSideVolumes(side, fileVols)
	for v := range side {
		if !haveSide[v] {
			return true
		}
	}
	return false
}

func sortedKeys(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// bookTitleState is a followed title as the automatic volumes read it.
type bookTitleState struct {
	title files.BookTitle
	media anilist.BookMedia
	lists []ReadingSource
	// twins are the ids the reading lists follow the same title under (joinTwins).
	twins []int
}

// followedBookStates is every followed title with its AniList media: the lists' from the last book
// check, the hand-added ones read by id.
func followedBookStates() []bookTitleState {
	store := bookStore.Load()
	if store == nil {
		return nil
	}
	all, err := store.All()
	if err != nil {
		return nil
	}
	titles, listed := followedBooks(all)
	views, _ := bookViews(titles, listed, anilist.PriorityCritical)
	var out []bookTitleState
	for _, v := range views {
		if v.Media != nil {
			out = append(out, bookTitleState{title: v.BookTitle, media: *v.Media, lists: v.Lists})
		}
	}
	return joinTwins(out)
}

// joinTwins makes one title of one followed without AniList that a reading list has too: the user's own
// follow stands, with the list's names and its reading progress, or both would download its volumes
// (decisions/296).
func joinTwins(states []bookTitleState) []bookTitleState {
	var own, out []bookTitleState
	for _, s := range states {
		if files.IsOwnBookID(s.media.Id) {
			own = append(own, s)
		}
	}
	if len(own) == 0 {
		return states
	}
	for _, s := range states {
		if files.IsOwnBookID(s.media.Id) {
			continue
		}
		twin := newFollowedTitle(s.title, &s.media)
		i := slices.IndexFunc(own, func(o bookTitleState) bool {
			return !s.title.ByHand && o.media.Kind() == s.media.Kind() && shareKey(newFollowedTitle(o.title, nil).keys, twin.keys)
		})
		if i < 0 {
			out = append(out, s)
			continue
		}
		_, names := bookTitles(s.media)
		own[i].media.Synonyms = append(slices.Clone(own[i].media.Synonyms), names...)
		own[i].lists = append(slices.Clone(own[i].lists), s.lists...)
		own[i].twins = append(own[i].twins, s.media.Id)
	}
	return append(own, out...)
}

// bookFileList reads a release's file list (cached once read): the fixed rule's and the daily scan's
// reader, which the tests swap.
var bookFileList = nyaa.TorrentFileList

// applyBookRule picks a title's releases from cands by the fixed rule and adds them (with origin:
// auto, scan or past-scan; not prioritized), unless the title's auto-download is off: then it only
// says what is missing. budget, when set, is the bytes a scan may still take: a pick whose taken
// files don't fit is left out and each add is taken off it (decisions/292). It returns the volumes
// still missing and the releases added.
func applyBookRule(configs *files.Config, backend torrents.TorrentBackend, t bookTitleState, cands []nyaa.BookCandidate, origin string, budget *int64) ([]int, []string, error) {
	kind := nyaa.BookFileManga
	if t.media.Kind() == anilist.BookKindLightNovel {
		kind = nyaa.BookFileLightNovel
	}
	owned, ownedSide := ownedBookVolumes(configs, backend, t.media, kind)
	offered := map[int]bool{}
	for _, c := range cands {
		for v := range candidateVolumes(t.media, c) {
			offered[v] = true
		}
	}
	want := wantedBookVolumes(configs, t.media, t.lists, owned, offered)
	if !t.title.AutoDownloads() || len(configs.BookRootsFor(kind)) == 0 {
		return sortedKeys(want), nil, nil
	}
	var added []string
	var failed error
	picks := pickBookReleases(configs, t.media, cands, want, ownedSide, bookFileList)
	for _, p := range picks {
		if budget != nil && p.size > *budget {
			for _, v := range p.covers {
				want[v] = true
			}
			continue
		}
		rec := files.BookDownload{MediaID: t.media.Id, Name: t.media.Name(), Kind: p.kind, Release: p.cand.Name, NyaaID: p.cand.NyaaID,
			Files: p.taken, Volumes: p.volumes, Format: p.format, SizeBytes: p.size, Origin: origin, AddedAt: time.Now().UTC()}
		err := addBook(configs, backend, rec, p.cand.Magnet, p.skip, t.title.Root)
		switch {
		case err == nil:
			added = append(added, p.cand.Name)
			if budget != nil {
				*budget -= p.size
			}
		case errors.Is(err, ErrBookTaken):
		case errors.Is(err, ErrInsufficientDiskSpace), errors.Is(err, ErrNoBooksFolder):
			// The rest wouldn't fit either: the volumes stay missing.
			for _, v := range p.covers {
				want[v] = true
			}
			return sortedKeys(want), added, err
		default:
			logger.Logger.Warn().Err(err).Str("title", t.media.Name()).Str("release", p.cand.Name).Msg("Books: failed to add a release")
			for _, v := range p.covers {
				want[v] = true
			}
			failed = err
		}
	}
	return sortedKeys(want), added, failed
}

// searchOneBook is a title's online search and the fixed rule over what it found.
func searchOneBook(configs *files.Config, backend torrents.TorrentBackend, t bookTitleState) ([]int, []string, error) {
	queries, names := bookTitles(t.media)
	cands, err := nyaa.SearchBookReleases(queries, names)
	if err != nil {
		return nil, nil, err
	}
	missing, added, err := applyBookRule(configs, backend, t, numberFollowed(configs, t.media, cands), files.BookOriginAuto, nil)
	lastBookSearches.Store(t.media.Id, bookSearchResult{At: time.Now(), Missing: missing, Added: added, Err: errText(err)})
	return missing, added, err
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// matchSweptBooks is the offline half: every followed title against the daily sweep's English
// Literature rows (book_sweep_literature), with no request but the file lists of what it picks and
// of the releases whose names give no volume (numberFollowed).
func matchSweptBooks(configs *files.Config, backend torrents.TorrentBackend, titles []bookTitleState, now time.Time) {
	s := sweepStore.Load()
	if s == nil || !configs.BookSweepLiterature {
		return
	}
	rows, _, err := s.Recent(now.Add(-sweepRematchWindow))
	if err != nil {
		return
	}
	var lit []nyaa.Row
	for _, r := range rows {
		if r.Category == nyaa.LiteratureEnglish {
			lit = append(lit, r)
		}
	}
	if len(lit) == 0 {
		return
	}
	// Each row's name is read once per check, then matched against every title.
	parsed := nyaa.ParseBookRows(lit)
	for _, t := range titles {
		_, names := bookTitles(t.media)
		cands := nyaa.MatchBookCandidates(parsed, names)
		if len(cands) == 0 {
			continue
		}
		if t.title.AutoDownloads() {
			cands = numberFollowed(configs, t.media, cands)
		}
		if _, added, err := applyBookRule(configs, backend, t, cands, files.BookOriginAuto, nil); len(added) > 0 || err != nil {
			logger.Logger.Info().Str("title", t.media.Name()).Int("count", len(added)).Err(err).Msg("Books: matched the daily sweep's Literature uploads")
		}
	}
}

// observeBooks keeps one search-queue entry per followed title with auto-download on, and drops the
// entries of titles no longer followed. A new title's entry is due at once; a finished title that
// has every volume needs no search and has none. titles are those AniList could be read for: a
// followed title missing from them keeps its entry as it is, and a title that seems unfollowed loses
// its entry only once every reading list was read (decisions/239).
func observeBooks(configs *files.Config, backend torrents.TorrentBackend, titles []bookTitleState, now time.Time) {
	s := searchQueueStore.Load()
	if s == nil {
		return
	}
	followed, err := FollowedBookIDs()
	if err != nil {
		return
	}
	surelyGone := func(id int) bool { return !followed[id] && listsReadInFull() }
	known := map[int]bool{}
	wantEntry := map[int]bookTitleState{}
	for _, t := range titles {
		known[t.media.Id] = true
		for _, id := range t.twins {
			known[id] = true // searched as this title
		}
		if !t.title.AutoDownloads() {
			continue
		}
		// Only AniList's count says a title is whole: Kitsu's can be one part's (decisions/294).
		if aniListBook(t.media.Id) && t.media.Volumes != nil && *t.media.Volumes > 0 {
			kind := nyaa.BookFileManga
			if t.media.Kind() == anilist.BookKindLightNovel {
				kind = nyaa.BookFileLightNovel
			}
			owned, _ := ownedBookVolumes(configs, backend, t.media, kind)
			if len(wantedBookVolumes(configs, t.media, t.lists, owned, nil)) == 0 {
				continue
			}
		}
		wantEntry[t.media.Id] = t
	}
	if _, err := s.Update(func(st *files.SearchQueueState) {
		have := map[int]bool{}
		st.Entries = slices.DeleteFunc(st.Entries, func(e files.SearchQueueEntry) bool {
			if e.Reason != files.SearchReasonBook {
				return false
			}
			have[e.MediaID] = true
			if _, keep := wantEntry[e.MediaID]; keep {
				return false
			}
			return known[e.MediaID] || surelyGone(e.MediaID)
		})
		for id, t := range wantEntry {
			if !have[id] {
				st.Entries = append(st.Entries, files.SearchQueueEntry{MediaID: id, Name: t.media.Name(), JoinedAt: now, Reason: files.SearchReasonBook})
			}
		}
	}); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to save the search queue's book entries")
		return
	}
	WakeSearchQueue()
}

// bookStateOf is a followed title's state for a queued search; false when it isn't followed now.
func bookStateOf(mediaID int) (bookTitleState, bool) {
	for _, t := range followedBookStates() {
		if t.media.Id == mediaID || slices.Contains(t.twins, mediaID) {
			return t, true
		}
	}
	return bookTitleState{}, false
}

// runQueuedBookSearch runs a book entry's search under verificationMu, as runQueuedSearch does for
// anime, then reschedules the entry: bookSearchEvery later, or a shorter wait after an error.
// shared says which budget pays: the shared queue's, or the books worker's own.
func runQueuedBookSearch(ctx context.Context, p StartLoopPayload, configs *files.Config, entry files.SearchQueueEntry, shared bool) {
	t, ok := bookStateOf(entry.MediaID)
	if !ok {
		if followed, err := FollowedBookIDs(); err == nil && !followed[entry.MediaID] && listsReadInFull() {
			dropBookEntry(entry.MediaID)
			return
		}
		// Followed, but AniList can't be read for it now, or the lists weren't read yet: its
		// schedule stays, and it waits as a search that couldn't run, charged nothing (decisions/239).
		delayBookEntry(entry.MediaID, time.Now().Add(queueErrorWait))
		return
	}
	unlock, ok := holdCheckLock(ctx)
	if !ok {
		return
	}
	defer unlock()
	// Both workers can pick the same due entry: the one that waited for the lock finds it run and
	// moved a week on, and searches nothing (decisions/232).
	if !bookEntryDue(entry.MediaID, time.Now()) {
		return
	}
	// qBittorrent down stops the search before any Nyaa request: it costs no budget and the entry
	// waits queueErrorWait, as an anime entry's (decisions/191).
	ran := true
	var err error
	if p.Backend == nil {
		ran, err = false, fmt.Errorf("%w: not initialized", errCauseTorrent)
	} else if _, ensureErr := p.Backend.Ensure(configs.CompletedAnimePath); ensureErr != nil {
		ran, err = false, ensureErr
	}
	if ran {
		logger.Logger.Info().Str("title", entry.Name).Bool("shared", shared).Msg("Search queue: searching Nyaa's Literature for a book title")
		_, _, err = searchOneBook(configs, p.Backend, t)
	}
	if err != nil && !errors.Is(err, ErrInsufficientDiskSpace) {
		logger.Logger.Warn().Err(err).Str("title", entry.Name).Msg("Search queue: the book search failed; it waits")
	}
	s := searchQueueStore.Load()
	if s == nil {
		return
	}
	done := time.Now()
	if _, saveErr := s.Update(func(st *files.SearchQueueState) {
		switch {
		case !ran:
		case shared:
			spendSearchSlot(st, configs, done)
		default:
			day := files.PeriodStart(files.SearchPeriodDay, done)
			if !st.BookDay.Equal(day) {
				st.BookDay, st.BookUsed = day, 0
			}
			st.BookUsed++
			st.BookLastSearchAt = done
		}
		for i := range st.Entries {
			if st.Entries[i].MediaID == entry.MediaID && st.Entries[i].Reason == files.SearchReasonBook {
				st.Entries[i].LastSearchAt = done
				st.Entries[i].RetryAt = done.Add(bookSearchEvery)
				if err != nil && !errors.Is(err, ErrInsufficientDiskSpace) {
					st.Entries[i].RetryAt = done.Add(queueErrorWait)
				}
			}
		}
	}); saveErr != nil {
		logger.Logger.Warn().Err(saveErr).Msg("Failed to save the search queue")
	}
}

// bookEntryDue says a title's book entry is still in the search queue and due now.
func bookEntryDue(mediaID int, now time.Time) bool {
	s := searchQueueStore.Load()
	if s == nil {
		return false
	}
	st, err := s.Load()
	if err != nil {
		return false
	}
	for _, e := range st.Entries {
		if e.MediaID == mediaID && e.Reason == files.SearchReasonBook {
			return !e.RetryAt.After(now)
		}
	}
	return false
}

// delayBookEntry moves a title's book entry to at, nothing else changed.
func delayBookEntry(mediaID int, at time.Time) {
	s := searchQueueStore.Load()
	if s == nil {
		return
	}
	if _, err := s.Update(func(st *files.SearchQueueState) {
		for i := range st.Entries {
			if st.Entries[i].MediaID == mediaID && st.Entries[i].Reason == files.SearchReasonBook {
				st.Entries[i].RetryAt = at
			}
		}
	}); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to save the search queue")
	}
}

// dropBookEntry takes a title's book entry out of the search queue.
func dropBookEntry(mediaID int) {
	s := searchQueueStore.Load()
	if s == nil {
		return
	}
	if _, err := s.Update(func(st *files.SearchQueueState) {
		st.Entries = slices.DeleteFunc(st.Entries, func(e files.SearchQueueEntry) bool {
			return e.MediaID == mediaID && e.Reason == files.SearchReasonBook
		})
	}); err != nil {
		logger.Logger.Warn().Err(err).Msg("Failed to save the search queue")
	}
}

// dueBookEntry is the book entry the books worker runs next: the oldest due one of a followed
// title, as dueEntry picks them for the shared worker.
func dueBookEntry(st files.SearchQueueState, followed map[int]bool, now time.Time) (*files.SearchQueueEntry, time.Time) {
	var best *files.SearchQueueEntry
	var soonest time.Time
	for i := range st.Entries {
		e := st.Entries[i]
		if e.Reason != files.SearchReasonBook || !followed[e.MediaID] {
			continue
		}
		if e.RetryAt.After(now) {
			if soonest.IsZero() || e.RetryAt.Before(soonest) {
				soonest = e.RetryAt
			}
			continue
		}
		if best == nil || e.JoinedAt.Before(best.JoinedAt) {
			best = &e
		}
	}
	return best, soonest
}

// runBookSearchWorker is the books worker: book_search_budget searches a day, spread evenly, from
// the book entries of the search queue (decisions/232). With the budget 0 or books off it idles.
func runBookSearchWorker(ctx context.Context, p StartLoopPayload) {
	for {
		wait := bookSearchStep(ctx, p, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func bookSearchStep(ctx context.Context, p StartLoopPayload, now time.Time) time.Duration {
	const idle = 10 * time.Minute
	s := searchQueueStore.Load()
	if s == nil {
		return time.Hour
	}
	configs, err := p.FileManager.LoadConfigs()
	if err != nil || !configs.BooksEnabled || configs.BookSearchBudget <= 0 {
		return idle
	}
	st, err := s.Load()
	if err != nil {
		return idle
	}
	day := files.PeriodStart(files.SearchPeriodDay, now)
	used := st.BookUsed
	if !st.BookDay.Equal(day) {
		used = 0
	}
	if used >= configs.BookSearchBudget {
		return min(day.Add(24*time.Hour).Sub(now), time.Hour)
	}
	spacing := 24 * time.Hour / time.Duration(configs.BookSearchBudget)
	if next := st.BookLastSearchAt.Add(spacing); next.After(now) {
		return min(next.Sub(now), time.Hour)
	}
	followed, _ := FollowedBookIDs()
	entry, soonest := dueBookEntry(st, followed, now)
	if entry == nil {
		if !soonest.IsZero() {
			return min(max(soonest.Sub(now), time.Second), time.Hour)
		}
		return idle
	}
	runQueuedBookSearch(ctx, p, configs, *entry, false)
	return time.Second
}

// leftBookTitles acts on the titles that left the reading lists since the last book check
// (book_left_list): keep does nothing (they stop being followed, their files stay), follow marks
// them by hand, delete removes their book torrents and files. Only titles seen leaving while the app
// runs: a title that left while it was off stays kept (decisions/232). Only titles that left a list
// the app still reads: one the settings stopped reading stays kept too (decisions/238).
func leftBookTitles(configs *files.Config, backend torrents.TorrentBackend, prev, cur map[int]listedBook) {
	store := bookStore.Load()
	if store == nil || configs.BookLeftList == files.BookLeftKeep || configs.BookLeftList == "" {
		return
	}
	all, err := store.All()
	if err != nil {
		return
	}
	for id, lb := range prev {
		if _, still := cur[id]; still || all[id].ByHand || !leftAStillReadList(configs, lb) {
			continue
		}
		if _, own := ownFollowOf(all, lb.Media); own {
			continue // followed by the user too, without AniList: nothing left it (decisions/296)
		}
		switch configs.BookLeftList {
		case files.BookLeftFollow:
			if _, err := store.Update(func(all map[int]files.BookTitle) error {
				t := all[id]
				t.MediaID, t.Name, t.Kind, t.ByHand = id, lb.Media.Name(), lb.Media.Kind(), true
				if t.AddedAt.IsZero() {
					t.AddedAt = time.Now().UTC()
				}
				all[id] = t
				return nil
			}); err == nil {
				logger.Logger.Info().Str("title", lb.Media.Name()).Msg("Books: a title left the reading lists; still followed (book_left_list follow)")
			}
		case files.BookLeftDelete:
			// Keep forever (auto_delete_downloads off) deletes nothing on its own (decisions/137).
			if configs.AutoDeleteDownloads {
				removeBookTitleTorrents(backend, id, lb.Media.Name())
			}
		}
	}
}

// leftAStillReadList says the title was, at the last book check, on a list the app still reads the
// same way: an account still in anilist_usernames or mal_usernames, in a status still in
// book_statuses. Gone from such a list, the user took it off. Gone only from lists the settings
// stopped reading (a status or a username removed), it left nothing (decisions/238).
func leftAStillReadList(configs *files.Config, lb listedBook) bool {
	accounts := map[string]bool{}
	for _, u := range configs.AnilistUsernames {
		accounts["anilist:"+u] = true
	}
	for _, u := range configs.MALUsernames {
		accounts["mal:"+u] = true
	}
	for _, src := range lb.Lists {
		if accounts[src.Account] && slices.Contains(configs.BookStatuses, src.Status) {
			return true
		}
	}
	return false
}

// removeBookTitleTorrents removes a title's book torrents and their files, and forgets their
// records: through the torrent while it is in qBittorrent, through its placement once released.
// A Kept placement (removed by hand with keep_data) keeps its files (decisions/137).
func removeBookTitleTorrents(backend torrents.TorrentBackend, mediaID int, name string) {
	all, ok := loadBookDownloads()
	if !ok || backend == nil {
		return
	}
	for h, rec := range all {
		// A release picked by hand is the user's: no automatic path removes it (decisions/121).
		if rec.MediaID != mediaID || rec.Origin == files.BookOriginHand {
			continue
		}
		var err error
		if _, in := backend.Get(h); in {
			err = backend.Remove(h, false)
		} else if p, ok := backend.Placement(h); ok && !p.Kept {
			// Released: its files and placement go, as a released OP/ED torrent's (removeOPEDTorrent).
			if err = torrents.RemovePlacedFiles(p); err == nil {
				err = backend.ForgetPlacement(h)
			}
		}
		if err != nil {
			logger.Logger.Warn().Err(err).Str("hash", h).Msg("Books: failed to remove a book torrent of a title that left the lists")
			continue
		}
		dropBookDownload(h, "left the reading lists")
	}
	logger.Logger.Info().Str("title", name).Msg("Books: a title left the reading lists; its book torrents removed (book_left_list delete)")
}

// GetBookNow is a title's search now, outside the queue and its budgets: POST /books/{id}/get-now.
func GetBookNow(ctx context.Context, configs *files.Config, backend torrents.TorrentBackend, mediaID int) (BookNowResult, error) {
	if !handDownloadsAllowed(configs) {
		return BookNowResult{}, ErrBooksOff
	}
	t, ok := bookStateOf(mediaID)
	if !ok {
		return BookNowResult{}, ErrBookNotFollowed
	}
	// No books folder, or none that takes this title's kind: refused with why (decisions/295).
	if len(configs.BookRootsFor(t.media.Kind())) == 0 {
		return BookNowResult{}, noBooksFolderFor(configs, t.media.Kind())
	}
	// Waits for a running check or queued search, as long as the request lives.
	unlock, ok := holdCheckLock(ctx)
	if !ok {
		return BookNowResult{}, ctx.Err()
	}
	defer unlock()
	missing, added, err := searchOneBook(configs, backend, t)
	if err != nil && !errors.Is(err, ErrInsufficientDiskSpace) {
		return BookNowResult{}, err
	}
	return BookNowResult{Added: added, Missing: missing, Error: errText(err)}, nil
}

// BookNowResult is what a search now added and what it left missing.
type BookNowResult struct {
	Added   []string `json:"added"`
	Missing []int    `json:"missing"`
	// Error says why it stopped early: no room on the books folders.
	Error string `json:"error,omitempty"`
}
