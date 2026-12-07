// AI-log: written by an agent (Claude) from the owner's design; the owner chose the rules the cases check: the mapping, the shared pause and the stop.

package accrual

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type update struct {
	number, status string
	accrual        *int64
}

// fakeStore answers the n-th PendingOrders with ticks[n], then with nothing.
type fakeStore struct {
	ticks      [][]string
	pendingErr error // the first PendingOrders only
	updateErr  error

	mu      sync.Mutex
	asked   int
	updates []update
}

func (f *fakeStore) PendingOrders(context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	if f.asked == 1 && f.pendingErr != nil {
		return nil, f.pendingErr
	}
	if f.asked > len(f.ticks) {
		return nil, nil
	}
	return f.ticks[f.asked-1], nil
}

func (f *fakeStore) UpdateOrder(ctx context.Context, number, status string, accrual *int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.updateErr != nil {
		return f.updateErr
	}
	f.updates = append(f.updates, update{number, status, accrual})
	return nil
}

type request struct {
	number string
	at     time.Duration // since the source was made
}

// fakeSource records every request, then answers with answer.
type fakeSource struct {
	answer func(ctx context.Context, number string) (Order, error)
	start  time.Time

	mu       sync.Mutex
	requests []request
}

func newFakeSource(answer func(ctx context.Context, number string) (Order, error)) *fakeSource {
	return &fakeSource{answer: answer, start: time.Now()}
}

func (f *fakeSource) Order(ctx context.Context, number string) (Order, error) {
	f.mu.Lock()
	f.requests = append(f.requests, request{number, time.Since(f.start)})
	f.mu.Unlock()
	return f.answer(ctx, number)
}

func processed(context.Context, string) (Order, error) {
	return Order{Status: "PROCESSED", Accrual: new(int64(50050))}, nil
}

// after answers like answer, but later, or with the context's error if that ends first, as an HTTP
// request does.
func after(d time.Duration, answer func(context.Context, string) (Order, error)) func(context.Context, string) (Order, error) {
	return func(ctx context.Context, number string) (Order, error) {
		select {
		case <-ctx.Done():
			return Order{}, ctx.Err()
		case <-time.After(d):
			return answer(ctx, number)
		}
	}
}

// firstThenProcessed gives the first request the answer and every later one a final status.
func firstThenProcessed(o Order, err error) func(context.Context, string) (Order, error) {
	first := true
	return func(ctx context.Context, number string) (Order, error) {
		if first {
			first = false
			return o, err
		}
		return processed(ctx, number)
	}
}

// runPoller polls every second and cancels the poller's context after d. It returns the log and
// how long Run took.
func runPoller(t *testing.T, src OrderSource, st OrderStore, workers int, d time.Duration) (string, time.Duration) {
	t.Helper()
	var logs bytes.Buffer
	p, err := NewPoller(src, st, Config{Interval: time.Second, Workers: workers}, slog.New(slog.NewTextHandler(&logs, nil)))
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), d)
	defer cancel()
	start := time.Now()
	p.Run(ctx)
	return logs.String(), time.Since(start)
}

func TestNewPoller_BadConfig_Fails(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{name: "zero interval", cfg: Config{Workers: 1}},
		{name: "negative interval", cfg: Config{Interval: -time.Second, Workers: 1}},
		{name: "zero workers", cfg: Config{Interval: time.Second}},
		{name: "negative workers", cfg: Config{Interval: time.Second, Workers: -1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewPoller(newFakeSource(processed), &fakeStore{}, tt.cfg, slog.New(slog.DiscardHandler))

			assert.Error(t, err)
			assert.Nil(t, p)
		})
	}
}

func TestPoller_Run_SavesMappedAnswer(t *testing.T) {
	tests := []struct {
		name   string
		answer Order
		want   update
	}{
		{name: "registered", answer: Order{Status: "REGISTERED"}, want: update{"1", "PROCESSING", nil}},
		{name: "processing", answer: Order{Status: "PROCESSING"}, want: update{"1", "PROCESSING", nil}},
		{name: "invalid", answer: Order{Status: "INVALID"}, want: update{"1", "INVALID", nil}},
		{name: "processed with accrual", answer: Order{Status: "PROCESSED", Accrual: new(int64(50050))}, want: update{"1", "PROCESSED", new(int64(50050))}},
		{name: "processed without accrual", answer: Order{Status: "PROCESSED"}, want: update{"1", "PROCESSED", nil}},
		{name: "accrual before the final status is not saved", answer: Order{Status: "PROCESSING", Accrual: new(int64(50050))}, want: update{"1", "PROCESSING", nil}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				st := &fakeStore{ticks: [][]string{{"1"}}}
				src := newFakeSource(func(context.Context, string) (Order, error) { return tt.answer, nil })

				runPoller(t, src, st, 1, 1500*time.Millisecond)

				assert.Equal(t, []update{tt.want}, st.updates)
			})
		})
	}
}

func TestPoller_Run_NoUsableAnswerAsksNextTick(t *testing.T) {
	tests := []struct {
		name    string
		answer  Order
		err     error
		wantLog string
	}{
		{name: "not registered yet", err: ErrNotRegistered},
		{name: "failed request", err: errors.New("status 404"), wantLog: "status 404"},
		{name: "unknown status", answer: Order{Status: "DONE", Accrual: new(int64(1))}, wantLog: "DONE"},
		{name: "empty status", answer: Order{}, wantLog: "unknown status"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				st := &fakeStore{ticks: [][]string{{"1"}, {"1"}}}
				src := newFakeSource(firstThenProcessed(tt.answer, tt.err))

				logs, _ := runPoller(t, src, st, 1, 2500*time.Millisecond)

				assert.Equal(t, []request{{"1", time.Second}, {"1", 2 * time.Second}}, src.requests)
				assert.Equal(t, []update{{"1", "PROCESSED", new(int64(50050))}}, st.updates)
				if tt.wantLog == "" {
					assert.NotContains(t, logs, "level=ERROR")
					return
				}
				assert.Contains(t, logs, "level=ERROR")
				assert.Contains(t, logs, tt.wantLog)
			})
		})
	}
}

func TestPoller_Run_OutageLoggedOnceUntilAnswer(t *testing.T) {
	failed := fmt.Errorf("%w: refused", ErrUnavailable)
	tests := []struct {
		name   string
		answer Order
		err    error
		wantOn bool
	}{
		{name: "200 ends it", answer: Order{Status: "PROCESSING"}},
		{name: "unknown status ends it", answer: Order{Status: "DONE"}},
		{name: "204 ends it", err: ErrNotRegistered},
		{name: "429 ends it", err: TooManyRequestsError{}},
		{name: "other failed request leaves it", err: errors.New("status 404"), wantOn: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// The second tick answers, and the third fails again.
				st := &fakeStore{ticks: [][]string{{"1", "2", "3", "4"}, {"1"}, {"1"}}}
				start := time.Now()
				src := newFakeSource(func(context.Context, string) (Order, error) {
					if at := time.Since(start); at >= 2*time.Second && at < 3*time.Second {
						return tt.answer, tt.err
					}
					return Order{}, failed
				})

				logs, _ := runPoller(t, src, st, 2, 3500*time.Millisecond)

				require.Len(t, src.requests, 6)
				wantBegins, wantEnds := 2, 1
				if tt.wantOn {
					wantBegins, wantEnds = 1, 0
				}
				assert.Equal(t, wantBegins, strings.Count(logs, `level=ERROR msg="accrual system fails"`), logs)
				assert.Equal(t, wantEnds, strings.Count(logs, `level=INFO msg="accrual system answers again"`), logs)
				assert.Contains(t, logs, "refused")
				assert.NotContains(t, logs, `level=ERROR msg="ask the accrual system" order=2`)
			})
		})
	}
}

func TestPoller_Run_HealthySystemLogsNoOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &fakeStore{ticks: [][]string{{"1"}, {"2"}}}

		logs, _ := runPoller(t, newFakeSource(processed), st, 2, 2500*time.Millisecond)

		assert.NotContains(t, logs, "accrual system")
	})
}

func TestPoller_Run_StoreErrorKeepsPolling(t *testing.T) {
	tests := []struct {
		name         string
		store        *fakeStore
		wantRequests []request
	}{
		{
			name:         "pending orders",
			store:        &fakeStore{ticks: [][]string{nil, {"1"}}, pendingErr: errors.New("no database")},
			wantRequests: []request{{"1", 2 * time.Second}},
		},
		{
			name:         "update order",
			store:        &fakeStore{ticks: [][]string{{"1"}, {"1"}}, updateErr: errors.New("no database")},
			wantRequests: []request{{"1", time.Second}, {"1", 2 * time.Second}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				src := newFakeSource(processed)

				logs, _ := runPoller(t, src, tt.store, 1, 2500*time.Millisecond)

				assert.Equal(t, tt.wantRequests, src.requests)
				assert.Contains(t, logs, "no database")
			})
		})
	}
}

func TestPoller_Run_TooManyRequestsPausesEveryWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &fakeStore{ticks: [][]string{{"1", "2", "3", "4"}}}
		// The 429 comes while the other worker is still asking, so both find the pause set.
		src := newFakeSource(func(ctx context.Context, number string) (Order, error) {
			if number == "1" {
				return after(100*time.Millisecond, func(context.Context, string) (Order, error) {
					return Order{}, TooManyRequestsError{RetryAfter: time.Minute}
				})(ctx, number)
			}
			return after(500*time.Millisecond, processed)(ctx, number)
		})

		logs, _ := runPoller(t, src, st, 2, 90*time.Second)

		require.Len(t, src.requests, 4)
		for _, r := range src.requests[:2] {
			assert.Equal(t, time.Second, r.at, r.number)
		}
		for _, r := range src.requests[2:] {
			assert.Equal(t, 61*time.Second+100*time.Millisecond, r.at, r.number)
		}
		assert.Contains(t, logs, "level=WARN")
	})
}

func TestPoller_Run_TooManyRequestsLogsHeader(t *testing.T) {
	tests := []struct {
		name    string
		err     TooManyRequestsError
		wantLog string
	}{
		{
			name:    "header not a number",
			err:     TooManyRequestsError{RetryAfter: time.Minute, Defaulted: true, Header: "abc"},
			wantLog: `pause=1m0s defaulted=true retry_after=abc`,
		},
		{
			name:    "no header",
			err:     TooManyRequestsError{RetryAfter: time.Minute, Defaulted: true},
			wantLog: `pause=1m0s defaulted=true retry_after=""`,
		},
		{
			name:    "header in seconds",
			err:     TooManyRequestsError{RetryAfter: 30 * time.Second, Header: "30"},
			wantLog: `pause=30s defaulted=false retry_after=30`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				st := &fakeStore{ticks: [][]string{{"1"}}}
				src := newFakeSource(firstThenProcessed(Order{}, tt.err))

				logs, _ := runPoller(t, src, st, 1, 1500*time.Millisecond)

				assert.Contains(t, logs, `level=WARN msg="accrual system asks for a pause" order=1 `+tt.wantLog, logs)
			})
		})
	}
}

func TestPoller_Run_TooManyRequestsAsksSameOrderAfterPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &fakeStore{ticks: [][]string{{"1"}, {"1"}}}
		src := newFakeSource(firstThenProcessed(Order{}, TooManyRequestsError{RetryAfter: time.Minute}))

		runPoller(t, src, st, 1, 90*time.Second)

		assert.Equal(t, []request{{"1", time.Second}, {"1", 61 * time.Second}}, src.requests)
		assert.Equal(t, []update{{"1", "PROCESSED", new(int64(50050))}}, st.updates)
	})
}

func TestPoller_Run_StopFinishesRequestInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &fakeStore{ticks: [][]string{{"1", "2"}}}
		src := newFakeSource(after(2*time.Second, processed))

		_, took := runPoller(t, src, st, 1, 1500*time.Millisecond)

		assert.Equal(t, []request{{"1", time.Second}}, src.requests)
		assert.Equal(t, []update{{"1", "PROCESSED", new(int64(50050))}}, st.updates)
		assert.Equal(t, 3*time.Second, took)
	})
}

func TestPoller_Run_StopBoundsHangingRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &fakeStore{ticks: [][]string{{"1"}}}
		src := newFakeSource(after(time.Hour, processed))

		_, took := runPoller(t, src, st, 1, 1500*time.Millisecond)

		assert.Empty(t, st.updates)
		assert.Equal(t, time.Second+requestTimeout, took)
	})
}

func TestPoller_Run_StopDuringPauseStartsNoOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &fakeStore{ticks: [][]string{{"1", "2", "3"}}}
		src := newFakeSource(func(context.Context, string) (Order, error) {
			return Order{}, TooManyRequestsError{RetryAfter: time.Hour}
		})

		_, took := runPoller(t, src, st, 1, 10*time.Second)

		assert.Equal(t, []request{{"1", time.Second}}, src.requests)
		assert.Equal(t, 10*time.Second, took)
	})
}
