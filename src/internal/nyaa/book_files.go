package nyaa

import (
	"path"
	"slices"
	"strings"
)

// The kinds a book release's file can be (the books spec, section 2).
const (
	BookFileManga      = "manga"
	BookFileLightNovel = "light_novel"
	BookFileAudiobook  = "audiobook"
	BookFileVideo      = "video"
	BookFileOther      = "other"
)

// bookFileKinds maps a file's extension to its kind and format: the spec's table, measured on 200
// releases (2026-12-04). A .zip of images is a manga volume; one holding anything else is read as
// manga too, the release's other files and its size telling the rest.
var bookFileKinds = map[string]string{
	"cbz": BookFileManga, "cbr": BookFileManga, "cb7": BookFileManga, "zip": BookFileManga,
	"epub": BookFileLightNovel, "pdf": BookFileLightNovel, "mobi": BookFileLightNovel, "azw3": BookFileLightNovel,
	"m4b": BookFileAudiobook, "mp3": BookFileAudiobook, "m4a": BookFileAudiobook, "flac": BookFileAudiobook,
	"opus": BookFileAudiobook, "ogg": BookFileAudiobook,
}

// DefaultBookFormats are the formats wanted per kind, preferred first (the books spec, section 2):
// manga CBZ/CBR; light novels EPUB, then PDF, then MOBI/AZW3 only when nothing else exists.
var DefaultBookFormats = map[string][]string{
	BookFileManga:      {"cbz", "cbr", "cb7", "zip"},
	BookFileLightNovel: {"epub", "pdf", "mobi", "azw3"},
}

// BookFile is one file of a book release, as the picker and the download read it.
type BookFile struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	Kind      string `json:"kind"`
	Format    string `json:"format,omitempty"`
	// Volumes, Chapters and Unmarked are what the file's name says (ParseBookRelease, decisions/226).
	Volumes  []NumberRange `json:"volumes,omitempty"`
	Chapters []NumberRange `json:"chapters,omitempty"`
	Unmarked []NumberRange `json:"unmarked,omitempty"`
	// VolumeChapter says the file is one chapter of the volume it names, not the volume.
	VolumeChapter bool `json:"volume_chapter,omitempty"`
	// Ticked is what the download takes by default: a file of the release's kind in a wanted format,
	// one format per volume (the most preferred the release has).
	Ticked bool `json:"ticked"`
}

// BookFileKind is a file's kind by its extension, and its format when it is a book's.
func BookFileKind(name string) (kind, format string) {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	switch {
	case IsVideoFile(name):
		return BookFileVideo, ""
	case bookFileKinds[ext] != "":
		return bookFileKinds[ext], ext
	}
	return BookFileOther, ""
}

// BookFiles reads a release's file list: each file's kind and format from its extension, its
// volumes from its name, and which files a download takes by default under formats (kind → wanted
// formats, preferred first; a kind it doesn't list takes DefaultBookFormats'). kind is the release's:
// the kind most of its book bytes are.
func BookFiles(list []TorrentFile, formats map[string][]string) (files []BookFile, kind string) {
	bytes := map[string]int64{}
	for _, f := range list {
		bf := BookFile{Name: f.Name, SizeBytes: f.SizeBytes}
		bf.Kind, bf.Format = BookFileKind(f.Name)
		rel := ParseBookRelease(path.Base(f.Name))
		bf.Volumes, bf.Chapters, bf.Unmarked, bf.VolumeChapter = rel.Volumes, rel.Chapters, rel.Unmarked, rel.VolumeChapter
		bytes[bf.Kind] += f.SizeBytes
		files = append(files, bf)
	}
	for _, k := range []string{BookFileVideo, BookFileAudiobook, BookFileManga, BookFileLightNovel} {
		if bytes[k] > bytes[kind] {
			kind = k
		}
	}
	wanted := wantedBookFormats(formats, kind)
	// One format per book: files that differ only by extension are the same volume in two formats.
	best := map[string]int{}
	for _, f := range files {
		if f.Kind != kind {
			continue
		}
		rank := slices.Index(wanted, f.Format)
		if rank < 0 {
			continue
		}
		b := bookKey(f)
		if r, ok := best[b]; !ok || rank < r {
			best[b] = rank
		}
	}
	for i, f := range files {
		r, ok := best[bookKey(f)]
		files[i].Ticked = f.Kind == kind && ok && slices.Index(wanted, f.Format) == r
	}
	return files, kind
}

// wantedBookFormats is kind's wanted formats, lowercased as the extensions are read: formats' own
// list, else DefaultBookFormats'. A config that lists one kind leaves the other its defaults.
func wantedBookFormats(formats map[string][]string, kind string) []string {
	list := formats[kind]
	if len(list) == 0 {
		list = DefaultBookFormats[kind]
	}
	out := make([]string, len(list))
	for i, f := range list {
		out[i] = strings.ToLower(strings.TrimSpace(f))
	}
	return out
}

// bookKey is the book a file is, whatever its format: its name without the extension. A name that
// numbers its book is read without its folder, as a pack may keep each format in a folder of its
// own (EPUB/v01.epub, PDF/v01.pdf). One that doesn't keeps it: the folder is then what tells the
// books apart (Vol 1/Title.epub, Vol 2/Title.pdf).
func bookKey(f BookFile) string {
	name := f.Name
	if len(f.Volumes)+len(f.Chapters)+len(f.Unmarked) > 0 {
		name = path.Base(name)
	}
	return strings.ToLower(strings.TrimSuffix(name, path.Ext(name)))
}
