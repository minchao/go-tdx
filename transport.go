package tdx

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

// resettableTokenSource is a token source whose cached token can be dropped.
// clientcredentials only refreshes a token when it expires, not when the
// server rejects it.
type resettableTokenSource struct {
	newSource func() oauth2.TokenSource

	mu     sync.Mutex
	source oauth2.TokenSource
}

func newResettableTokenSource(newSource func() oauth2.TokenSource) *resettableTokenSource {
	return &resettableTokenSource{newSource: newSource, source: newSource()}
}

func (s *resettableTokenSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	source := s.source
	s.mu.Unlock()
	return source.Token()
}

// reset drops the cached token if it is still the rejected one, so that
// concurrent requests rejected with the same token fetch only one new token.
func (s *resettableTokenSource) reset(rejected string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, err := s.source.Token(); err == nil && t.AccessToken != rejected {
		return
	}
	s.source = s.newSource()
}

// retryTransport sits outside oauth2.Transport, so a retried request gets the
// current token.
type retryTransport struct {
	next       http.RoundTripper
	source     *resettableTokenSource
	maxRetries int
	maxWait    time.Duration
	userAgent  string
	limiter    *windowLimiter                       // nil without WithRateLimit
	sleep      func(time.Duration) <-chan time.Time // for tests
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.userAgent != "" && req.Header.Get("User-Agent") == "" {
		req = req.Clone(req.Context())
		req.Header.Set("User-Agent", t.userAgent)
	}
	replayable := req.Body == nil || req.Body == http.NoBody
	tokenReset := false
	for retries := 0; ; {
		if t.limiter != nil {
			if err := t.limiter.wait(req.Context()); err != nil {
				return nil, err
			}
		}
		resp, err := t.next.RoundTrip(req)
		if err != nil || !replayable {
			return resp, err
		}
		switch {
		case resp.StatusCode == http.StatusUnauthorized && !tokenReset && isInvalidToken(resp):
			tokenReset = true
			t.source.reset(bearerToken(resp.Request))
		case resp.StatusCode == http.StatusTooManyRequests && retries < t.maxRetries:
			wait, ok := retryAfter(resp.Header.Get("Retry-After"), time.Now())
			if !ok || wait > t.maxWait || exceedsDeadline(req.Context(), wait) {
				return resp, nil
			}
			retries++
			drain(resp)
			sleep := t.sleep
			if sleep == nil {
				sleep = time.After
			}
			select {
			case <-sleep(wait):
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			continue
		default:
			return resp, nil
		}
		drain(resp)
	}
}

// isInvalidToken reports whether the API rejected the access token, as
// opposed to a missing one.
func isInvalidToken(resp *http.Response) bool {
	return strings.Contains(resp.Header.Get("WWW-Authenticate"), "invalid token")
}

func bearerToken(req *http.Request) string {
	if req == nil {
		return ""
	}
	token, _ := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	return token
}

// retryAfter parses a Retry-After header value, either seconds or an HTTP
// date.
func retryAfter(v string, now time.Time) (time.Duration, bool) {
	if v == "" {
		return 0, false
	}
	if s, err := strconv.Atoi(v); err == nil {
		return max(time.Duration(s)*time.Second, 0), true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0), true
	}
	return 0, false
}

// drain reads a little of the body and closes it so the connection can be
// reused.
func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}
