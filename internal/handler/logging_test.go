// AI-log: written by an agent (Claude) for the ported logging middleware.

package handler_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Ilyuha888/gophermart/internal/handler"
	"github.com/stretchr/testify/assert"
)

func TestWithLogging_ServeHTTP_LogsStatusAndSize(t *testing.T) {
	cases := []struct {
		name  string
		inner http.HandlerFunc
		want  []string
	}{
		{name: "status set explicitly", inner: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte("taken"))
		}, want: []string{"status=409", "size=5", "method=POST", "uri=/api/user/register"}},
		{name: "status left implicit", inner: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("ok"))
		}, want: []string{"status=200", "size=2"}},
		{name: "WriteHeader after Write", inner: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("ok"))
			w.WriteHeader(http.StatusInternalServerError)
		}, want: []string{"status=200", "size=2"}},
		{name: "WriteHeader after Flush", inner: func(w http.ResponseWriter, _ *http.Request) {
			w.(http.Flusher).Flush()
			w.WriteHeader(http.StatusInternalServerError)
		}, want: []string{"status=200", "size=0"}},
		{name: "Write after WriteHeader", inner: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("no"))
		}, want: []string{"status=404", "size=2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			lg := slog.New(slog.NewTextHandler(&buf, nil))
			req := httptest.NewRequest(http.MethodPost, "/api/user/register", nil)

			handler.WithLogging(lg)(tc.inner).ServeHTTP(httptest.NewRecorder(), req)

			for _, w := range tc.want {
				assert.Contains(t, buf.String(), w)
			}
		})
	}
}

func TestWithLogging_ServeHTTP_LogsFirstStatusThroughGzip(t *testing.T) {
	cases := []struct {
		name       string
		inner      http.HandlerFunc
		wantStatus int
		wantLog    string
	}{
		{name: "WriteHeader after Write", inner: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{}"))
			w.WriteHeader(http.StatusInternalServerError)
		}, wantStatus: http.StatusOK, wantLog: "status=200"},
		{name: "WriteHeader after Flush", inner: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.(http.Flusher).Flush()
			w.WriteHeader(http.StatusInternalServerError)
		}, wantStatus: http.StatusOK, wantLog: "status=200"},
		{name: "Write after WriteHeader", inner: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("{}"))
		}, wantStatus: http.StatusNotFound, wantLog: "status=404"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			lg := slog.New(slog.NewTextHandler(&buf, nil))
			req := httptest.NewRequest(http.MethodGet, "/api/user/orders", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()

			handler.WithLogging(lg)(handler.WithGzip(tc.inner)).ServeHTTP(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Result().StatusCode)
			assert.Equal(t, "gzip", rec.Result().Header.Get("Content-Encoding"))
			assert.Contains(t, buf.String(), tc.wantLog)
		})
	}
}
