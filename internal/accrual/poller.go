// AI-log: written by an agent (Claude) from the owner's design; the owner chose the types, the interfaces, the signatures, the worker pool and how it stops.

package accrual

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// requestTimeout bounds one order from request to saved answer, so it also bounds how long Run
// takes to return. It stays below the server's shutdown timeout.
const requestTimeout = 5 * time.Second

// OrderStore holds the orders that wait for points.
type OrderStore interface {
	PendingOrders(ctx context.Context) ([]string, error)
	UpdateOrder(ctx context.Context, number, status string, accrual *int64) error
}

// OrderSource tells what the accrual system knows about an order.
type OrderSource interface {
	Order(ctx context.Context, number string) (Order, error)
}

// Config sets how often the poller looks for orders and how many workers ask about them.
type Config struct {
	Interval time.Duration
	Workers  int
}

// Poller asks the accrual system about unfinished orders and saves the answers.
type Poller struct {
	src   OrderSource
	store OrderStore
	cfg   Config
	log   *slog.Logger
	pause pause
	// outage is shared, so a failure every worker meets is logged once.
	outage outage
}

// NewPoller rejects a config Run cannot serve: a ticker panics on a zero or negative interval, and
// with no worker no order would ever be asked about.
func NewPoller(src OrderSource, st OrderStore, cfg Config, lg *slog.Logger) (*Poller, error) {
	if cfg.Interval <= 0 || cfg.Workers <= 0 {
		return nil, fmt.Errorf("interval and workers must be positive, got %v and %d", cfg.Interval, cfg.Workers)
	}
	return &Poller{src: src, store: st, cfg: cfg, log: lg}, nil
}

// Run returns once ctx is done and the requests in flight are finished and saved.
func (p *Poller) Run(ctx context.Context) {
	defer p.log.Info("poller stopped")

	// Unbuffered: a number waits for a free worker, and the ticker drops the ticks it misses.
	jobs := make(chan string)
	var wg sync.WaitGroup

	wg.Go(func() {
		// Closed by its only sender, once no more numbers can come.
		defer close(jobs)
		p.feed(ctx, jobs)
	})
	for range p.cfg.Workers {
		wg.Go(func() {
			for number := range jobs {
				// Also ends the worker when ctx is done: no new order is started after that.
				if p.pause.wait(ctx) != nil {
					return
				}
				p.ask(ctx, number)
			}
		})
	}
	wg.Wait()
}

func (p *Poller) feed(ctx context.Context, jobs chan<- string) {
	ticker := time.NewTicker(p.cfg.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		numbers, err := p.store.PendingOrders(ctx)
		if err != nil {
			// A cut query is the service stopping, not a failure.
			if ctx.Err() == nil {
				p.log.Error("take pending orders", "err", err)
			}
			continue
		}
		for _, number := range numbers {
			select {
			case <-ctx.Done():
				return
			case jobs <- number:
			}
		}
	}
}

// ask leaves an order it got no answer for as it is; a later tick asks again.
func (p *Poller) ask(ctx context.Context, number string) {
	// A stop must not cut a request in flight: its answer would be lost. The timeout bounds it.
	reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), requestTimeout)
	defer cancel()

	order, err := p.src.Order(reqCtx, number)
	var tooMany TooManyRequestsError
	switch {
	case errors.Is(err, ErrUnavailable):
		if p.outage.begin() {
			p.log.Error("accrual system fails", "order", number, "err", err)
		} else {
			p.log.Debug("ask the accrual system", "order", number, "err", err)
		}
		return
	case err == nil, errors.Is(err, ErrNotRegistered), errors.As(err, &tooMany):
		if p.outage.end() {
			p.log.Info("accrual system answers again")
		}
	}

	switch {
	case errors.Is(err, ErrNotRegistered):
		return
	case errors.As(err, &tooMany):
		p.pause.extend(tooMany.RetryAfter)
		p.log.Warn("accrual system asks for a pause", "order", number,
			"pause", tooMany.RetryAfter, "defaulted", tooMany.Defaulted,
			"retry_after", tooMany.Header)
		return
	case err != nil:
		p.log.Error("ask the accrual system", "order", number, "err", err)
		return
	}

	status, accrual, err := mapOrder(order)
	if err != nil {
		p.log.Error("read the accrual system's answer", "order", number, "err", err)
		return
	}
	if err := p.store.UpdateOrder(reqCtx, number, status, accrual); err != nil {
		p.log.Error("save the accrual system's answer", "order", number, "err", err)
	}
}

// mapOrder turns the accrual system's answer into our status and points (D10).
func mapOrder(o Order) (status string, accrual *int64, err error) {
	switch o.Status {
	case "REGISTERED", "PROCESSING":
		return "PROCESSING", nil, nil
	case "INVALID":
		return "INVALID", nil, nil
	case "PROCESSED":
		return "PROCESSED", o.Accrual, nil
	default:
		return "", nil, fmt.Errorf("unknown status %q", o.Status)
	}
}
