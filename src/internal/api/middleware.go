package api

import (
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
	"net/http"
	"time"
)

// loggingMiddleware gives every API request an id, sent back in X-Request-Id and written on the
// request's log line (decisions/222): the web UI's report carries it, so the failing request is
// found by its id. A caller's own X-Request-Id is kept when it looks like one. A successful GET is a
// debug line: the web UI polls, and at info those lines would push everything else out of the
// rotated log. A change, a refusal or a failure stays at info, a 5xx at warn.
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := r.Header.Get("X-Request-Id")
		if !validRequestID(id) {
			id = logger.NewID()
		}
		w.Header().Set("X-Request-Id", id)

		wrapped := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}

		next.ServeHTTP(wrapped, r)

		duration := time.Since(start)

		event := logger.Logger.Info()
		switch {
		case wrapped.statusCode >= 500:
			event = logger.Logger.Warn()
		case wrapped.statusCode < 400 && (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions):
			event = logger.Logger.Debug()
		}
		event.
			Str("request_id", id).
			Str("method", r.Method).
			Str("path", r.URL.Path).
			Str("remote_addr", r.RemoteAddr).
			Int("status", wrapped.statusCode).
			Dur("duration", duration).
			Msg("HTTP request")
	})
}

// validRequestID accepts an id a caller sent: up to 64 letters, digits, '-' and '_'.
func validRequestID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func jsonMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		next.ServeHTTP(w, r)
	})
}

// Order: JSON → Logging. No CORS: another origin never reads the API (decisions/234).
func ApplyMiddlewares(handler http.Handler) http.Handler {
	return jsonMiddleware(loggingMiddleware(handler))
}
