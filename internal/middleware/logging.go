package middleware

import (
	"log/slog"
	"net/http"
	"time"
)

// wrapper para capturar el status code
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

// Sobreescribimos WriteHeader para capturar el codigo
func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

// inicializamos con 200 por defecto
func newResponseWriter(w http.ResponseWriter) *responseWriter {
	return &responseWriter{w, http.StatusOK}
}

func LoggingMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		inicio := time.Now()

		rw := newResponseWriter(w)

		next(rw, r)

		duracion := time.Since(inicio)

		slog.Info("Peticion procesada",
			slog.String("metodo", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("Status", rw.statusCode),
			slog.Duration("duracion", duracion),
		)
	}
}
