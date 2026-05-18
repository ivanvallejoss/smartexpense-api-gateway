package middleware

import (
	"log/slog"
	"net/http"
	"time"
)

// wrapper to get the status code
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

// Overwritting WriteHEader to get the code
func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

// initialized with 200 by default
func newResponseWriter(w http.ResponseWriter) *responseWriter {
	return &responseWriter{w, http.StatusOK}
}

func LoggingMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		rw := newResponseWriter(w)

		next(rw, r)

		duration := time.Since(start)

		slog.Info("Request processed",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("Status", rw.statusCode),
			slog.Duration("duration", duration),
		)
	}
}
