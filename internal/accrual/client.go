// AI-log: written by an agent (Claude) from the owner's design; the owner chose the types, the signatures, the two errors and the rules for the address, the pause and the rounding.

// Package accrual asks the accrual system about orders and saves its answers.
package accrual

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// defaultRetryAfter is the pause after a 429 that does not say how long to wait.
const defaultRetryAfter = 60 * time.Second

// maxRetryAfter keeps one wrong header from stopping the polling for years.
const maxRetryAfter = time.Hour

// ErrNotRegistered means the accrual system does not know the order yet.
var ErrNotRegistered = errors.New("order not registered in the accrual system")

// ErrUnavailable means the accrual system gave no answer or failed with a 5xx.
var ErrUnavailable = errors.New("accrual system unavailable")

// TooManyRequestsError means the accrual system asks for no requests for RetryAfter.
type TooManyRequestsError struct {
	RetryAfter time.Duration
	// Defaulted means the header was missing or not a number.
	Defaulted bool
	// Header is the raw Retry-After value, for the log.
	Header string
}

// Error names the pause the accrual system asked for.
func (e TooManyRequestsError) Error() string {
	return fmt.Sprintf("too many requests to the accrual system, retry after %s", e.RetryAfter)
}

// Order is the accrual system's answer about one order.
type Order struct {
	// Status is the accrual system's own: REGISTERED, PROCESSING, INVALID or PROCESSED.
	Status string
	// Accrual is in hundredths of a point (D5); nil when the answer has no accrual field.
	Accrual *int64
}

// Client asks the accrual system over HTTP.
type Client struct {
	baseURL string
	// user is apart from baseURL, which errors print.
	user *url.Userinfo
	http *http.Client
}

// NewClient returns a Client for the accrual system at address. An address without a scheme gets
// http://; an empty or malformed one is an error, since with it no order would ever get its points.
func NewClient(address string) (*Client, error) {
	if address == "" {
		return nil, errors.New("empty accrual system address")
	}
	// url.Parse cannot tell: it reads localhost:8081 as scheme localhost.
	if !strings.Contains(address, "://") {
		address = fmt.Sprintf("http://%s", address)
	}
	u, err := url.Parse(address)
	if err != nil {
		// url.Error quotes the address as is, password included, so its text is dropped.
		return nil, errors.New("bad accrual system address: not a URL")
	}
	user := u.User
	u.User = nil
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("bad accrual system address %q: want http:// or https:// and a host", u)
	}
	return &Client{baseURL: strings.TrimSuffix(u.String(), "/"), user: user, http: &http.Client{}}, nil
}

// Order asks about the order number. An order the accrual system does not know gives
// ErrNotRegistered, a request over its limit TooManyRequestsError, no answer or a 5xx
// ErrUnavailable.
func (c *Client) Order(ctx context.Context, number string) (Order, error) {
	address := fmt.Sprintf("%s/api/orders/%s", c.baseURL, url.PathEscape(number))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Order{}, fmt.Errorf("build request %s: %w", address, err)
	}
	if c.user != nil {
		password, _ := c.user.Password()
		req.SetBasicAuth(c.user.Username(), password)
	}
	// The client's error already names the method and the URL.
	resp, err := c.http.Do(req)
	if err != nil {
		return Order{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	// Close alone may drop the connection; draining returns it to the pool for the next request.
	defer io.Copy(io.Discard, resp.Body)

	switch {
	case resp.StatusCode == http.StatusOK:
		return decodeOrder(address, resp.Body)
	case resp.StatusCode == http.StatusNoContent:
		return Order{}, ErrNotRegistered
	case resp.StatusCode == http.StatusTooManyRequests:
		pause, defaulted := retryAfter(resp.Header)
		return Order{}, TooManyRequestsError{RetryAfter: pause, Defaulted: defaulted, Header: resp.Header.Get("Retry-After")}
	case resp.StatusCode >= http.StatusInternalServerError:
		return Order{}, fmt.Errorf("get %s: %w: status %d", address, ErrUnavailable, resp.StatusCode)
	default:
		return Order{}, fmt.Errorf("get %s: status %d", address, resp.StatusCode)
	}
}

func decodeOrder(address string, body io.Reader) (Order, error) {
	var answer struct {
		Status  string   `json:"status"`
		Accrual *float64 `json:"accrual"`
	}
	if err := json.NewDecoder(body).Decode(&answer); err != nil {
		return Order{}, fmt.Errorf("decode %s: %w", address, err)
	}
	order := Order{Status: answer.Status}
	if answer.Accrual != nil {
		if *answer.Accrual < 0 {
			return Order{}, fmt.Errorf("decode %s: negative accrual %v", address, *answer.Accrual)
		}
		// Rounded, not truncated: 0.29*100 is 28.999999999999996 in float64.
		rounded := math.Round(*answer.Accrual * 100)
		// The result of converting a float64 that int64 cannot hold depends on the platform.
		if rounded >= 1<<63 {
			return Order{}, fmt.Errorf("decode %s: accrual %v too large", address, *answer.Accrual)
		}
		hundredths := int64(rounded)
		order.Accrual = &hundredths
	}
	return order, nil
}

// retryAfter reads whole seconds and cuts them at maxRetryAfter. defaulted reports that the header
// gave no number and the pause is defaultRetryAfter.
func retryAfter(h http.Header) (pause time.Duration, defaulted bool) {
	seconds, err := strconv.ParseUint(h.Get("Retry-After"), 10, 64)
	// A number over 64 bits comes back as the largest one, with ErrRange.
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return defaultRetryAfter, true
	}
	return time.Duration(min(seconds, uint64(maxRetryAfter/time.Second))) * time.Second, false
}
