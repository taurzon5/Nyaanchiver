package nyaa

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A Nyaa answer that stalls part way fails the request once the client's timeout passes, instead
// of holding the check, and the lock it runs under, until a restart.
func TestNyaaRequestFailsWhenTheAnswerStalls(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<html><body><table class="torrent-list"><tbody>`))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	prev := nyaaClient.Timeout
	nyaaClient.Timeout = 100 * time.Millisecond
	defer func() { nyaaClient.Timeout = prev }()

	done := make(chan error, 1)
	go func() {
		_, err := fetchNyaaPage(srv.URL)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a stalled answer must fail the request")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request is still waiting on a stalled answer")
	}
}
