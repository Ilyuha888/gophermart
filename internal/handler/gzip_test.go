// AI-log: ported by an agent (Claude) from the owner's metrics-alerting gzip tests, cut to JSON, plus the router cases.

package handler_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Ilyuha888/gophermart/internal/handler"
	"github.com/Ilyuha888/gophermart/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gzipString(t *testing.T, s string) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, err := io.WriteString(zw, s)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func gunzipString(t *testing.T, b []byte) string {
	t.Helper()

	zr, err := gzip.NewReader(bytes.NewReader(b))
	require.NoError(t, err)
	out, err := io.ReadAll(zr)
	require.NoError(t, err)
	return string(out)
}

// readBody is given rec.Result(), never rec.Header(): the recorder's live map also shows headers
// set after WriteHeader, which never reach the client.
func readBody(t *testing.T, res *http.Response) []byte {
	t.Helper()

	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return body
}

func TestWithGzip_ServeHTTP_CompressesOnlyJSONForGzipClients(t *testing.T) {
	const jsonBody = `{"current":500.5,"withdrawn":42}`
	writeJSON := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, jsonBody)
	}
	tests := []struct {
		name           string
		acceptEncoding []string
		inner          http.HandlerFunc
		wantStatus     int
		wantGzip       bool
		wantBody       string
	}{
		{
			name:           "json loses the handler's Content-Length",
			acceptEncoding: []string{"gzip"},
			inner: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Length", strconv.Itoa(len(jsonBody)))
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, jsonBody)
			},
			wantStatus: http.StatusOK,
			wantGzip:   true,
			wantBody:   jsonBody,
		},
		{
			name:           "json with charset",
			acceptEncoding: []string{"gzip"},
			inner: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				_, _ = io.WriteString(w, jsonBody)
			},
			wantStatus: http.StatusOK,
			wantGzip:   true,
			wantBody:   jsonBody,
		},
		{
			name:           "handler that writes twice without WriteHeader",
			acceptEncoding: []string{"gzip"},
			inner: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"a":`)
				_, _ = io.WriteString(w, `1}`)
			},
			wantStatus: http.StatusOK,
			wantGzip:   true,
			wantBody:   `{"a":1}`,
		},
		{
			name:           "status set by the handler is kept",
			acceptEncoding: []string{"gzip"},
			inner: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, jsonBody)
			},
			wantStatus: http.StatusCreated,
			wantGzip:   true,
			wantBody:   jsonBody,
		},
		{
			name:           "gzip in the second header line, upper case, with q",
			acceptEncoding: []string{"br", "deflate, GZIP;q=0.5"},
			inner:          writeJSON,
			wantStatus:     http.StatusOK,
			wantGzip:       true,
			wantBody:       jsonBody,
		},
		{
			name:           "text/html stays plain",
			acceptEncoding: []string{"gzip"},
			inner: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = io.WriteString(w, "<p>hi</p>")
			},
			wantStatus: http.StatusOK,
			wantBody:   "<p>hi</p>",
		},
		{
			name:           "http.Error stays plain",
			acceptEncoding: []string{"gzip"},
			inner: func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "bad request", http.StatusBadRequest)
			},
			wantStatus: http.StatusBadRequest,
			wantBody:   "bad request\n",
		},
		{
			name:       "no Accept-Encoding",
			inner:      writeJSON,
			wantStatus: http.StatusOK,
			wantBody:   jsonBody,
		},
		{
			name:           "client accepts br only",
			acceptEncoding: []string{"br"},
			inner:          writeJSON,
			wantStatus:     http.StatusOK,
			wantBody:       jsonBody,
		},
		{
			name:           "gzip refused with q=0",
			acceptEncoding: []string{"gzip;q=0"},
			inner:          writeJSON,
			wantStatus:     http.StatusOK,
			wantBody:       jsonBody,
		},
		{
			name:           "gzip refused with Q=0.000 after a space",
			acceptEncoding: []string{"br, gzip; Q=0.000"},
			inner:          writeJSON,
			wantStatus:     http.StatusOK,
			wantBody:       jsonBody,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			for _, v := range tt.acceptEncoding {
				req.Header.Add("Accept-Encoding", v)
			}
			rec := httptest.NewRecorder()

			handler.WithGzip(tt.inner).ServeHTTP(rec, req)

			res := rec.Result()
			defer res.Body.Close()
			body := readBody(t, res)
			assert.Equal(t, tt.wantStatus, res.StatusCode)
			assert.Equal(t, "Accept-Encoding", res.Header.Get("Vary"))
			if !tt.wantGzip {
				assert.Empty(t, res.Header.Get("Content-Encoding"))
				assert.Equal(t, tt.wantBody, string(body))
				return
			}
			assert.Equal(t, "gzip", res.Header.Get("Content-Encoding"))
			assert.Empty(t, res.Header.Get("Content-Length"))
			assert.Equal(t, tt.wantBody, gunzipString(t, body))
		})
	}
}

func TestWithGzip_ServeHTTP_AcceptsOnlyGzipAndIdentityBodies(t *testing.T) {
	tests := []struct {
		name               string
		contentEncoding    string
		body               []byte
		wantStatus         int
		wantBody           string
		wantAcceptEncoding string
	}{
		{
			name:            "gzip body reaches the handler decoded",
			contentEncoding: "gzip",
			body:            gzipString(t, "payload"),
			wantStatus:      http.StatusOK,
			wantBody:        "payload",
		},
		{
			name:            "coding name in upper case",
			contentEncoding: "GZIP",
			body:            gzipString(t, "payload"),
			wantStatus:      http.StatusOK,
			wantBody:        "payload",
		},
		{
			name:            "identity body passes as is",
			contentEncoding: "identity",
			body:            []byte("payload"),
			wantStatus:      http.StatusOK,
			wantBody:        "payload",
		},
		{
			name:       "body without Content-Encoding passes as is",
			body:       []byte("payload"),
			wantStatus: http.StatusOK,
			wantBody:   "payload",
		},
		{
			name:            "broken gzip is 400",
			contentEncoding: "gzip",
			body:            []byte("payload"),
			wantStatus:      http.StatusBadRequest,
			wantBody:        "body is not valid gzip: unexpected EOF\n",
		},
		{
			name:               "br is 415 and the answer names gzip",
			contentEncoding:    "br",
			body:               []byte("payload"),
			wantStatus:         http.StatusUnsupportedMediaType,
			wantBody:           "unsupported Content-Encoding: br\n",
			wantAcceptEncoding: "gzip",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, err := io.Copy(w, r.Body)
				assert.NoError(t, err)
			})
			req := httptest.NewRequest(http.MethodPost, ordersPath, bytes.NewReader(tt.body))
			req.Header.Set("Content-Encoding", tt.contentEncoding)
			rec := httptest.NewRecorder()

			handler.WithGzip(echo).ServeHTTP(rec, req)

			res := rec.Result()
			defer res.Body.Close()
			body := readBody(t, res)
			assert.Equal(t, tt.wantStatus, res.StatusCode)
			assert.Equal(t, tt.wantBody, string(body))
			assert.Equal(t, "Accept-Encoding", res.Header.Get("Vary"))
			assert.Equal(t, tt.wantAcceptEncoding, res.Header.Get("Accept-Encoding"))
		})
	}
}

func TestRouter_Gzip_ReachesEveryRoute(t *testing.T) {
	const credentials = `{"login":"ann","password":"pw"}`
	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantAuth   fakeAuth
		wantNumber string
		wantOrder  string
		wantSum    int64
		wantJSON   string
	}{
		{
			name: "register", method: http.MethodPost, path: "/api/user/register", body: credentials,
			wantStatus: http.StatusOK, wantAuth: fakeAuth{login: "ann", password: "pw"},
		},
		{
			name: "login", method: http.MethodPost, path: "/api/user/login", body: credentials,
			wantStatus: http.StatusOK, wantAuth: fakeAuth{login: "ann", password: "pw"},
		},
		{
			name: "upload order", method: http.MethodPost, path: ordersPath, body: "12345678903",
			wantStatus: http.StatusAccepted, wantNumber: "12345678903",
		},
		{
			name: "list orders", method: http.MethodGet, path: ordersPath, wantStatus: http.StatusOK,
			wantJSON: `[{"number":"12345678903","status":"NEW","uploaded_at":"0001-01-01T00:00:00Z"}]`,
		},
		{
			name: "balance", method: http.MethodGet, path: balancePath, wantStatus: http.StatusOK,
			wantJSON: `{"current":500.5,"withdrawn":42}`,
		},
		{
			name: "withdraw", method: http.MethodPost, path: withdrawPath, body: `{"order":"2377225624","sum":751}`,
			wantStatus: http.StatusOK, wantOrder: "2377225624", wantSum: 75100,
		},
		{
			name: "list withdrawals", method: http.MethodGet, path: withdrawalsPath, wantStatus: http.StatusOK,
			wantJSON: `[{"order":"2377225624","sum":42,"processed_at":"0001-01-01T00:00:00Z"}]`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth := &fakeAuth{token: "tok", userID: 7}
			orders := &fakeOrders{orders: []storage.Order{{Number: "12345678903", Status: "NEW"}}}
			balance := &fakeBalance{
				balance:     storage.Balance{Current: 50050, Withdrawn: 4200},
				withdrawals: []storage.Withdrawal{{Order: "2377225624", Sum: 4200}},
			}
			req := httptest.NewRequest(tt.method, tt.path, bytes.NewReader(gzipString(t, tt.body)))
			req.Header.Set("Content-Encoding", "gzip")
			req.Header.Set("Accept-Encoding", "gzip")
			req.AddCookie(&http.Cookie{Name: "token", Value: "tok"})
			rec := httptest.NewRecorder()

			handler.NewRouter(auth, orders, balance, discardLogger).ServeHTTP(rec, req)

			res := rec.Result()
			defer res.Body.Close()
			body := readBody(t, res)
			require.Equal(t, tt.wantStatus, res.StatusCode)
			assert.Equal(t, tt.wantAuth.login, auth.login)
			assert.Equal(t, tt.wantAuth.password, auth.password)
			assert.Equal(t, tt.wantNumber, orders.number)
			assert.Equal(t, tt.wantOrder, balance.order)
			assert.Equal(t, tt.wantSum, balance.sum)
			if tt.wantJSON == "" {
				assert.Empty(t, res.Header.Get("Content-Encoding"))
				assert.Empty(t, body)
				return
			}
			assert.Equal(t, "gzip", res.Header.Get("Content-Encoding"))
			assert.JSONEq(t, tt.wantJSON, gunzipString(t, body))
		})
	}
}

func TestRouter_Gzip_LeavesOtherAnswersPlain(t *testing.T) {
	tests := []struct {
		name       string
		token      string
		path       string
		wantStatus int
		wantBody   string
	}{
		{name: "204 has no body", token: "tok", path: ordersPath, wantStatus: http.StatusNoContent},
		{name: "401", token: "other", path: ordersPath, wantStatus: http.StatusUnauthorized, wantBody: "bad token: fakeAuth: unknown token\n"},
		{name: "404 from chi", token: "tok", path: "/nope", wantStatus: http.StatusNotFound, wantBody: "404 page not found\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			req.AddCookie(&http.Cookie{Name: "token", Value: tt.token})
			rec := httptest.NewRecorder()

			handler.NewRouter(&fakeAuth{token: "tok"}, &fakeOrders{}, &fakeBalance{}, discardLogger).ServeHTTP(rec, req)

			res := rec.Result()
			defer res.Body.Close()
			body := readBody(t, res)
			assert.Equal(t, tt.wantStatus, res.StatusCode)
			assert.Empty(t, res.Header.Get("Content-Encoding"))
			assert.Equal(t, tt.wantBody, string(body))
		})
	}
}

func TestRouter_Gzip_LogShowsCompressedSize(t *testing.T) {
	var buf bytes.Buffer
	lg := slog.New(slog.NewJSONHandler(&buf, nil))
	req := httptest.NewRequest(http.MethodGet, balancePath, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.AddCookie(&http.Cookie{Name: "token", Value: "tok"})
	rec := httptest.NewRecorder()

	handler.NewRouter(&fakeAuth{token: "tok"}, &fakeOrders{}, &fakeBalance{}, lg).ServeHTTP(rec, req)

	res := rec.Result()
	defer res.Body.Close()
	body := readBody(t, res)
	require.NotEqual(t, len(gunzipString(t, body)), len(body), "the sizes must differ for the check to mean anything")
	var entry map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
	assert.EqualValues(t, len(body), entry["size"])
}

func TestRouter_Gzip_BadBodyIsLoggedAndNotPassedOn(t *testing.T) {
	// A gzip stream ends with its checksum, so a cut one is found only when the handler reads to the end.
	whole := gzipString(t, "12345678903")
	tests := []struct {
		name            string
		contentEncoding string
		body            []byte
		wantStatus      int
		wantBody        string
	}{
		{name: "broken gzip", contentEncoding: "gzip", body: []byte("payload"), wantStatus: http.StatusBadRequest, wantBody: "body is not valid gzip: unexpected EOF\n"},
		{name: "gzip without its checksum", contentEncoding: "gzip", body: whole[:len(whole)-8], wantStatus: http.StatusBadRequest, wantBody: "read body: unexpected EOF\n"},
		{name: "br", contentEncoding: "br", body: []byte("payload"), wantStatus: http.StatusUnsupportedMediaType, wantBody: "unsupported Content-Encoding: br\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			lg := slog.New(slog.NewJSONHandler(&buf, nil))
			orders := &fakeOrders{}
			req := httptest.NewRequest(http.MethodPost, ordersPath, bytes.NewReader(tt.body))
			req.Header.Set("Content-Encoding", tt.contentEncoding)
			req.AddCookie(&http.Cookie{Name: "token", Value: "tok"})
			rec := httptest.NewRecorder()

			handler.NewRouter(&fakeAuth{token: "tok"}, orders, &fakeBalance{}, lg).ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantBody, rec.Body.String())
			assert.False(t, orders.called)
			var entry map[string]any
			require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
			assert.Equal(t, ordersPath, entry["uri"])
			assert.EqualValues(t, tt.wantStatus, entry["status"])
		})
	}
}

func TestWithGzip_Flush_SendsBodySoFar(t *testing.T) {
	const first, second = `{"a":`, `1}`
	tests := []struct {
		name     string
		gzip     bool
		flush    func(w http.ResponseWriter) error
		wantGzip bool
	}{
		{name: "gzip client, Flusher", gzip: true, flush: func(w http.ResponseWriter) error {
			w.(http.Flusher).Flush()
			return nil
		}, wantGzip: true},
		{name: "gzip client, ResponseController", gzip: true, flush: func(w http.ResponseWriter) error {
			return http.NewResponseController(w).Flush()
		}, wantGzip: true},
		{name: "plain client, Flusher", flush: func(w http.ResponseWriter) error {
			w.(http.Flusher).Flush()
			return nil
		}},
		{name: "plain client, ResponseController", flush: func(w http.ResponseWriter) error {
			return http.NewResponseController(w).Flush()
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			rec := httptest.NewRecorder()
			var sent []byte
			inner := func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, first)
				assert.NoError(t, tt.flush(w))
				sent = bytes.Clone(rec.Body.Bytes())
				_, _ = io.WriteString(w, second)
			}
			req := httptest.NewRequest(http.MethodGet, ordersPath, nil)
			if tt.gzip {
				req.Header.Set("Accept-Encoding", "gzip")
			}

			handler.WithLogging(slog.New(slog.NewTextHandler(&logs, nil)))(handler.WithGzip(http.HandlerFunc(inner))).ServeHTTP(rec, req)

			res := rec.Result()
			defer res.Body.Close()
			body := readBody(t, res)
			assert.True(t, rec.Flushed)
			assert.Contains(t, logs.String(), "status=200")
			if !tt.wantGzip {
				assert.Empty(t, res.Header.Get("Content-Encoding"))
				assert.Equal(t, first, string(sent))
				assert.Equal(t, first+second, string(body))
				return
			}
			assert.Equal(t, "gzip", res.Header.Get("Content-Encoding"))
			zr, err := gzip.NewReader(bytes.NewReader(sent))
			require.NoError(t, err)
			got := make([]byte, len(first))
			_, err = io.ReadFull(zr, got)
			require.NoError(t, err, "what the flush sent does not decode to the first part")
			assert.Equal(t, first, string(got))
			assert.Equal(t, first+second, gunzipString(t, body))
		})
	}
}

func TestWithGzip_ResponseController_ReachesConnection(t *testing.T) {
	tests := []struct {
		name           string
		acceptEncoding string
		wantGzip       bool
	}{
		{name: "gzip client", acceptEncoding: "gzip", wantGzip: true},
		{name: "plain client", acceptEncoding: "identity"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var deadlineErr, flushErr error
			inner := func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"a":`)
				rc := http.NewResponseController(w)
				deadlineErr = rc.SetWriteDeadline(time.Now().Add(time.Minute))
				flushErr = rc.Flush()
				_, _ = io.WriteString(w, `1}`)
			}
			srv := httptest.NewServer(handler.WithLogging(slog.New(slog.DiscardHandler))(handler.WithGzip(http.HandlerFunc(inner))))
			defer srv.Close()
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
			require.NoError(t, err)
			req.Header.Set("Accept-Encoding", tt.acceptEncoding)

			res, err := http.DefaultTransport.RoundTrip(req)
			require.NoError(t, err)
			defer res.Body.Close()
			body := readBody(t, res)
			srv.Close()

			assert.NoError(t, deadlineErr)
			assert.NoError(t, flushErr)
			if !tt.wantGzip {
				assert.Empty(t, res.Header.Get("Content-Encoding"))
				assert.Equal(t, `{"a":1}`, string(body))
				return
			}
			assert.Equal(t, "gzip", res.Header.Get("Content-Encoding"))
			assert.Equal(t, `{"a":1}`, gunzipString(t, body))
		})
	}
}

func TestWithGzip_Flush_BeforeFirstWriteKeepsEncoding(t *testing.T) {
	tests := []struct {
		name           string
		acceptEncoding string
		flush          func(w http.ResponseWriter) error
		wantGzip       bool
	}{
		{name: "gzip client, Flusher", acceptEncoding: "gzip", flush: func(w http.ResponseWriter) error {
			w.(http.Flusher).Flush()
			return nil
		}, wantGzip: true},
		{name: "gzip client, ResponseController", acceptEncoding: "gzip", flush: func(w http.ResponseWriter) error {
			return http.NewResponseController(w).Flush()
		}, wantGzip: true},
		{name: "plain client, Flusher", acceptEncoding: "identity", flush: func(w http.ResponseWriter) error {
			w.(http.Flusher).Flush()
			return nil
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs, serverLog bytes.Buffer
			inner := func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				assert.NoError(t, tt.flush(w))
				_, _ = io.WriteString(w, `{"a":1}`)
			}
			srv := httptest.NewUnstartedServer(handler.WithLogging(slog.New(slog.NewTextHandler(&logs, nil)))(handler.WithGzip(http.HandlerFunc(inner))))
			srv.Config.ErrorLog = log.New(&serverLog, "", 0)
			srv.Start()
			defer srv.Close()
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
			require.NoError(t, err)
			req.Header.Set("Accept-Encoding", tt.acceptEncoding)

			res, err := http.DefaultTransport.RoundTrip(req)
			require.NoError(t, err)
			defer res.Body.Close()
			body := readBody(t, res)
			srv.Close()

			assert.Equal(t, http.StatusOK, res.StatusCode)
			assert.Empty(t, serverLog.String())
			assert.Contains(t, logs.String(), "status=200")
			if !tt.wantGzip {
				assert.Empty(t, res.Header.Get("Content-Encoding"))
				assert.Equal(t, `{"a":1}`, string(body))
				return
			}
			assert.Equal(t, "gzip", res.Header.Get("Content-Encoding"))
			assert.Equal(t, `{"a":1}`, gunzipString(t, body))
		})
	}
}
