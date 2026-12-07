// AI-log: written by an agent (Claude) from the owner's design; the owner chose the answers the client must tell apart and the address rules.

package accrual

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := NewClient(srv.URL)
	require.NoError(t, err)
	return c
}

func TestNewClient_Address_GetsBaseURL(t *testing.T) {
	tests := []struct {
		name    string
		address string
		want    string
	}{
		{name: "no scheme", address: "localhost:8081", want: "http://localhost:8081"},
		{name: "no scheme and no port", address: "localhost", want: "http://localhost"},
		{name: "http kept", address: "http://localhost:8081", want: "http://localhost:8081"},
		{name: "https kept", address: "https://accrual.example", want: "https://accrual.example"},
		{name: "trailing slash dropped", address: "localhost:8081/", want: "http://localhost:8081"},
		{name: "IPv6 host", address: "http://[::1]:8081", want: "http://[::1]:8081"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := NewClient(tt.address)

			require.NoError(t, err)
			assert.Equal(t, tt.want, c.baseURL)
		})
	}
}

func TestNewClient_EmptyAddress_Fails(t *testing.T) {
	c, err := NewClient("")

	assert.Error(t, err)
	assert.Nil(t, c)
}

func TestNewClient_MalformedAddress_Fails(t *testing.T) {
	tests := []struct {
		name    string
		address string
	}{
		{name: "misspelled scheme", address: "htp://localhost:8081"},
		{name: "other scheme", address: "ftp://localhost:8081"},
		{name: "scheme without a host", address: "http://"},
		{name: "slash only", address: "/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := NewClient(tt.address)

			assert.ErrorContains(t, err, tt.address)
			assert.Nil(t, c)
		})
	}
}

func TestNewClient_NotURL_FailsWithoutAddress(t *testing.T) {
	tests := []struct {
		name    string
		address string
	}{
		{name: "host without a scheme name", address: "://user:secretpw@x"},
		{name: "leading space", address: " http://user:secretpw@localhost:8081"},
		{name: "space in the host", address: "http://user:secretpw@local host:8081"},
		{name: "letter in the port", address: "http://user:secretpw@localhost:80a81"},
		{name: "letter in the port, no scheme", address: "user:secretpw@localhost:80a81"},
		{name: "bad escape in the password", address: "http://user:secretpw%zz@localhost"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := NewClient(tt.address)

			assert.EqualError(t, err, "bad accrual system address: not a URL")
			assert.Nil(t, c)
		})
	}
}

func TestNewClient_MalformedAddress_HidesCredentials(t *testing.T) {
	tests := []struct {
		name    string
		address string
	}{
		{name: "user and password", address: "ftp://user:secretpw@h"},
		{name: "user only", address: "ftp://secretuser@h"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := NewClient(tt.address)

			assert.EqualError(t, err, `bad accrual system address "ftp://h": want http:// or https:// and a host`)
			assert.Nil(t, c)
		})
	}
}

func TestClient_Order_SendsCredentialsOfAddress(t *testing.T) {
	var user, password string
	var ok bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok = r.BasicAuth()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient(strings.Replace(srv.URL, "://", "://us%40er:secret%3Apw@", 1))
	require.NoError(t, err)

	_, err = c.Order(t.Context(), "1")

	require.ErrorIs(t, err, ErrNotRegistered)
	assert.True(t, ok)
	assert.Equal(t, "us@er", user)
	assert.Equal(t, "secret:pw", password)
}

func TestClient_Order_FailureHidesCredentials(t *testing.T) {
	answers := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{name: "no answer", handler: func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }},
		{name: "500", handler: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }},
		{name: "404", handler: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }},
		{name: "200 without JSON", handler: func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "oops") }},
	}
	for _, userinfo := range []string{"user:secretpw", "secretuser"} {
		for _, tt := range answers {
			t.Run(fmt.Sprintf("%s for %s", tt.name, userinfo), func(t *testing.T) {
				srv := httptest.NewServer(tt.handler)
				t.Cleanup(srv.Close)
				c, err := NewClient(strings.Replace(srv.URL, "://", fmt.Sprintf("://%s@", userinfo), 1))
				require.NoError(t, err)

				_, err = c.Order(t.Context(), "1")

				require.Error(t, err)
				assert.ErrorContains(t, err, "/api/orders/1")
				assert.NotContains(t, err.Error(), "secret")
			})
		}
	}
}

func TestClient_Order_AsksByNumber(t *testing.T) {
	tests := []struct {
		name   string
		number string
		want   string
	}{
		{name: "digits", number: "12345678903", want: "/api/orders/12345678903"},
		{name: "slash and question mark escaped", number: "1/2?3", want: "/api/orders/1%2F2%3F3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var method, uri string
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				method, uri = r.Method, r.RequestURI
				w.WriteHeader(http.StatusNoContent)
			})

			_, err := c.Order(t.Context(), tt.number)

			require.ErrorIs(t, err, ErrNotRegistered)
			assert.Equal(t, http.MethodGet, method)
			assert.Equal(t, tt.want, uri)
		})
	}
}

func TestClient_Order_DecodesAnswer(t *testing.T) {
	tests := []struct {
		name string
		body string
		want Order
	}{
		{name: "processed with accrual", body: `{"order":"1","status":"PROCESSED","accrual":500}`, want: Order{Status: "PROCESSED", Accrual: new(int64(50000))}},
		{name: "fraction", body: `{"order":"1","status":"PROCESSED","accrual":729.98}`, want: Order{Status: "PROCESSED", Accrual: new(int64(72998))}},
		{name: "float product below the hundredth", body: `{"order":"1","status":"PROCESSED","accrual":0.29}`, want: Order{Status: "PROCESSED", Accrual: new(int64(29))}},
		{name: "zero accrual is not no accrual", body: `{"order":"1","status":"PROCESSED","accrual":0}`, want: Order{Status: "PROCESSED", Accrual: new(int64(0))}},
		{name: "largest accrual that fits", body: `{"order":"1","status":"PROCESSED","accrual":92233720368547744}`, want: Order{Status: "PROCESSED", Accrual: new(int64(9223372036854774784))}},
		{name: "no accrual field", body: `{"order":"1","status":"REGISTERED"}`, want: Order{Status: "REGISTERED"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, tt.body)
			})

			got, err := c.Order(t.Context(), "1")

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestClient_Order_TooManyRequestsCarriesPause(t *testing.T) {
	tests := []struct {
		name          string
		retryAfter    string
		want          time.Duration
		wantDefaulted bool
	}{
		{name: "seconds", retryAfter: "7", want: 7 * time.Second},
		{name: "thirty seconds", retryAfter: "30", want: 30 * time.Second},
		{name: "zero", retryAfter: "0", want: 0},
		{name: "no header", retryAfter: "", want: time.Minute, wantDefaulted: true},
		{name: "not a number", retryAfter: "soon", want: time.Minute, wantDefaulted: true},
		{name: "letters", retryAfter: "abc", want: time.Minute, wantDefaulted: true},
		{name: "negative", retryAfter: "-5", want: time.Minute, wantDefaulted: true},
		{name: "date", retryAfter: "Wed, 21 Oct 2026 07:28:00 GMT", want: time.Minute, wantDefaulted: true},
		{name: "an hour", retryAfter: "3600", want: time.Hour},
		{name: "over an hour", retryAfter: "3601", want: time.Hour},
		{name: "largest 32-bit number", retryAfter: "4294967295", want: time.Hour},
		{name: "longer than a Duration holds", retryAfter: "9999999999999", want: time.Hour},
		{name: "over 64 bits", retryAfter: "99999999999999999999", want: time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				if tt.retryAfter != "" {
					w.Header().Set("Retry-After", tt.retryAfter)
				}
				w.WriteHeader(http.StatusTooManyRequests)
				fmt.Fprint(w, "No more than 10 requests per minute allowed")
			})

			_, err := c.Order(t.Context(), "1")

			var tooMany TooManyRequestsError
			require.ErrorAs(t, err, &tooMany)
			assert.Equal(t, tt.want, tooMany.RetryAfter)
			assert.Equal(t, tt.wantDefaulted, tooMany.Defaulted)
			assert.Equal(t, tt.retryAfter, tooMany.Header)
		})
	}
}

func TestClient_Order_BadAnswerFails(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "500", status: http.StatusInternalServerError},
		{name: "200 without JSON", status: http.StatusOK, body: "oops"},
		{name: "200 with no body", status: http.StatusOK},
		{name: "negative accrual", status: http.StatusOK, body: `{"order":"1","status":"PROCESSED","accrual":-5}`},
		{name: "smallest accrual that does not fit", status: http.StatusOK, body: `{"order":"1","status":"PROCESSED","accrual":92233720368547760}`},
		{name: "accrual 1e17", status: http.StatusOK, body: `{"order":"1","status":"PROCESSED","accrual":1e17}`},
		{name: "accrual 1e300", status: http.StatusOK, body: `{"order":"1","status":"PROCESSED","accrual":1e300}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			})

			_, err := c.Order(t.Context(), "1")

			require.Error(t, err)
			assert.NotErrorIs(t, err, ErrNotRegistered)
			var tooMany TooManyRequestsError
			assert.NotErrorAs(t, err, &tooMany)
		})
	}
}

func TestClient_Order_NoServerFails(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	c, err := NewClient(srv.URL)
	require.NoError(t, err)
	srv.Close()

	_, err = c.Order(t.Context(), "1")

	assert.ErrorIs(t, err, ErrUnavailable)
	assert.ErrorIs(t, err, syscall.ECONNREFUSED)
}

func TestClient_Order_OnlyServerErrorIsUnavailable(t *testing.T) {
	tests := []struct {
		name   string
		status int
		want   bool
	}{
		{name: "500", status: http.StatusInternalServerError, want: true},
		{name: "503", status: http.StatusServiceUnavailable, want: true},
		{name: "499", status: 499},
		{name: "404", status: http.StatusNotFound},
		{name: "200 without JSON", status: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tt.status) })

			_, err := c.Order(t.Context(), "1")

			require.Error(t, err)
			assert.Equal(t, tt.want, errors.Is(err, ErrUnavailable), "%v", err)
		})
	}
}

func TestClient_Order_DoneContextCutsRequest(t *testing.T) {
	arrived := make(chan struct{})
	c := newTestClient(t, func(_ http.ResponseWriter, r *http.Request) {
		close(arrived)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		<-arrived
		cancel()
	}()

	_, err := c.Order(ctx, "1")

	assert.ErrorIs(t, err, context.Canceled)
}
