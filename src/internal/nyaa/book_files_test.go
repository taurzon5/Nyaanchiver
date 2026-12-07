package nyaa

import "testing"

// A light novel pack in EPUB and AZW3: the EPUB of each volume is ticked, the AZW3 and the covers are
// not, and each file says its volume. Measured shape: the German Ascendance of a Bookworm pack.
func TestBookFiles_OneFormatPerVolume(t *testing.T) {
	files, kind := BookFiles([]TorrentFile{
		{Name: "Bookworm/Bookworm Band 1.azw3", SizeBytes: 3 << 20},
		{Name: "Bookworm/Bookworm Band 1.epub", SizeBytes: 4 << 20},
		{Name: "Bookworm/Bookworm Band 1.jpg", SizeBytes: 1 << 20},
		{Name: "Bookworm/Bookworm Band 2.epub", SizeBytes: 4 << 20},
		{Name: "Bookworm/metadata.opf", SizeBytes: 1 << 10},
	}, nil)
	if kind != BookFileLightNovel {
		t.Fatalf("kind = %s", kind)
	}
	want := map[string]bool{"Bookworm/Bookworm Band 1.epub": true, "Bookworm/Bookworm Band 2.epub": true}
	for _, f := range files {
		if f.Ticked != want[f.Name] {
			t.Errorf("%s ticked = %v", f.Name, f.Ticked)
		}
	}
	if v := files[1].Volumes; len(v) != 1 || v[0].From != 1 {
		t.Errorf("volumes of %s = %v", files[1].Name, v)
	}
}

// Audio outweighs the cover images (measured on 18 audiobooks); a video file marks a release filed
// in Literature by mistake.
func TestBookFiles_Kind(t *testing.T) {
	if _, kind := BookFiles([]TorrentFile{{Name: "v01.m4b", SizeBytes: 300 << 20}, {Name: "cover.jpg", SizeBytes: 1 << 20}}, nil); kind != BookFileAudiobook {
		t.Errorf("audiobook = %s", kind)
	}
	if _, kind := BookFiles([]TorrentFile{{Name: "Show - 01.mkv", SizeBytes: 1 << 30}, {Name: "cover.jpg", SizeBytes: 1 << 20}}, nil); kind != BookFileVideo {
		t.Errorf("video = %s", kind)
	}
	files, kind := BookFiles([]TorrentFile{{Name: "Title v01 (Digital) (Group).cbz", SizeBytes: 150 << 20}}, nil)
	if kind != BookFileManga || !files[0].Ticked || files[0].Volumes[0].From != 1 {
		t.Errorf("manga = %s %+v", kind, files)
	}
}

// A pack that keeps each format in a folder of its own holds every volume twice: only the preferred
// format is ticked, or both copies land in one series folder.
func TestBookFiles_OneFormatPerVolumeAcrossFolders(t *testing.T) {
	files, _ := BookFiles([]TorrentFile{
		{Name: "Title/EPUB/Title v01.epub", SizeBytes: 4 << 20},
		{Name: "Title/PDF/Title v01.pdf", SizeBytes: 9 << 20},
		{Name: "Title/EPUB/Title v02.epub", SizeBytes: 4 << 20},
		{Name: "Title/PDF/Title v02.pdf", SizeBytes: 9 << 20},
	}, nil)
	for _, f := range files {
		if want := f.Format == "epub"; f.Ticked != want {
			t.Errorf("%s ticked = %v, want %v", f.Name, f.Ticked, want)
		}
	}
	// A name with no number: its folder is the volume, and volume 2 only has a PDF.
	files, _ = BookFiles([]TorrentFile{
		{Name: "Vol 1/Title.epub", SizeBytes: 4 << 20},
		{Name: "Vol 1/Title.pdf", SizeBytes: 9 << 20},
		{Name: "Vol 2/Title.pdf", SizeBytes: 9 << 20},
	}, nil)
	for _, f := range files {
		if want := f.Name != "Vol 1/Title.pdf"; f.Ticked != want {
			t.Errorf("%s ticked = %v, want %v", f.Name, f.Ticked, want)
		}
	}
}

// book_formats that lists one kind leaves the other its defaults, and its formats match whatever
// their case.
func TestBookFiles_FormatsKeepTheOtherKindsDefaults(t *testing.T) {
	formats := map[string][]string{BookFileLightNovel: {"PDF", "EPUB"}}
	manga, kind := BookFiles([]TorrentFile{{Name: "Title v01 (Digital).cbz", SizeBytes: 150 << 20}}, formats)
	if kind != BookFileManga || !manga[0].Ticked {
		t.Errorf("manga with only light_novel formats set: kind %s, %+v", kind, manga)
	}
	novel, _ := BookFiles([]TorrentFile{
		{Name: "Title v01.epub", SizeBytes: 4 << 20},
		{Name: "Title v01.pdf", SizeBytes: 4 << 20},
	}, formats)
	for _, f := range novel {
		if want := f.Format == "pdf"; f.Ticked != want {
			t.Errorf("%s ticked = %v, want %v (PDF listed first, in capitals)", f.Name, f.Ticked, want)
		}
	}
}
