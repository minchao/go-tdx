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

func TestWindowLimiter_contextCanceled(t *testing.T) {
	l := newWindowLimiter(1, time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := l.wait(ctx); err != nil {
		t.Fatal(err)
	}
	if err := l.wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("want context.DeadlineExceeded, got %v", err)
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
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, f.server.URL+"/api/x", nil)
	if _, err := c.Do(req); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want context.DeadlineExceeded, got %v", err)
	}
	if f.apiCalls != 1 {
		t.Errorf("want 1 API call, got %d", f.apiCalls)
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
