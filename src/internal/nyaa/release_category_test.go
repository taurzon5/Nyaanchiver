package nyaa

import (
	"slices"
	"testing"
)

// The smart defaults follow the category (decisions/181): English subtitles are assumed only in
// English-translated; a raw has none and a non-English release's language is read or unknown.
// Japanese audio and the WEB-DL source are assumed everywhere. Names from Nyaa, 27 Nov 2026.
func TestParseRelease_DefaultsFollowTheCategory(t *testing.T) {
	for _, tc := range []struct {
		name, category string
		subs           []string
		assumed        []string
	}{
		{"[SubsPlease] Sousou no Frieren - 07 (1080p) [ABCD1234].mkv", CategoryEnglish, []string{"en"}, []string{"source", "audio_languages", "subtitle_languages"}},
		{"[SubsPlease] Sousou no Frieren - 07 (1080p) [ABCD1234].mkv", "", []string{"en"}, []string{"source", "audio_languages", "subtitle_languages"}},
		{"[Koi-Raws] DanDaDan - 02 (MBS 1920x1080 x264 AAC).mkv", CategoryRaw, nil, []string{"source", "audio_languages"}},
		{"[ToonsHub] One Piece EP1179 1080p TVER WEB-DL AAC2.0 H.264 (Japanese Sub)", CategoryRaw, []string{"ja"}, []string{"audio_languages"}},
		{"[Mugi] Sousou no Frieren S2 [BD 1080p FLAC]", CategoryNonEnglish, nil, []string{"audio_languages"}},
		// The group's name says the language, and in this category a language named alone counts.
		{"[Greek-Nakama] Sousou no Frieren S2 - 08 [1080p][8FDFCEA1].mkv", CategoryNonEnglish, []string{"el"}, []string{"source", "audio_languages"}},
		{"Frieren Beyond Journey's End S02E04 VOSTFR 1080p WEB x264 AAC -Tsundere-Raws (CR) (Sousou no Frieren 2nd Season)", CategoryNonEnglish, []string{"fr"}, []string{"source", "audio_languages"}},
		{"[ANi] Sousou no Frieren S02 / 葬送的芙莉蓮 第二季 - 37 [1080P][Baha][WEB-DL][AAC AVC][CHT][MP4]", CategoryNonEnglish, []string{"zh"}, []string{"audio_languages"}},
		{"[GattoNero] Azumanga Daioh - 01 [BD][HEVC 10bit FLAC][subITA]", CategoryNonEnglish, []string{"it"}, []string{"audio_languages"}},
		{"[KnF] Azumanga Daioh The Animation [BD 1080p] [Spanish sub]", CategoryNonEnglish, []string{"es-la"}, []string{"audio_languages"}},
	} {
		got := ParseRelease(tc.name, tc.category)
		if !slices.Equal(got.SubtitleLanguages, tc.subs) || !slices.Equal(got.Assumed, tc.assumed) {
			t.Errorf("%s (%q)\n got  subs %v assumed %v\n want subs %v assumed %v", tc.name, tc.category, got.SubtitleLanguages, got.Assumed, tc.subs, tc.assumed)
		}
		if !slices.Equal(got.AudioLanguages, []string{"ja"}) {
			t.Errorf("%s: audio %v, want ja", tc.name, got.AudioLanguages)
		}
	}
}

// Every language's subtitle markers are read: its scene words and other scripts anywhere, a code
// next to "sub", a name next to "sub" in any category and alone in Non-English-translated, a
// capital code alone in Non-English-translated. A name or code before "dub" or "audio" is the audio.
func TestSubtitleLanguages_ReadsEveryLanguage(t *testing.T) {
	for _, tc := range []struct {
		name string
		bare bool
		want []string
	}{
		{"[Group] Show - 01 [VOSTFR]", false, []string{"fr"}},
		{"[Group] Show - 01 [简繁内封]", false, []string{"zh"}},
		{"[Group] Show - 01 [GER-Sub]", false, []string{"de"}},
		{"[Group] Show - 01 (sub ESP)", false, []string{"es-la"}},
		{"[Group] Show - 01 [Vietsub]", false, []string{"vi"}},
		{"[Group] Show - 01 [Arabic Subtitles]", false, []string{"ar"}},
		{"[Group] Show_-_01_[Polish_sub]", false, []string{"pl"}},
		{"[Group] Show - 01 [Turkish]", true, []string{"tr"}},
		{"[Group] Show - 01 [Turkish]", false, nil},
		{"[Group] Show - 01 [RUS]", true, []string{"ru"}},
		{"[Group] Show - 01 [RUS]", false, nil},
		{"[Group] Show - 01 [MultiSub][ITA]", true, []string{"en", "multi", "it"}},
		{"[Furretar] Azumanga Daiou (Mandarin Chinese Dub) [480p]", true, nil},
		{"[Spaghetti] Azumanga Daioh [480p Tagalog Dub]", true, nil},
		{"[Group] Show - 01 [480p] (Italian Dubs)", true, nil},
		{"[Group] Show - 01 [German Audio]", true, nil},
		// Words and tags that look like codes are no language: "No Subs" is a raw, HI is hearing
		// impaired, "Fin" is the last episode.
		{"[Group] Show - 01 [No Subs]", true, nil},
		{"[Group] Show - 01 [HI Subs]", true, nil},
		{"[Group] Show [TV 01-26 Fin][Subs]", true, nil},
	} {
		got, _ := subtitleLanguages(tc.name, tc.bare)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s (bare %v) = %v, want %v", tc.name, tc.bare, got, tc.want)
		}
	}
}
