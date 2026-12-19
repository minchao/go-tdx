package tdx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// APIError is an error status returned by the TDX API.
type APIError struct {
	StatusCode int
	Status     string
	Header     http.Header
	Body       []byte
	// Message is the error message from the body: the "message" field of a
	// JSON body, or the body itself when it is plain text.
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return "tdx: " + e.Status
	}
	return fmt.Sprintf("tdx: %s: %s", e.Status, e.Message)
}

// RateLimitError is returned, wrapped in a *url.Error, when [WithRateLimit]
// would make a request wait past the deadline of its context. The request
// is not sent. Unlike a context error, it is returned at once: retry after
// Wait.
type RateLimitError struct {
	Wait time.Duration
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("tdx: rate limit: request would wait %v, past the context deadline", e.Wait.Round(time.Millisecond))
}

// RetryAfter returns how long the Retry-After header of the response asks
// to wait, and false if there is none or it cannot be parsed. TDX sends it
// with 429 Too Many Requests, which reaches the caller once the retries of
// [NewHTTPClient] are used up, or when the wait exceeds [WithMaxRetryWait]
// or the deadline of the request context.
func (e *APIError) RetryAfter() (time.Duration, bool) {
	return retryAfter(e.Header.Get("Retry-After"), time.Now())
}

// CheckResponse returns an *APIError if the API answered with a status other
// than 2xx or 304 Not Modified, and nil otherwise. Pass the HTTPResponse and
// Body fields of a generated response:
//
//	resp, err := client.CityBusApiRoute2035WithResponse(ctx, ...)
//	if err != nil {
//		return err
//	}
//	if err := tdx.CheckResponse(resp.HTTPResponse, resp.Body); err != nil {
//		return err
//	}
//
// The TDX specifications do not declare error responses, so the generated
// methods return a nil error and a nil JSON200 field for them.
func CheckResponse(resp *http.Response, body []byte) error {
	if resp == nil {
		return &APIError{Status: "no response"}
	}
	if resp.StatusCode/100 == 2 || resp.StatusCode == http.StatusNotModified {
		return nil
	}
	return &APIError{
		StatusCode: resp.StatusCode,
		Status:     resp.Status,
		Header:     resp.Header,
		Body:       body,
		Message:    errorMessage(body),
	}
}

func errorMessage(body []byte) string {
	var v struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(body, &v) == nil {
		if v.Message != "" {
			return v.Message
		}
		return v.Error
	}
	msg := strings.TrimSpace(string(body))
	if len(msg) > 200 || strings.HasPrefix(msg, "<") {
		return ""
	}
	return msg
}
