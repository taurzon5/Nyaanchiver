package nyaa

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
)

// The golden set of the book parser (the books spec, §4): real names from Nyaa's Literature
// categories (English-translated 3_1, Non-English-translated 3_2, Raw 3_3), read on 2026-12-04 for
// the spec's measurements, each with what ParseBookRelease must read from it. One entry per line, so
// `git diff testdata/book-names.json` shows which names moved.
//
// GOLDEN_UPDATE=1 rewrites every "want" from what the parser reads now: only after reading why each
// one moved. "note" says why an entry reads what it reads when that isn't the obvious reading.
const bookGoldenFile = "testdata/book-names.json"

type bookGoldenEntry struct {
	Category string      `json:"category"`
	Name     string      `json:"name"`
	Note     string      `json:"note,omitempty"`
	Want     BookRelease `json:"want"`
}

func TestParseBookRelease_Golden(t *testing.T) {
	data, err := os.ReadFile(bookGoldenFile)
	if err != nil {
		t.Fatal(err)
	}
	var entries []bookGoldenEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("empty golden set")
	}

	if os.Getenv("GOLDEN_UPDATE") == "1" {
		for i := range entries {
			entries[i].Want = ParseBookRelease(entries[i].Name)
		}
		var b bytes.Buffer
		b.WriteString("[\n")
		for i, e := range entries {
			line, err := marshalBookGolden(e)
			if err != nil {
				t.Fatal(err)
			}
			b.Write(line)
			if i < len(entries)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString("]\n")
		if err := os.WriteFile(bookGoldenFile, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("rewrote %d entries in %s", len(entries), bookGoldenFile)
		return
	}

	for _, e := range entries {
		got := ParseBookRelease(e.Name)
		if !reflect.DeepEqual(got, e.Want) {
			g, _ := marshalBookGolden(bookGoldenEntry{Want: got})
			w, _ := marshalBookGolden(bookGoldenEntry{Want: e.Want})
			t.Errorf("%s\n got: %s\nwant: %s", e.Name, g, w)
		}
	}
}

// marshalBookGolden writes one entry on one line, with "&" and "<" as they are.
func marshalBookGolden(e bookGoldenEntry) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(e); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// The forms §4 lists, one per case, and the readings that must not happen.
func TestParseBookRelease_Forms(t *testing.T) {
	vol := func(from, to float64) []NumberRange { return []NumberRange{{from, to}} }
	for _, tc := range []struct {
		name     string
		volumes  []NumberRange
		chapters []NumberRange
		unmarked []NumberRange
		title    string
	}{
		{"Title v01 (2026) (Digital) (Rillant)", vol(1, 1), nil, nil, "Title"},
		{"Title v001-005 (Vertical) (epub)", vol(1, 5), nil, nil, "Title"},
		{"Title -v01-v05-", vol(1, 5), nil, nil, "Title"},
		{"Title Vol. 10 EPUB", vol(10, 10), nil, nil, "Title"},
		{"Title [Vol.1 - 15, epub]", vol(1, 15), nil, nil, "Title"},
		{"Title [LN] [Volume 1-13+LIGHT!+SWEET!]", vol(1, 13), nil, nil, "Title"},
		{"Title [LN] [Volume 5 & 6] [Epub]", vol(5, 6), nil, nil, "Title"},
		{"題名 第01-14巻 [Daimei vol 01-14]", vol(1, 14), nil, nil, "題名"},
		{"Title Band 1-4", vol(1, 4), nil, nil, "Title"},
		{"Title [Ch. 0001-3165][WebNovel].epub", nil, vol(1, 3165), nil, "Title"},
		{"Title v1-30 (ch1-3823) (Group)", vol(1, 30), vol(1, 3823), nil, "Title"},
		{"Title Novel EPUB Chapters 0-50 (Group)", nil, vol(0, 50), nil, "Title"},
		{"Title v001-111 + 1134-1176 (2003-2026) (Digital) (1r0n)", vol(1, 111), vol(1134, 1176), nil, "Title"},
		{"One Piece 1150", nil, nil, vol(1150, 1150), "One Piece"},
		{"One Piece 1151.5  P.S. Fan Letter", nil, nil, vol(1151.5, 1151.5), "One Piece"},
		// A version date isn't volume 2024, a season isn't a number of the release.
		{"Title - Author [Skeweds][ePub+PDF][v2024.12.08]", nil, nil, nil, "Title - Author"},
		// A volume list after its marker is every volume in it; a year after a comma isn't one.
		{"Title (Volumes 1, 2, 3, 76, 77) (Digital)", []NumberRange{{1, 3}, {76, 77}}, nil, nil, "Title"},
		{"Title Vol. 1, 2015 Edition", vol(1, 1), nil, nil, "Title"},
		// A range or a word after the comma isn't a list: chapters, an edition.
		{"Kingdom v01-70, 760-780 (Digital)", vol(1, 70), nil, nil, "Kingdom"},
		{"Title Vol. 3, 10th Anniversary Edition", vol(3, 3), nil, nil, "Title"},
		// A version in braces isn't a volume; a decimal in a parenthesis can still be a side volume.
		{"Title v012-023 (Digital) {v1.0}", vol(12, 23), nil, nil, "Title"},
		{"Title v01-05 {2.0} {r3}", vol(1, 5), nil, nil, "Title"},
		{"Title v1.5 (Digital)", vol(1.5, 1.5), nil, nil, "Title"},
		{"Boys Over Flowers - Season 2 (2015-2020) (Digital) (Rillant)", nil, nil, nil, "Boys Over Flowers - Season 2"},
		// A bracket holding one number isn't read: only a bracketed range is volumes (decisions/226).
		{"Bakuman (001) (Colored) (Digital) (PZG)", nil, nil, nil, "Bakuman"},
		// A number at the very start is the title's.
		{"86 Eighty-Six [LN] [Epub]", nil, nil, nil, "86 Eighty-Six"},
	} {
		got := ParseBookRelease(tc.name)
		if !reflect.DeepEqual(got.Volumes, tc.volumes) || !reflect.DeepEqual(got.Chapters, tc.chapters) ||
			!reflect.DeepEqual(got.Unmarked, tc.unmarked) || got.Title != tc.title {
			t.Errorf("%s: got title %q volumes %v chapters %v unmarked %v; want %q %v %v %v", tc.name,
				got.Title, got.Volumes, got.Chapters, got.Unmarked, tc.title, tc.volumes, tc.chapters, tc.unmarked)
		}
	}
}

func TestNumberRange_JSON(t *testing.T) {
	for _, r := range []NumberRange{{1, 16}, {1151.5, 1151.5}, {0, 105}} {
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var back NumberRange
		if err := json.Unmarshal(data, &back); err != nil || back != r {
			t.Errorf("%v: round trip gave %v (%s), err %v", r, back, data, err)
		}
	}
}

// The group: a brace is the group only when nothing else names one (decisions/226).
func TestParseBookRelease_BraceGroup(t *testing.T) {
	for _, tc := range []struct{ name, group string }{
		{"Title v012-023 (Colored) (Digital) (VLT) {Alabasta} {v1.0}", "vlt"},
		{"[Grp] Title v01 {Arc}", "grp"},
		{"The Legend of the Northern Blade {2021-2025} {Digital} {Coco}", "coco"},
	} {
		got := ParseBookRelease(tc.name).Groups
		if len(got) != 1 || got[0] != tc.group {
			t.Errorf("%s: groups %v, want [%s]", tc.name, got, tc.group)
		}
	}
}

// One chapter of one volume is no volume (decisions/226): a range of chapters is what the volume
// holds, and chapters joined to it come on top of it.
func TestParseBookRelease_VolumeChapter(t *testing.T) {
	for name, want := range map[string]bool{
		"Drops of God Vol.01 Ch.003.cbz":                   true,
		"Drops of God v01 c003 (Digital).cbz":              true,
		"Drops of God - c003 (v01) [Group].cbz":            true,
		"Drops of God Volume 1 Chapter 10.5.cbz":           true,
		"Drops of God c003 (v2).cbz":                       true,
		"Drops of God c003 [v2].cbz":                       false, // a chapter's version: no volume named
		"Drops of God c15 (v02).cbz":                       true,
		"Drops of God c003v2 (v01).cbz":                    true,
		"Drops of God c015x1 (v04).cbz":                    true,
		"Drops of God Vol.1 Chapter 3_ The Start.cbz":      true,
		"Drops of God (v1) + c006 (Digital)":               false,
		"Drops of God - c003 - Wine & Cheese (v01).cbz":    true,
		"Drops of God v01 + Bonus Chapter 6 (Digital)":     false,
		"Drops of God v01 (c2c) (Digital)":                 false, // cover to cover
		"Drops of God v01 (Digital).cbz":                   false,
		"Drops of God Ch.003.cbz":                          false, // chapters only, no volume named
		"Drops of God v01 (c001-008).cbz":                  false,
		"Drops of God Volume 3 Chapters 1-10 (EPUB + PDF)": false,
		"Drops of God v01 + 006 (2026) (Digital)":          false,
		"Drops of God v01 + ch006 (Digital)":               false,
		"Drops of God (v01 & ch006)":                       false,
		"Drops of God Vol. 1, Ch. 3.cbz":                   true,
		"Drops of God v01 c003 (v2).cbz":                   true,
		"Drops of God v01-05 c026 (Digital)":               false,
		"Drops of God v01, v02, c015 (Digital)":            false,
		"Drops of God c003 (v01) [v2].cbz":                 true,
		"Drops of God C003 (v01).cbz":                      true,
		"C3 - Cube x Cursed x Curious v01 (Digital)":       false, // the title's own C3
		"(C97) [Circle] Drops of God v01":                  false, // a Comiket tag
		"(C102) [Circle] Drops of God v01":                 false,
	} {
		if got := ParseBookRelease(name); got.VolumeChapter != want {
			t.Errorf("%s: VolumeChapter = %v, want %v (volumes %v, chapters %v)", name, got.VolumeChapter, want, got.Volumes, got.Chapters)
		}
	}
	// A chapter's version is no volume.
	for name, want := range map[string][]NumberRange{
		"Drops of God c003 [v2].cbz":       nil,
		"Drops of God c003 (v01) [v2].cbz": {{1, 1}},
		"Drops of God v01 c003 (v2).cbz":   {{1, 1}},
		"Drops of God c003 (v2).cbz":       {{2, 2}},
		"Drops of God v01-03 [v2].cbz":     {{1, 3}},
		"Drops of God v05 [v2].cbz":        {{5, 5}}, // the file's second version
		"Drops of God v05 (v2).cbz":        {{5, 5}},
		"Drops of God [v2].cbz":            {{2, 2}},
	} {
		if got := ParseBookRelease(name).Volumes; !slices.Equal(got, want) {
			t.Errorf("%s: volumes %v, want %v", name, got, want)
		}
	}
}
