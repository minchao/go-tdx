package tdx

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

// fakeClock lets a windowLimiter wait without sleeping: waiting advances the
// clock.
type fakeClock struct {
	now   time.Time
	waits []time.Duration
}

func (c *fakeClock) limiter(n int, window time.Duration) *windowLimiter {
	l := newWindowLimiter(n, window)
	l.now = func() time.Time { return c.now }
	l.after = func(d time.Duration) <-chan time.Time {
		c.waits = append(c.waits, d)
		c.now = c.now.Add(d)
		ch := make(chan time.Time, 1)
		ch <- c.now
		return ch
	}
	return l
}

func TestWindowLimiter(t *testing.T) {
	c := &fakeClock{now: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)}
	l := c.limiter(2, time.Minute)
	ctx := context.Background()
	start := c.now

	// Two requests 10s apart fill the window.
	_ = l.wait(ctx)
	c.now = c.now.Add(10 * time.Second)
	_ = l.wait(ctx)
	if len(c.waits) != 0 {
		t.Fatalf("want no wait within the limit, got %v", c.waits)
	}
	// The third waits until the first leaves the window, the fourth until
	// the second does.
	_ = l.wait(ctx)
	_ = l.wait(ctx)
	if want := []time.Duration{50 * time.Second, 10 * time.Second}; len(c.waits) != 2 || c.waits[0] != want[0] || c.waits[1] != want[1] {
		t.Errorf("waits = %v, want %v", c.waits, want)
	}
	if got := c.now.Sub(start); got != 70*time.Second {
		t.Errorf("fourth request sent after %v, want 70s", got)
	}
}

// cancelSoon returns a context without a deadline that is canceled after a
// short while.
func cancelSoon(t *testing.T) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(50*time.Millisecond, cancel)
	t.Cleanup(func() { timer.Stop(); cancel() })
	return ctx
}

func TestWindowLimiter_contextCanceled(t *testing.T) {
	l := newWindowLimiter(1, time.Hour)
	ctx := cancelSoon(t)
	if err := l.wait(ctx); err != nil {
		t.Fatal(err)
	}
	if err := l.wait(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("want context.Canceled, got %v", err)
	}
}

func TestWindowLimiter_queues(t *testing.T) {
	c := &fakeClock{now: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)}
	l := c.limiter(1, time.Minute)
	// Waiters that arrive together get successive turns, without the clock
	// moving in between.
	l.after = func(d time.Duration) <-chan time.Time {
		c.waits = append(c.waits, d)
		ch := make(chan time.Time, 1)
		ch <- c.now
		return ch
	}
	for range 3 {
		_ = l.wait(context.Background())
	}
	if want := []time.Duration{time.Minute, 2 * time.Minute}; len(c.waits) != 2 || c.waits[0] != want[0] || c.waits[1] != want[1] {
		t.Errorf("waits = %v, want %v", c.waits, want)
	}
}

func TestWindowLimiter_failsBeforeDeadline(t *testing.T) {
	l := newWindowLimiter(1, time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := l.wait(ctx); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err := l.wait(ctx)
	var rlErr *RateLimitError
	if !errors.As(err, &rlErr) {
		t.Fatalf("want RateLimitError, got %v", err)
	}
	if rlErr.Wait <= 59*time.Minute || rlErr.Wait > time.Hour {
		t.Errorf("Wait = %v, want about 1h", rlErr.Wait)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Error("a RateLimitError must not look like a context error")
	}
	if time.Since(start) > time.Second {
		t.Error("want an immediate error")
	}
	// The failed request reserved nothing.
	if len(l.times) != 1 {
		t.Errorf("want 1 reservation, got %d", len(l.times))
	}
}

func TestNewHTTPClient_withRateLimit(t *testing.T) {
	f := newFakeTDX(t)
	f.rateLimited = 1
	c := f.client("id", "secret", WithRateLimit(2, time.Minute))
	clock := &fakeClock{now: time.Now()}
	c.Transport.(*retryTransport).limiter = clock.limiter(2, time.Minute)

	// The 429 retry of the first call counts, so the second call waits.
	for range 2 {
		resp, body := get(t, c, f.server.URL+"/api/x")
		if err := CheckResponse(resp, body); err != nil {
			t.Fatal(err)
		}
	}
	if f.apiCalls != 3 || len(clock.waits) != 1 || clock.waits[0] != time.Minute {
		t.Errorf("want 3 API calls and one 1m wait, got %d calls and waits %v", f.apiCalls, clock.waits)
	}
}

func TestNewHTTPClient_withRateLimitContextCanceled(t *testing.T) {
	f := newFakeTDX(t)
	c := f.client("id", "secret", WithRateLimit(1, time.Hour))
	get(t, c, f.server.URL+"/api/x")
	req, _ := http.NewRequestWithContext(cancelSoon(t), http.MethodGet, f.server.URL+"/api/x", nil)
	if _, err := c.Do(req); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if f.apiCalls != 1 {
		t.Errorf("want 1 API call, got %d", f.apiCalls)
	}
}

func TestNewHTTPClient_withRateLimitDeadline(t *testing.T) {
	f := newFakeTDX(t)
	c := f.client("id", "secret", WithRateLimit(1, time.Hour))
	get(t, c, f.server.URL+"/api/x")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, f.server.URL+"/api/x", nil)
	_, err := c.Do(req)
	var rlErr *RateLimitError
	if !errors.As(err, &rlErr) || rlErr.Wait <= 59*time.Minute {
		t.Fatalf("want RateLimitError with Wait about 1h, got %v", err)
	}
	if f.apiCalls != 1 {
		t.Errorf("want 1 API call, got %d", f.apiCalls)
	}
}

func TestRateLimitError(t *testing.T) {
	err := &RateLimitError{Wait: 12345678 * time.Microsecond}
	if got := err.Error(); got != "tdx: rate limit: request would wait 12.346s, past the context deadline" {
		t.Errorf("Error() = %q", got)
	}
}

func TestWithRateLimit_disabled(t *testing.T) {
	for _, tc := range []struct {
		n      int
		period time.Duration
	}{{0, time.Minute}, {-1, time.Minute}, {5, 0}} {
		c := NewHTTPClient(context.Background(), "id", "secret", WithRateLimit(tc.n, tc.period))
		if l := c.Transport.(*retryTransport).limiter; l != nil {
			t.Errorf("WithRateLimit(%d, %v): want no limiter", tc.n, tc.period)
		}
	}
}
