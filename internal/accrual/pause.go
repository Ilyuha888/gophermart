// AI-log: written by an agent (Claude) from the owner's design; the owner chose the type with its mutex and the two methods.

package accrual

import (
	"context"
	"sync"
	"time"
)

// pause holds back every worker until the same moment.
type pause struct {
	mu    sync.Mutex
	until time.Time
}

// extend moves the moment only forward: a shorter pause must not cut a longer one another worker set.
func (p *pause) extend(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if until := time.Now().Add(d); until.After(p.until) {
		p.until = until
	}
}

// wait returns once the pause is over, also when it was extended meanwhile, or ctx.Err() once ctx
// is done.
func (p *pause) wait(ctx context.Context) error {
	for {
		d := p.left()
		if d <= 0 {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
}

func (p *pause) left() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Until(p.until)
}
