// AI-log: written by an agent (Claude) from the owner's design; the owner chose what the pause must guarantee.

package accrual

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestPause_Wait_ReturnsAtLatestMoment(t *testing.T) {
	tests := []struct {
		name   string
		before []time.Duration // extends before the wait
		during time.Duration   // extend 1 s into the wait; 0 = none
		want   time.Duration
	}{
		{name: "no pause", want: 0},
		{name: "one pause", before: []time.Duration{5 * time.Second}, want: 5 * time.Second},
		{name: "longer pause moves it forward", before: []time.Duration{time.Second, 5 * time.Second}, want: 5 * time.Second},
		{name: "shorter pause does not move it back", before: []time.Duration{5 * time.Second, time.Second}, want: 5 * time.Second},
		{name: "extended while waiting", before: []time.Duration{5 * time.Second}, during: 10 * time.Second, want: 11 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var p pause
				start := time.Now()
				for _, d := range tt.before {
					p.extend(d)
				}
				if tt.during > 0 {
					time.AfterFunc(time.Second, func() { p.extend(tt.during) })
				}

				err := p.wait(t.Context())

				assert.NoError(t, err)
				assert.Equal(t, tt.want, time.Since(start))
			})
		})
	}
}

func TestPause_Wait_DoneContextReturnsAtOnce(t *testing.T) {
	tests := []struct {
		name  string
		pause time.Duration
	}{
		{name: "no pause", pause: 0},
		{name: "long pause", pause: time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var p pause
				start := time.Now()
				p.extend(tt.pause)
				ctx, cancel := context.WithCancel(t.Context())
				cancel()

				err := p.wait(ctx)

				assert.ErrorIs(t, err, context.Canceled)
				assert.Zero(t, time.Since(start))
			})
		})
	}
}

func TestPause_Wait_CancelEndsPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var p pause
		start := time.Now()
		p.extend(time.Hour)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		err := p.wait(ctx)

		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, time.Second, time.Since(start))
	})
}
