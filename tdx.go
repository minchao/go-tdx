// Package tdx provides authentication and helpers for the TDX (Transport Data
// eXchange, https://tdx.transportdata.tw) API clients generated in the
// sub-packages of this module.
//
// Create one *http.Client with [NewHTTPClient] and share it between all
// generated clients:
//
//	httpClient := tdx.NewHTTPClient(context.Background(), clientID, clientSecret)
//	client, err := bus.NewClientWithResponses(tdx.ServerBasic, bus.WithHTTPClient(httpClient))
//
// Errors come back on two paths. A failure to obtain an access token is
// returned as an error wrapping *oauth2.RetrieveError. An error status
// returned by the API, such as 400, 401 or 429, is not a Go error: check the
// response with [CheckResponse].
package tdx

import (
	"context"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

// TokenURL is the TDX OAuth2 token endpoint.
const TokenURL = "https://tdx.transportdata.tw/auth/realms/TDXConnect/protocol/openid-connect/token"

// Server URLs for each TDX service category.
const (
	ServerBasic      = "https://tdx.transportdata.tw/api/basic"
	ServerAdvanced   = "https://tdx.transportdata.tw/api/advanced"
	ServerTourism    = "https://tdx.transportdata.tw/api/tourism"
	ServerHistorical = "https://tdx.transportdata.tw/api/historical"
	ServerPremium    = "https://tdx.transportdata.tw/api/premium"
)

// DefaultUserAgent is the User-Agent sent when none is set on the request.
const DefaultUserAgent = "go-tdx"

type options struct {
	base       http.RoundTripper
	maxRetries int
	maxWait    time.Duration
	userAgent  string
	tokenURL   string
}

// Option configures the client returned by [NewHTTPClient].
type Option func(*options)

// WithBaseTransport sets the transport used for API and token requests.
// The default is http.DefaultTransport.
func WithBaseTransport(rt http.RoundTripper) Option {
	return func(o *options) { o.base = rt }
}

// WithMaxRetries sets how many times a request is retried after a 429 Too
// Many Requests response, waiting as long as its Retry-After header says.
// The default is 3; 0 disables retries.
func WithMaxRetries(n int) Option {
	return func(o *options) { o.maxRetries = n }
}

// WithMaxRetryWait sets the longest Retry-After wait that is honored. A 429
// response asking for a longer wait is returned without retrying.
// The default is 1 minute.
func WithMaxRetryWait(d time.Duration) Option {
	return func(o *options) { o.maxWait = d }
}

// WithUserAgent sets the User-Agent header of API requests.
func WithUserAgent(ua string) Option {
	return func(o *options) { o.userAgent = ua }
}

// withTokenURL overrides the token endpoint, for tests.
func withTokenURL(u string) Option {
	return func(o *options) { o.tokenURL = u }
}

// NewHTTPClient returns an *http.Client for the TDX API. It obtains, caches
// and refreshes access tokens with the OAuth2 client credentials flow, and:
//
//   - drops the cached token and retries once when the API rejects it with
//     401 "invalid token", for example after the key was reset;
//   - retries GET requests answered with 429 Too Many Requests after the
//     Retry-After delay (see [WithMaxRetries]).
//
// ctx is kept and used for every token request, so it must outlive the
// client: use context.Background() or another long-lived context, and
// control each call with the ctx argument of the generated methods.
//
// Share the returned client: every client fetches its own token, and token
// requests count against the rate limit.
func NewHTTPClient(ctx context.Context, clientID, clientSecret string, opts ...Option) *http.Client {
	o := options{
		maxRetries: 3,
		maxWait:    time.Minute,
		userAgent:  DefaultUserAgent,
		tokenURL:   TokenURL,
	}
	for _, opt := range opts {
		opt(&o)
	}
	base := o.base
	if base == nil {
		base = http.DefaultTransport
	}
	cfg := &clientcredentials.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		TokenURL:     o.tokenURL,
		AuthStyle:    oauth2.AuthStyleInParams,
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Transport: base})
	source := newResettableTokenSource(func() oauth2.TokenSource { return cfg.TokenSource(ctx) })
	return &http.Client{
		Transport: &retryTransport{
			next:       &oauth2.Transport{Source: source, Base: base},
			source:     source,
			maxRetries: o.maxRetries,
			maxWait:    o.maxWait,
			userAgent:  o.userAgent,
		},
	}
}
