package unit

import (
	"net/url"
	"slices"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// Each scope asks Nyaa for its own category, and trusted-only is f=2 (Nyaa's filter select: 0 No
// filter, 1 No remakes, 2 Trusted only). Every result records the category it came from.
func TestScrapNyaa_ScopeSetsCategoryAndUploaderFilter(t *testing.T) {
	cases := []struct {
		scope    nyaa.Scope
		c, f     string
		category string
	}{
		{nyaa.EnglishScope, "1_2", "0", nyaa.CategoryEnglish},
		{nyaa.Scope{Category: nyaa.CategoryNonEnglish}, "1_3", "0", nyaa.CategoryNonEnglish},
		{nyaa.Scope{Category: nyaa.CategoryRaw, TrustedOnly: true}, "1_4", "2", nyaa.CategoryRaw},
		{nyaa.Scope{}, "1_2", "0", nyaa.CategoryEnglish},
	}
	for _, tc := range cases {
		var urls []string
		restore := mockHttpGetCapturing(mockHtml([]string{"Show - 05 [1080p]", "Show - 05 [720p]", "Show - 05 [480p]"}), &urls)
		episodes, err := nyaa.ScrapNyaa(tc.scope, "Show", 5, nil, nil)
		if err != nil {
			t.Fatalf("%+v: ScrapNyaa error: %v", tc.scope, err)
		}
		anime, _ := nyaa.ScrapNyaaForAnime(tc.scope, "Show", []int{5}, nil, nil)
		movie, _ := nyaa.ScrapNyaaForMovie(tc.scope, "Show")
		restore()
		if len(urls) < 3 {
			t.Fatalf("%+v: want three searches, got %v", tc.scope, urls)
		}
		for _, raw := range urls {
			u, err := url.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			if got := u.Query().Get("c"); got != tc.c {
				t.Errorf("%+v: c=%s, want %s (%s)", tc.scope, got, tc.c, raw)
			}
			if got := u.Query().Get("f"); got != tc.f {
				t.Errorf("%+v: f=%s, want %s (%s)", tc.scope, got, tc.f, raw)
			}
		}
		for _, r := range slices.Concat(episodes, anime, movie) {
			if r.Category != tc.category {
				t.Errorf("%+v: result %q has category %q, want %q", tc.scope, r.Name, r.Category, tc.category)
			}
		}
	}
}

// The categories are a set searched in a fixed order (English, non-English, raw), each once; none
// on reads as English-translated.
func TestSections_ScopesFollowTheFallbackOrder(t *testing.T) {
	got := nyaa.Sections{Categories: []string{"raw", "english", "raw", "non-english"}, TrustedOnly: true}.Scopes()
	want := []nyaa.Scope{
		{Category: nyaa.CategoryEnglish, TrustedOnly: true},
		{Category: nyaa.CategoryNonEnglish, TrustedOnly: true},
		{Category: nyaa.CategoryRaw, TrustedOnly: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Scopes() = %+v, want %+v", got, want)
	}
	if got := (nyaa.Sections{}).Scopes(); !slices.Equal(got, []nyaa.Scope{nyaa.EnglishScope}) {
		t.Fatalf("empty sections = %+v, want English only", got)
	}
	if got := nyaa.DefaultSections().Scopes(); !slices.Equal(got, []nyaa.Scope{nyaa.EnglishScope}) {
		t.Fatalf("default sections = %+v, want English only", got)
	}
}

func TestSections_ValidateRefusesUnknownCategories(t *testing.T) {
	if err := (nyaa.Sections{Categories: []string{"english", "raw", "non-english"}}).Validate(); err != nil {
		t.Fatalf("known categories refused: %v", err)
	}
	if err := (nyaa.Sections{}).Validate(); err != nil {
		t.Fatalf("an empty list is English-translated, not an error: %v", err)
	}
	// AMV (1_1) is not an option of the anime search (decisions/180), and the codes aren't names.
	for _, bad := range []string{"amv", "1_2", "English"} {
		if err := (nyaa.Sections{Categories: []string{bad}}).Validate(); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
