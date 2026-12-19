package tdx

import (
	"context"
	"sync"
	"time"
)

// windowLimiter allows at most n requests in any window of the given length:
// a sliding window over the send times of the last n requests. It never
// sends more than n requests in a fixed window, such as a calendar minute,
// either.
type windowLimiter struct {
	n      int
	window time.Duration
	now    func() time.Time                     // for tests
	after  func(time.Duration) <-chan time.Time // for tests

	mu    sync.Mutex
	times []time.Time // send times within the window, oldest first
}

func newWindowLimiter(n int, window time.Duration) *windowLimiter {
	return &windowLimiter{n: n, window: window, now: time.Now, after: time.After}
}

// wait blocks until a request may be sent and records it as sent, or returns
// the error of ctx if it is done first.
func (l *windowLimiter) wait(ctx context.Context) error {
	for {
		l.mu.Lock()
		now := l.now()
		i := 0
		for i < len(l.times) && !now.Before(l.times[i].Add(l.window)) {
			i++
		}
		l.times = append(l.times[:0], l.times[i:]...)
		if len(l.times) < l.n {
			l.times = append(l.times, now)
			l.mu.Unlock()
			return nil
		}
		d := l.times[0].Add(l.window).Sub(now)
		l.mu.Unlock()

		select {
		case <-l.after(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
