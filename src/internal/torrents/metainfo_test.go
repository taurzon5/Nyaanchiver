package torrents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testTorrent struct {
	Data []byte
	Hash string
}

func buildTestTorrent(name string, pieceLength int, files [][2]string) testTorrent {
	entries := make([]MetafileEntry, len(files))
	for i, f := range files {
		entries[i] = MetafileEntry{Path: f[0], Data: []byte(f[1])}
	}
	data := MakeMetafile(name, pieceLength, entries)
	m, err := ParseMetainfo(data)
	if err != nil {
		// The unsafe-path test builds a torrent ParseMetainfo refuses: hash it by hand.
		return testTorrent{Data: data, Hash: metafileInfoHash(data)}
	}
	return testTorrent{Data: data, Hash: m.InfoHash}
}

func TestParseMetainfoMultiFile(t *testing.T) {
	tt := buildTestTorrent("Pack", 4, [][2]string{{"E01.mkv", "abcdefghij"}, {"Sub/E02.mkv", "klmnop"}})
	m, err := ParseMetainfo(tt.Data)
	if err != nil {
		t.Fatal(err)
	}
	if m.InfoHash != tt.Hash {
		t.Errorf("info hash %s, want %s", m.InfoHash, tt.Hash)
	}
	if m.Name != "Pack" || m.PieceLength != 4 || len(m.Pieces) != 4 {
		t.Errorf("got %+v", m)
	}
	want := []MetaFile{{Path: "Pack/E01.mkv", Length: 10}, {Path: "Pack/Sub/E02.mkv", Length: 6, Offset: 10}}
	if fmt.Sprint(m.Files) != fmt.Sprint(want) {
		t.Errorf("files %+v, want %+v", m.Files, want)
	}
	// Pieces 0..3 cover bytes 0-3, 4-7, 8-11, 12-15. E01 (0-9) holds 0 and 1 whole; E02 (10-15)
	// holds piece 3 (12-15, the last), not piece 2 which straddles both.
	if got := fmt.Sprint(m.PiecesInside(m.Files[0])); got != "[0 1]" {
		t.Errorf("pieces inside E01 = %s", got)
	}
	if got := fmt.Sprint(m.PiecesInside(m.Files[1])); got != "[3]" {
		t.Errorf("pieces inside E02 = %s", got)
	}
}

func TestParseMetainfoSingleFile(t *testing.T) {
	tt := buildTestTorrent("Show - 01.mkv", 4, [][2]string{{"Show - 01.mkv", "0123456789"}})
	m, err := ParseMetainfo(tt.Data)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Files) != 1 || m.Files[0].Path != "Show - 01.mkv" || m.Files[0].Length != 10 {
		t.Fatalf("files %+v", m.Files)
	}
	// The short last piece ends where the file ends: it counts.
	if got := fmt.Sprint(m.PiecesInside(m.Files[0])); got != "[0 1 2]" {
		t.Errorf("pieces inside = %s", got)
	}
}

func TestParseMetainfoRefusesUnsafePaths(t *testing.T) {
	tt := buildTestTorrent("Pack", 4, [][2]string{{"../evil.mkv", "abcd"}, {"ok.mkv", "efgh"}})
	if _, err := ParseMetainfo(tt.Data); err == nil {
		t.Fatal("a path segment \"..\" must be refused")
	}
	for _, bad := range []string{"", "x", "d4:infoi1ee", "l" + strings.Repeat("l", 100)} {
		if _, err := ParseMetainfo([]byte(bad)); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestVerifySample(t *testing.T) {
	dir := t.TempDir()
	tt := buildTestTorrent("Pack", 4, [][2]string{{"E01.mkv", "abcdefghij"}, {"E02.mkv", "klmnop"}})
	m, err := ParseMetainfo(tt.Data)
	if err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(dir, "renamed.mkv")
	if err := os.WriteFile(good, []byte("abcdefghij"), 0o644); err != nil {
		t.Fatal(err)
	}
	checked, ok, err := m.VerifySample(m.Files[0], good, 3)
	if err != nil || !ok || checked != 2 {
		t.Errorf("good file: checked=%d ok=%v err=%v", checked, ok, err)
	}
	// Same size, other bytes: a different release of the same length.
	other := filepath.Join(dir, "other.mkv")
	if err := os.WriteFile(other, []byte("abcdXfghij"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := m.VerifySample(m.Files[0], other, 3); ok {
		t.Error("a file with other bytes verified")
	}
	// The second file's only whole piece is the torrent's last one.
	second := filepath.Join(dir, "two.mkv")
	if err := os.WriteFile(second, []byte("klmnop"), 0o644); err != nil {
		t.Fatal(err)
	}
	if checked, ok, err := m.VerifySample(m.Files[1], second, 3); err != nil || !ok || checked != 1 {
		t.Errorf("second file: checked=%d ok=%v err=%v", checked, ok, err)
	}
}

func TestSamplePieces(t *testing.T) {
	got := samplePieces([]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, 3)
	if fmt.Sprint(got) != "[0 4 9]" {
		t.Errorf("got %v", got)
	}
}
