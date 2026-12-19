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
//
// A request reserves its send time when it arrives, so concurrent waiters
// queue up and each knows how long it will wait.
type windowLimiter struct {
	n      int
	window time.Duration
	now    func() time.Time                     // for tests
	after  func(time.Duration) <-chan time.Time // for tests

	mu    sync.Mutex
	times []time.Time // reserved send times within the window, oldest first
}

func newWindowLimiter(n int, window time.Duration) *windowLimiter {
	return &windowLimiter{n: n, window: window, now: time.Now, after: time.After}
}

// wait reserves a send time and blocks until it comes. It returns a
// *RateLimitError at once, reserving nothing, if the deadline of ctx comes
// first, and the error of ctx if ctx is done while waiting. A canceled
// reservation is kept, which only makes later requests wait longer.
func (l *windowLimiter) wait(ctx context.Context) error {
	l.mu.Lock()
	now := l.now()
	i := 0
	for i < len(l.times) && !now.Before(l.times[i].Add(l.window)) {
		i++
	}
	l.times = append(l.times[:0], l.times[i:]...)
	at := now
	if len(l.times) >= l.n {
		at = later(now, l.times[len(l.times)-l.n].Add(l.window))
	}
	d := at.Sub(now)
	if d > 0 && exceedsDeadline(ctx, d) {
		l.mu.Unlock()
		return &RateLimitError{Wait: d}
	}
	l.times = append(l.times, at)
	l.mu.Unlock()

	if d <= 0 {
		return nil
	}
	select {
	case <-l.after(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// exceedsDeadline reports whether waiting d would reach the deadline of ctx.
func exceedsDeadline(ctx context.Context, d time.Duration) bool {
	deadline, ok := ctx.Deadline()
	return ok && d >= time.Until(deadline)
}
