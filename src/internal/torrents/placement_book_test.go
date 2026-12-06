package torrents

import "testing"

// A book torrent's files land flat in <Manga|Light Novels>/<series>: Komga reads every subfolder as
// a series of its own (decisions/231). Skipped files keep their planned path, marked.
func TestPlanFiles_BooksGoFlatIntoTheSeriesFolder(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "Manga/One Piece", Kind: PlacementBook,
		Skip: []string{"One Piece v01-02/cover.jpg"}}
	files := plan(t, req, "One Piece v01-02/Vol 1/One Piece v01.cbz", "One Piece v01-02/One Piece v02.cbz", "One Piece v01-02/cover.jpg")
	want := []PlacedFile{
		{Torrent: "One Piece v01-02/Vol 1/One Piece v01.cbz", Path: "Manga/One Piece/One Piece v01.cbz"},
		{Torrent: "One Piece v01-02/One Piece v02.cbz", Path: "Manga/One Piece/One Piece v02.cbz"},
		{Torrent: "One Piece v01-02/cover.jpg", Path: "Manga/One Piece/cover.jpg", Skipped: true},
	}
	for i := range want {
		if files[i] != want[i] {
			t.Fatalf("file %d: got %+v, want %+v", i, files[i], want[i])
		}
	}
	if _, err := newPlacementStore("").register(req); err != nil {
		t.Fatalf("register: %v", err)
	}
}
