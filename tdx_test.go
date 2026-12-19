package tdx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// fakeTDX imitates the TDX token endpoint and API. Error responses are the
// ones recorded from the real API on 2026-12-19.
type fakeTDX struct {
	t      *testing.T
	server *httptest.Server

	mu          sync.Mutex
	tokens      int      // tokens issued
	valid       []string // access tokens the API accepts
	apiCalls    int
	rateLimited int // number of upcoming API calls answered with 429
	retryAfter  string
	userAgents  []string
}

func newFakeTDX(t *testing.T) *fakeTDX {
	f := &fakeTDX{t: t, retryAfter: "1"}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", f.token)
	mux.HandleFunc("GET /api/", f.api)
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeTDX) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		f.t.Error(err)
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.PostForm.Get("grant_type") != "client_credentials":
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"unsupported_grant_type"}`)
	case r.PostForm.Get("client_id") != "id":
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"Invalid client credentials"}`)
	case r.PostForm.Get("client_secret") != "secret":
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"unauthorized_client","error_description":"Invalid client secret"}`)
	default:
		f.mu.Lock()
		f.tokens++
		tok := fmt.Sprintf("token-%d", f.tokens)
		f.valid = append(f.valid, tok)
		f.mu.Unlock()
		_, _ = fmt.Fprintf(w, `{"access_token":%q,"expires_in":86400,"token_type":"Bearer"}`, tok)
	}
}

func (f *fakeTDX) api(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.apiCalls++
	f.userAgents = append(f.userAgents, r.Header.Get("User-Agent"))
	auth := r.Header.Get("Authorization")
	if auth == "" {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "Valid API Key Required")
		return
	}
	token, _ := strings.CutPrefix(auth, "Bearer ")
	valid := false
	for _, v := range f.valid {
		valid = valid || v == token
	}
	if !valid {
		w.Header().Set("WWW-Authenticate", `Bearer realm="TDXConnect",error="invalid token"`)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "invalid token")
		return
	}
	if f.rateLimited > 0 {
		f.rateLimited--
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", f.retryAfter)
		w.Header().Set("X-Ratelimit-Limit-Minute", "5")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"API rate limit exceeded"}`)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `[{"RouteUID":"TPE10132"}]`)
}

// revokeAll makes the API reject every token issued so far.
func (f *fakeTDX) revokeAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.valid = nil
}

func (f *fakeTDX) client(id, secret string, opts ...Option) *http.Client {
	opts = append([]Option{WithTokenURL(f.server.URL + "/token")}, opts...)
	c := NewHTTPClient(context.Background(), id, secret, opts...)
	// Do not wait for real in tests.
	c.Transport.(*retryTransport).sleep = func(time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		ch <- time.Now()
		return ch
	}
	return c
}

func get(t *testing.T, c *http.Client, url string) (*http.Response, []byte) {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, body
}

func TestNewHTTPClient_reusesToken(t *testing.T) {
	f := newFakeTDX(t)
	c := f.client("id", "secret")
	for range 3 {
		resp, body := get(t, c, f.server.URL+"/api/basic/v2/Bus/Route/City/Taipei")
		if err := CheckResponse(resp, body); err != nil {
			t.Fatal(err)
		}
	}
	if f.tokens != 1 {
		t.Errorf("want 1 token request, got %d", f.tokens)
	}
	if got := f.userAgents[0]; got != DefaultUserAgent {
		t.Errorf("User-Agent = %q, want %q", got, DefaultUserAgent)
	}
}

func TestNewHTTPClient_userAgent(t *testing.T) {
	f := newFakeTDX(t)
	c := f.client("id", "secret", WithUserAgent("app/1.0"))
	get(t, c, f.server.URL+"/api/x")
	req, _ := http.NewRequest(http.MethodGet, f.server.URL+"/api/x", nil)
	req.Header.Set("User-Agent", "custom")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got := strings.Join(f.userAgents, ","); got != "app/1.0,custom" {
		t.Errorf("User-Agents = %s", got)
	}
}

func TestNewHTTPClient_tokenErrors(t *testing.T) {
	for _, tc := range []struct {
		id, secret string
		code       string
		status     int
	}{
		{"id", "wrong", "unauthorized_client", http.StatusUnauthorized},
		{"unknown", "secret", "invalid_client", http.StatusBadRequest},
	} {
		t.Run(tc.code, func(t *testing.T) {
			f := newFakeTDX(t)
			_, err := f.client(tc.id, tc.secret).Get(f.server.URL + "/api/x")
			var re *oauth2.RetrieveError
			if !errors.As(err, &re) {
				t.Fatalf("want *oauth2.RetrieveError, got %v", err)
			}
			if re.ErrorCode != tc.code || re.Response.StatusCode != tc.status {
				t.Errorf("got %s %d, want %s %d", re.ErrorCode, re.Response.StatusCode, tc.code, tc.status)
			}
			if f.apiCalls != 0 {
				t.Errorf("API called %d times without a token", f.apiCalls)
			}
		})
	}
}

func TestNewHTTPClient_refetchesRejectedToken(t *testing.T) {
	f := newFakeTDX(t)
	c := f.client("id", "secret")
	get(t, c, f.server.URL+"/api/x")
	f.revokeAll()

	resp, body := get(t, c, f.server.URL+"/api/x")
	if err := CheckResponse(resp, body); err != nil {
		t.Fatal(err)
	}
	if f.tokens != 2 || f.apiCalls != 3 {
		t.Errorf("want 2 tokens and 3 API calls, got %d and %d", f.tokens, f.apiCalls)
	}
}

func TestNewHTTPClient_rejectedTokenRetriedOnce(t *testing.T) {
	f := newFakeTDX(t)
	c := f.client("id", "secret")
	// Reject every token, including newly issued ones.
	f.server.Config.Handler.(*http.ServeMux).HandleFunc("GET /api/revoked", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		f.apiCalls++
		f.mu.Unlock()
		w.Header().Set("WWW-Authenticate", `Bearer realm="TDXConnect",error="invalid token"`)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "invalid token")
	})
	resp, body := get(t, c, f.server.URL+"/api/revoked")
	var apiErr *APIError
	if err := CheckResponse(resp, body); !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("want 401 APIError, got %v", err)
	}
	if apiErr.Message != "invalid token" {
		t.Errorf("Message = %q", apiErr.Message)
	}
	if f.apiCalls != 2 || f.tokens != 2 {
		t.Errorf("want 2 API calls and 2 tokens, got %d and %d", f.apiCalls, f.tokens)
	}
}

func TestNewHTTPClient_rateLimit(t *testing.T) {
	f := newFakeTDX(t)
	f.rateLimited = 2
	c := f.client("id", "secret")
	resp, body := get(t, c, f.server.URL+"/api/x")
	if err := CheckResponse(resp, body); err != nil {
		t.Fatal(err)
	}
	if f.apiCalls != 3 {
		t.Errorf("want 3 API calls, got %d", f.apiCalls)
	}
}

func TestNewHTTPClient_rateLimitExhausted(t *testing.T) {
	f := newFakeTDX(t)
	f.rateLimited = 10
	c := f.client("id", "secret", WithMaxRetries(2))
	resp, body := get(t, c, f.server.URL+"/api/x")
	var apiErr *APIError
	if err := CheckResponse(resp, body); !errors.As(err, &apiErr) {
		t.Fatalf("want APIError, got %v", err)
	}
	if apiErr.StatusCode != http.StatusTooManyRequests || apiErr.Message != "API rate limit exceeded" {
		t.Errorf("got %d %q", apiErr.StatusCode, apiErr.Message)
	}
	if got := apiErr.Error(); got != "tdx: 429 Too Many Requests: API rate limit exceeded" {
		t.Errorf("Error() = %q", got)
	}
	if f.apiCalls != 3 {
		t.Errorf("want 3 API calls, got %d", f.apiCalls)
	}
	if d, ok := apiErr.RetryAfter(); !ok || d != time.Second {
		t.Errorf("RetryAfter() = %v, %v; want 1s, true", d, ok)
	}
}

func TestAPIError_RetryAfterMissing(t *testing.T) {
	for _, e := range []*APIError{{}, {Header: http.Header{"Retry-After": {"soon"}}}} {
		if d, ok := e.RetryAfter(); ok || d != 0 {
			t.Errorf("RetryAfter() = %v, %v; want 0, false", d, ok)
		}
	}
}

func TestNewHTTPClient_rateLimitWaitTooLong(t *testing.T) {
	f := newFakeTDX(t)
	f.rateLimited = 1
	f.retryAfter = "120"
	c := f.client("id", "secret")
	resp, _ := get(t, c, f.server.URL+"/api/x")
	if resp.StatusCode != http.StatusTooManyRequests || f.apiCalls != 1 {
		t.Errorf("want the 429 returned without retrying, got %d after %d calls", resp.StatusCode, f.apiCalls)
	}
}

func TestNewHTTPClient_rateLimitContextCanceled(t *testing.T) {
	f := newFakeTDX(t)
	f.rateLimited = 1
	c := f.client("id", "secret")
	never := make(chan time.Time)
	c.Transport.(*retryTransport).sleep = func(time.Duration) <-chan time.Time { return never }
	req, _ := http.NewRequestWithContext(cancelSoon(t), http.MethodGet, f.server.URL+"/api/x", nil)
	_, err := c.Do(req)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}

func TestNewHTTPClient_rateLimitPastDeadline(t *testing.T) {
	f := newFakeTDX(t)
	f.rateLimited = 1
	f.retryAfter = "30"
	c := f.client("id", "secret")
	never := make(chan time.Time)
	c.Transport.(*retryTransport).sleep = func(time.Duration) <-chan time.Time { return never }
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, f.server.URL+"/api/x", nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || f.apiCalls != 1 {
		t.Errorf("want the 429 returned at once, got %d after %d calls", resp.StatusCode, f.apiCalls)
	}
}

func TestNewHTTPClient_noToken(t *testing.T) {
	f := newFakeTDX(t)
	resp, body := get(t, http.DefaultClient, f.server.URL+"/api/x")
	err := CheckResponse(resp, body)
	if got := fmt.Sprint(err); got != "tdx: 401 Unauthorized: Valid API Key Required" {
		t.Errorf("got %s", got)
	}
}

func TestCheckResponse(t *testing.T) {
	for _, tc := range []struct {
		status  int
		body    string
		wantErr string
	}{
		{200, `[]`, ""},
		{299, `{}`, ""},
		{304, ``, ""},
		{400, `{"Message":"City: 'Taipei' is not accepted but Tainan"}`, "tdx: 400 Bad Request: City: 'Taipei' is not accepted but Tainan"},
		{500, `<html>error</html>`, "tdx: 500 Internal Server Error"},
	} {
		resp := &http.Response{StatusCode: tc.status, Status: fmt.Sprintf("%d %s", tc.status, http.StatusText(tc.status))}
		err := CheckResponse(resp, []byte(tc.body))
		if got := fmt.Sprint(err); (tc.wantErr == "" && err != nil) || (tc.wantErr != "" && got != tc.wantErr) {
			t.Errorf("%d: got %v, want %q", tc.status, err, tc.wantErr)
		}
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"", 0, false},
		{"7", 7 * time.Second, true},
		{"-1", 0, true},
		{now.Add(30 * time.Second).Format(http.TimeFormat), 30 * time.Second, true},
		{"soon", 0, false},
	} {
		got, ok := retryAfter(tc.in, now)
		if got != tc.want || ok != tc.ok {
			t.Errorf("retryAfter(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestResettableTokenSource_concurrentReset(t *testing.T) {
	var created atomic.Int32
	s := newResettableTokenSource(func() oauth2.TokenSource {
		n := created.Add(1)
		return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: fmt.Sprint("t", n)})
	})
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { s.reset("t1") })
	}
	wg.Wait()
	if n := created.Load(); n != 2 {
		t.Errorf("want 1 reset for the same rejected token, got %d", n-1)
	}
}
