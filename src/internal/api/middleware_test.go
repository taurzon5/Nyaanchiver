package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Every API request gets an id in X-Request-Id; a caller's own is kept when it looks like one
// (decisions/222).
func TestLoggingMiddleware_RequestID(t *testing.T) {
	h := loggingMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	cases := []struct{ sent, kept string }{
		{"", ""},
		{"abc-123_X", "abc-123_X"},
		{"bad id with spaces", ""},
		{string(make([]byte, 65)), ""},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
		if c.sent != "" {
			req.Header.Set("X-Request-Id", c.sent)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		got := rec.Header().Get("X-Request-Id")
		if c.kept != "" && got != c.kept {
			t.Errorf("sent %q: got %q, want it kept", c.sent, got)
		}
		if c.kept == "" && (got == "" || got == c.sent || !validRequestID(got)) {
			t.Errorf("sent %q: got %q, want a fresh id", c.sent, got)
		}
	}
}
