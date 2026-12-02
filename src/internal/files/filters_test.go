package files

import "testing"

func TestFilter_Validate(t *testing.T) {
	two, one := 2.0, 1.0
	ok := Filter{Name: "Dual", Kinds: []string{"pack"}, WhenNotStated: NotStatedFails,
		AudioLanguages: ValueSet{Match: []string{"ja", "en"}, Logic: "all"},
		Subtitles:      ValueSet{Except: []string{"hardsub"}},
		Other:          ValueSet{Match: []string{"uncensored"}},
		Releases:       NamePatterns{Match: []string{`(?i)bd`}, Regex: true},
		Seeders:        Range{Min: &one, Max: &two}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]Filter{
		"no name":   {},
		"kind":      {Name: "x", Kinds: []string{"season"}},
		"mode":      {Name: "x", WhenNotStated: "maybe"},
		"logic":     {Name: "x", AudioLanguages: ValueSet{Match: []string{"ja"}, Logic: "some"}},
		"subtitles": {Name: "x", Subtitles: ValueSet{Match: []string{"burned"}}},
		"other":     {Name: "x", Other: ValueSet{Match: []string{"proper"}}},
		"regex":     {Name: "x", Releases: NamePatterns{Match: []string{"("}, Regex: true}},
		"range":     {Name: "x", Seeders: Range{Min: &two, Max: &one}},
	} {
		if err := f.Validate(); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}
