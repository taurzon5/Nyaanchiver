package anilist

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestMALFactsOfAndEpisodesOfMALIDs(t *testing.T) {
	mediaFactsCache.clear()
	malEpisodesCache.clear()
	calls := 0
	defer MockAniListDo(func(req *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(req.Body)
		answer := `{"data":{"Page":{"media":[{"id":154587,"idMal":52991,"episodes":28}]}}}`
		if strings.Contains(string(body), "idMal_in") {
			answer = `{"data":{"Page":{"media":[{"id":1,"idMal":56885,"episodes":10}]}}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
	})()

	facts, err := MALFactsOf([]int{154587, 999}, PriorityCritical)
	if err != nil || facts[154587] != (MALFacts{MalID: 52991, Episodes: 28}) {
		t.Fatalf("MALFactsOf = %+v, %v", facts, err)
	}
	if _, ok := facts[999]; ok {
		t.Fatal("a media id AniList didn't answer for has facts")
	}
	counts, err := EpisodesOfMALIDs([]int{56885, 424242}, PriorityCritical)
	if err != nil || counts[56885] != 10 {
		t.Fatalf("EpisodesOfMALIDs = %+v, %v", counts, err)
	}
	if _, ok := counts[424242]; ok {
		t.Fatal("an unknown MAL id has a count")
	}

	// Both cached: no request the second time, the unknown MAL id included.
	before := calls
	if _, err := MALFactsOf([]int{154587}, PriorityCritical); err != nil {
		t.Fatal(err)
	}
	if _, err := EpisodesOfMALIDs([]int{56885, 424242}, PriorityCritical); err != nil {
		t.Fatal(err)
	}
	if calls != before {
		t.Fatalf("cached facts sent %d more requests", calls-before)
	}
}

// AnimeOfMALIDs answers each MAL id with every AniList anime listing it, titles included: two for a
// MAL id AniList lists twice, none for one it doesn't know (decisions/270).
func TestAnimeOfMALIDsListsEveryAnimeOfAMALID(t *testing.T) {
	defer MockAniListDo(func(req *http.Request) (*http.Response, error) {
		answer := `{"data":{"Page":{"media":[` +
			`{"id":154587,"idMal":52991,"episodes":28,"title":{"romaji":"Sousou no Frieren"}},` +
			`{"id":7,"idMal":100,"episodes":12,"title":{"romaji":"A"}},` +
			`{"id":8,"idMal":100,"episodes":12,"title":{"romaji":"B"}}]}}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
	})()

	got, err := AnimeOfMALIDs([]int{52991, 100, 424242}, PriorityCritical)
	if err != nil {
		t.Fatal(err)
	}
	if f := got[52991]; len(f) != 1 || f[0].ID != 154587 || f[0].Episodes != 28 || f[0].Title.Romaji == nil || *f[0].Title.Romaji != "Sousou no Frieren" {
		t.Errorf("52991 = %+v", f)
	}
	if len(got[100]) != 2 {
		t.Errorf("a MAL id AniList lists twice = %+v, want both", got[100])
	}
	if _, ok := got[424242]; ok {
		t.Error("an unknown MAL id has an anime")
	}
}
