package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
)

func aliasRequest(t *testing.T, server *Server, method, query string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, "/api/v1/animes/21/aliases"+query, &buf)
	req.SetPathValue("id", "21")
	rec := httptest.NewRecorder()
	handleAnimeAliases(server)(rec, req)
	return rec
}

// Typed aliases are refused while the option is off; any alias can be removed.
func TestAnimeAliases_TypedNeedTheOption(t *testing.T) {
	fm := &mockFileManager{configs: &files.Config{}}
	server := &Server{FileManager: fm}
	if rec := aliasRequest(t, server, http.MethodPost, "", AnimeAliasRequest{Name: "Dunmeshi"}); rec.Code != http.StatusConflict {
		t.Fatalf("off: want 409, got %d", rec.Code)
	}
	fm.configs.TypedAliases = true
	if rec := aliasRequest(t, server, http.MethodPost, "", AnimeAliasRequest{Name: "Dunmeshi"}); rec.Code != http.StatusOK {
		t.Fatalf("on: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := aliasRequest(t, server, http.MethodPost, "", AnimeAliasRequest{Name: "dunmeshi"}); rec.Code != http.StatusConflict {
		t.Fatalf("same name: want 409, got %d", rec.Code)
	}
	rec := aliasRequest(t, server, http.MethodDelete, "?name=Dunmeshi", nil)
	var resp struct {
		Data AnimeAliasesResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusOK || len(resp.Data.Aliases) != 0 {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body.String())
	}
	if rec := aliasRequest(t, server, http.MethodDelete, "?name=Dunmeshi", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("remove twice: want 404, got %d", rec.Code)
	}
}
