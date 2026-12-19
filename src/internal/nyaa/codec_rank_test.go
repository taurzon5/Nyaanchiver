package nyaa

import (
	"slices"
	"testing"
)

// An untagged release ranks as the family's first codec: never punished for a tag it doesn't carry
// (decisions/069), and the codec criterion stays transitive, so the ranked order no longer depends
// on the order Nyaa returned the releases in. The old tie (untagged ties HEVC and ties H.264, while
// HEVC beats H.264) made a circle the stable sort settled by arrival order (the sao-ii-roman-sequel
// case: Judas' HEVC, untagged Hi10 and x264 packs swapping places).
func TestCodecRank_OrderDoesNotDependOnTheInput(t *testing.T) {
	p := DefaultPriorities()
	web := p.Family("web")
	web.CriteriaOrder = []string{"codec", "fansub"}
	web.Codecs = []string{"hevc", "h.264"}
	web.Fansubs = []string{"judas"}
	hevc := TorrentResult{Name: "[Judas] Show (WEB-DL 1080p HEVC x265) (Batch)"}
	untagged := TorrentResult{Name: "[MK-Pn8] Show (WEB-DL 1080p Hi10) (Batch)"}
	h264 := TorrentResult{Name: "[KH] Show (WEB-DL 1080p x264) (Batch)"}
	want := []string{hevc.Name, untagged.Name, h264.Name}

	inputs := [][]TorrentResult{
		{hevc, untagged, h264}, {hevc, h264, untagged}, {untagged, hevc, h264},
		{untagged, h264, hevc}, {h264, hevc, untagged}, {h264, untagged, hevc},
	}
	for _, in := range inputs {
		var got []string
		for _, r := range SortTorrentResultsBy(p, slices.Clone(in)) {
			got = append(got, r.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("input %v ranked %v, want %v", names(in), got, want)
		}
	}
}

func names(rs []TorrentResult) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Name
	}
	return out
}
