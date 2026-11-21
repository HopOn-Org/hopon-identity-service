package middleware

import (
	"crypto/rand"
	"log/slog"
	"net/http"
	"time"

	"hopon-identity-service/internal/platform/observability"
)

type loggedResponse struct {
	http.ResponseWriter
	status, bytes int
}

func (w *loggedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *loggedResponse) WriteHeader(status int) {
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *loggedResponse) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(data)
	w.bytes += n
	return n, err
}

// RequestLogging records endpoint metadata only: no query strings, bodies,
// credentials, OTP submissions or response payloads.
func RequestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := rand.Text()
		w.Header().Set("X-Request-ID", id)
		r = r.WithContext(observability.WithRequestID(r.Context(), id))
		writer := &loggedResponse{ResponseWriter: w}
		attrs := []any{"request_id", id, "method", r.Method, "path", r.URL.Path}
		slog.InfoContext(r.Context(), "HTTP request started", attrs...)
		defer func() {
			panicked := recover()
			status := writer.status
			if status == 0 {
				status = http.StatusOK
				if panicked != nil {
					status = http.StatusInternalServerError
				}
			}
			fields := append(attrs, "status", status, "duration_ms", time.Since(start).Milliseconds(), "response_bytes", writer.bytes)
			level := slog.LevelInfo
			if status >= 500 || panicked != nil {
				level = slog.LevelError
			} else if status >= 400 {
				level = slog.LevelWarn
			}
			if panicked != nil {
				fields = append(fields, "panicked", true)
			}
			slog.Log(r.Context(), level, "HTTP request completed", fields...)
			if panicked != nil {
				panic(panicked)
			}
		}()
		next.ServeHTTP(writer, r)
	})
}
