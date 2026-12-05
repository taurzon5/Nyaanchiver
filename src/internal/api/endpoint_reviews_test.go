package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

func withReviewStore(t *testing.T) *files.ReviewStore {
	t.Helper()
	s := daemon.NewReviewStore(filepath.Join(t.TempDir(), daemon.ReviewsFileName))
	daemon.SetReviewStore(s)
	t.Cleanup(func() { daemon.SetReviewStore(nil) })
	held := []files.HeldRelease{
		{ID: "21-1", AnimeID: 21, Name: "[X] Tokyo Ghoul re - 01", Title: "Tokyo Ghoul re", Magnet: "m1", Episodes: []int{1}},
		{ID: "21-2", AnimeID: 21, Name: "[X] Tokyo Ghoul re - 02", Title: "Tokyo Ghoul re", Magnet: "m2", Episodes: []int{2}},
	}
	if _, err := s.Sync(21, held, []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestReviews_ListRejectAndForget(t *testing.T) {
	withReviewStore(t)
	server := &Server{FileManager: &mockFileManager{}}

	rec := httptest.NewRecorder()
	handleReviews(server)(rec, httptest.NewRequest(http.MethodGet, "/api/v1/reviews?anime=21", nil))
	var list struct {
		Data ReviewsResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK || len(list.Data.Held) != 2 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}

	body, _ := json.Marshal(ReviewRejectRequest{RememberTitle: true})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/reviews/21-1/reject", bytes.NewReader(body))
	req.SetPathValue("id", "21-1")
	rec = httptest.NewRecorder()
	handleReviewReject(server)(rec, req)
	var rej struct {
		Data ReviewRejectResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rej); err != nil || rej.Data.Removed != 2 {
		t.Fatalf("reject by title should take both: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handleReviewRejection(server)(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/reviews/rejections?anime=21&title=Tokyo+Ghoul+re", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("forget: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handleReviewRejection(server)(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/reviews/rejections?anime=21&title=Tokyo+Ghoul+re", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("forget twice: want 404, got %d", rec.Code)
	}
}

func TestReviews_UnknownIDIs404(t *testing.T) {
	withReviewStore(t)
	server := &Server{FileManager: &mockFileManager{}}
	for _, h := range []http.HandlerFunc{handleReviewReject(server), handleReviewAccept(server)} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/reviews/nope/x", nil)
		req.SetPathValue("id", "nope")
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("want 404, got %d: %s", rec.Code, rec.Body.String())
		}
	}
}
