package torrents

import "testing"

// An OP/ED torrent's files land flat in <series>/Extras, and every file the daemon didn't choose
// is skipped (decisions/211).
func TestPlanFiles_ExtrasGoToTheExtrasFolder(t *testing.T) {
	req := PlacementRequest{Hash: testHash, SeriesDir: "Frieren", Kind: PlacementExtras,
		Skip: []string{"[Grp] Frieren BD/Frieren - 01.mkv"}}
	files := plan(t, req, "[Grp] Frieren BD/Frieren - 01.mkv", "[Grp] Frieren BD/Extras/NCOP1.mkv", "[Grp] Frieren BD/Extras/NCED1.mkv")
	want := []PlacedFile{
		{Torrent: "[Grp] Frieren BD/Frieren - 01.mkv", Path: "Frieren/Extras/Frieren - 01.mkv", Skipped: true},
		{Torrent: "[Grp] Frieren BD/Extras/NCOP1.mkv", Path: "Frieren/Extras/NCOP1.mkv"},
		{Torrent: "[Grp] Frieren BD/Extras/NCED1.mkv", Path: "Frieren/Extras/NCED1.mkv"},
	}
	for i := range want {
		if files[i] != want[i] {
			t.Fatalf("file %d: got %+v, want %+v", i, files[i], want[i])
		}
	}
}

func TestPlacementStore_AcceptsTheExtrasKind(t *testing.T) {
	s := newPlacementStore("")
	if _, err := s.register(PlacementRequest{Hash: testHash, SeriesDir: "Frieren", Kind: PlacementExtras}); err != nil {
		t.Fatalf("register: %v", err)
	}
}
