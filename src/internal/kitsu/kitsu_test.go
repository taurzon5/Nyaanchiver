package kitsu

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Search reads Kitsu's JSON:API answer (asking with its own Accept type), keeps every name, the
// kind and the volume count, and serves a repeat from the cache.
func TestSearch(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Accept") != "application/vnd.api+json" {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		if r.URL.Query().Get("filter[text]") != "Goodbye, Eri" {
			t.Errorf("searched %q", r.URL.Query().Get("filter[text]"))
		}
		w.Write([]byte(`{"data":[{"id":"62923","attributes":{"canonicalTitle":"Sayonara Eri","titles":{"en":"Goodbye, Eri","en_jp":"Sayonara Eri"},"abbreviatedTitles":["Goodbye Eri"],"subtype":"oneshot","volumeCount":1,"status":"finished"}},
			{"id":"7","attributes":{"canonicalTitle":"Running Title","titles":{"en":null},"subtype":"manga","volumeCount":12,"status":"current"}}]}`))
	}))
	t.Cleanup(srv.Close)
	prev := baseURL
	baseURL = srv.URL
	t.Cleanup(func() { baseURL = prev; clear(cache) })

	found, err := Search("Goodbye, Eri")
	if err != nil || len(found) != 2 {
		t.Fatalf("Search = %v, %v", found, err)
	}
	if m := found[0]; m.Name() != "Sayonara Eri" || m.Subtype != "oneshot" || m.FinishedVolumes() != 1 || len(m.Names) < 3 {
		t.Errorf("first hit = %+v, want the canonical name and its count", m)
	}
	if m := found[1]; m.Name() != "Running Title" || m.FinishedVolumes() != 0 {
		t.Errorf("second hit = %+v: a running series' count isn't trusted", m)
	}
	if _, err := Search("goodbye, eri "); err != nil || calls != 1 {
		t.Errorf("repeat: err %v after %d calls, want the cache", err, calls)
	}
	if Host() == "" {
		t.Error("Host is empty")
	}
}
