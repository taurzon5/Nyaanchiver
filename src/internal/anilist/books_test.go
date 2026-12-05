package anilist

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// A title read through the books side never lands in the anime caches: the anime by-id cache would
// store it as "AniList doesn't know this anime" (decisions/229).
func TestGetBooksByIDs_KeepsOutOfTheAnimeCaches(t *testing.T) {
	restore := MockAniListDo(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		if !strings.Contains(string(body), "type: MANGA") {
			t.Errorf("a books read asked for something else: %s", body)
		}
		payload := `{"data":{"Page":{"media":[{"id":30013,"status":"FINISHED","format":"MANGA","title":{"romaji":"ONE PIECE"},"synonyms":[],"volumes":111}]}}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	defer restore()

	got, err := GetBooksByIDs([]int{30013, 99}, PriorityCritical)
	if err != nil {
		t.Fatal(err)
	}
	if got[30013] == nil || got[30013].Kind() != BookKindManga || got[30013].Volumes == nil || *got[30013].Volumes != 111 {
		t.Fatalf("30013 = %+v", got[30013])
	}
	if v, ok := got[99]; !ok || v != nil {
		t.Fatalf("an unknown id = %v %v, want present and nil", v, ok)
	}
	for _, id := range []int{30013, 99} {
		if _, ok := mediaByIDCache.get(strconv.Itoa(id)); ok {
			t.Errorf("id %d landed in the anime cache", id)
		}
	}
}

func TestBookMedia_KindAndName(t *testing.T) {
	romaji, native := "Kusuriya no Hitorigoto", "薬屋のひとりごと"
	novel := BookMedia{Id: 1, Format: MediaFormatNovel, Title: Title{Romaji: &romaji, Native: &native}}
	if novel.Kind() != BookKindLightNovel || novel.Name() != romaji {
		t.Errorf("novel = %s %q", novel.Kind(), novel.Name())
	}
	oneShot := BookMedia{Id: 2, Format: MediaFormatOneShot, Title: Title{Native: &native}}
	if oneShot.Kind() != BookKindManga || oneShot.Name() != native {
		t.Errorf("one-shot = %s %q", oneShot.Kind(), oneShot.Name())
	}
	if (BookMedia{Id: 3}).Name() != "#3" {
		t.Error("a title with no names")
	}
}
