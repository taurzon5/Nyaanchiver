package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// nyaa_sections: an unknown category is refused; the list is saved in the fallback order, each once,
// and a body without it (a tab older than the setting) saves English-translated (decisions/180).
func TestUpdateConfig_NyaaSections(t *testing.T) {
	put := func(s nyaa.Sections) (int, *mockFileManager) {
		t.Helper()
		c := files.DefaultConfig()
		c.CompletedAnimePath = t.TempDir()
		c.NyaaSections = s
		fm := &mockFileManager{configs: files.DefaultConfig()}
		w := putConfig(t, &Server{State: daemon.NewState(), FileManager: fm}, c)
		return w.Code, fm
	}
	if code, _ := put(nyaa.Sections{Categories: []string{"english", "amv"}}); code != http.StatusBadRequest {
		t.Fatalf("unknown category = %d, want 400", code)
	}
	code, fm := put(nyaa.Sections{Categories: []string{"raw", "english", "raw"}, TrustedOnly: true})
	if code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	if got := fm.configs.NyaaSections; !slices.Equal(got.Categories, []string{"english", "raw"}) || !got.TrustedOnly {
		t.Fatalf("saved %+v, want english then raw, trusted only", got)
	}
	code, fm = put(nyaa.Sections{})
	if code != http.StatusOK || !slices.Equal(fm.configs.NyaaSections.Categories, []string{"english"}) {
		t.Fatalf("empty sections = %d, saved %+v, want english", code, fm.configs.NyaaSections)
	}
}
