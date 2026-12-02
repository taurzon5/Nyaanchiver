package nyaa

import (
	"errors"
	"slices"
	"testing"
)

// The subtitle segments of real description shapes are read; a language named on an audio line or
// in chatter isn't (decisions/216).
func TestSubtitleLanguagesInDescription(t *testing.T) {
	cases := []struct {
		name, text string
		want       []string
	}{
		{"erai one line", "Audio: Japanese\n`Subtitles Info:` **English** (CR) ASS **Portuguese** (Brazilian_CR) ASS **Spanish** (Latin_America_CR) ASS **Arabic** (CR) ASS **German** (CR) ASS", []string{"en", "pt-br", "es-la", "de", "ar"}},
		{"toonshub", "**Video:** 1080p\n**Audio:** Japanese, English\n**Subtitles:** English, French, Italian, Russian", []string{"en", "fr", "it", "ru"}},
		{"label alone", "Subtitles:\n- English\n- Portuguese (Brazil)\nAudio:\n- French", []string{"en", "pt-br"}},
		{"audio only", "Audio: Japanese, English, German dub\nEncoded by us. Thanks to our Italian friends.", nil},
		{"dkb codes", "| Audio | Japanese AAC |\n| Subtitles | Multi-Subs : ENG(US) ES(LA) ES(EU) FR PT(BR) ARA ITA GER RUS |", []string{"en", "pt-br", "es-la", "fr", "it", "de", "ru", "ar"}},
		{"nothing", "Enjoy!", nil},
	}
	for _, c := range cases {
		if got := subtitleLanguagesInDescription(c.text); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// A reading is kept per release, an empty one too; a failed read is not, and without fetch only a
// kept reading answers.
func TestDescriptionSubtitleLanguagesKeepsReadingsNotFailures(t *testing.T) {
	calls, fail := 0, true
	defer SetDescriptionFetcher(func(id int) (string, error) {
		calls++
		if fail {
			return "", errors.New("timeout")
		}
		return "Subtitles: English, Portuguese", nil
	})()

	if _, read := DescriptionSubtitleLanguages(5, false); read || calls != 0 {
		t.Fatalf("without fetch nothing is read: read=%v calls=%d", read, calls)
	}
	if _, read := DescriptionSubtitleLanguages(5, true); read {
		t.Fatal("a failed read is no reading")
	}
	fail = false
	langs, read := DescriptionSubtitleLanguages(5, true)
	if !read || !slices.Equal(langs, []string{"en", "pt-br"}) {
		t.Fatalf("got %v %v", langs, read)
	}
	if langs, read := DescriptionSubtitleLanguages(5, false); !read || len(langs) != 2 || calls != 2 {
		t.Errorf("the reading is kept: %v %v, %d calls", langs, read, calls)
	}
}
