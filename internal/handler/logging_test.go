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
