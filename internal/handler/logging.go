// AI-log: ported by an agent (Claude) from the owner's metrics-alerting logging middleware; the owner wrote the original.

package handler

import (
	"log/slog"
	"net/http"
	"time"
)

type loggingResponseWriter struct {
	w      http.ResponseWriter
	status int
	size   int
	// wrote means the status line is sent: net/http ignores a later WriteHeader, so the log must too.
	wrote bool
}

var (
	_ http.ResponseWriter = (*loggingResponseWriter)(nil)
	_ http.Flusher        = (*loggingResponseWriter)(nil)
)

func (lw *loggingResponseWriter) Header() http.Header {
	return lw.w.Header()
}

func (lw *loggingResponseWriter) Write(b []byte) (int, error) {
	lw.wrote = true
	n, err := lw.w.Write(b)
	lw.size += n
	return n, err
}

func (lw *loggingResponseWriter) WriteHeader(code int) {
	if !lw.wrote {
		lw.status = code
		lw.wrote = true
	}
	lw.w.WriteHeader(code)
}

// Flush sends the response so far, when the writer underneath can.
func (lw *loggingResponseWriter) Flush() {
	lw.wrote = true
	if f, ok := lw.w.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the writer underneath.
func (lw *loggingResponseWriter) Unwrap() http.ResponseWriter {
	return lw.w
}

// WithLogging logs every request with its method, URI, duration, status and answer size.
func WithLogging(lg *slog.Logger) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			// A handler that never calls WriteHeader gets 200 from the original writer, so this one never hears it.
			lw := &loggingResponseWriter{w: w, status: http.StatusOK}

			h.ServeHTTP(lw, r)

			lg.Info("request",
				"uri", r.RequestURI,
				"method", r.Method,
				"duration", time.Since(start),
				"status", lw.status,
				"size", lw.size,
			)
		})
	}
}
