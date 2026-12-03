package api

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
)

// RetryPolicy describes how often to retry a failed request and how long to
// wait between attempts. The zero value performs one attempt and no waiting.
type RetryPolicy struct {
	// MaxRetries is the number of retries after the first attempt.
	MaxRetries int
	// BaseDelay is the wait before the first retry; it doubles each time.
	BaseDelay time.Duration
	// MaxDelay caps the backoff.
	MaxDelay time.Duration
}

// DefaultRetryPolicy is three retries with 1s, 2s, 4s backoff, which is what
// every embedding client used before this helper existed.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxRetries: 3, BaseDelay: time.Second, MaxDelay: 10 * time.Second}
}

func (p RetryPolicy) delay(attempt int) time.Duration {
	if p.BaseDelay <= 0 {
		return 0
	}
	wait := p.BaseDelay << uint(attempt-1)
	if p.MaxDelay > 0 && wait > p.MaxDelay {
		return p.MaxDelay
	}
	return wait
}

// PostJSONWithRetry sends one authenticated JSON request, retrying transport
// failures, and decodes the reply into out.
//
// It never returns a nil error without decoding: the eight hand-written
// retry loops this replaces kept `resp` and `err` in the enclosing scope and
// returned `(nil, err)` at the end, so writing `req, err := ...` inside the
// loop shadowed the error, left the outer one nil, and handed the caller a
// nil response with no error to check — a nil-pointer panic that took the
// process down instead of reporting "connection refused" (Tencent/WeKnora#3484).
// Here the last error is captured in the enclosing scope on purpose and the
// function cannot fall through without it.
//
// Only transport failures are retried, including a reply cut off while it
// was being read. A non-2xx reply is the vendor answering, and repeating a
// rejected request neither fixes it nor tells the operator anything new; a
// reply that arrived whole but does not decode is the same answer every time,
// and sending it again would bill the request twice.
func (e Endpoint) PostJSONWithRetry(
	ctx context.Context, url string, body, out any, policy RetryPolicy, label string,
) error {
	return withRetry(ctx, policy, label, func() error {
		return e.PostJSON(ctx, url, body, out)
	})
}

// withRetry runs send until it succeeds, fails with anything other than a
// TransportError, or the budget runs out. The last error lives in the
// enclosing scope and the loop cannot fall through without it.
func withRetry(ctx context.Context, policy RetryPolicy, label string, send func() error) error {
	var lastErr error
	for attempt := 0; attempt <= policy.MaxRetries; attempt++ {
		if attempt > 0 {
			wait := policy.delay(attempt)
			logger.Infof(ctx, "[%s] retrying (%d/%d) after %v: %v",
				label, attempt, policy.MaxRetries, wait, lastErr)
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		err := send()
		if err == nil {
			return nil
		}
		var transportErr *TransportError
		if !errors.As(err, &transportErr) {
			return err
		}
		lastErr = err
	}
	return fmt.Errorf("%s: %w", label, lastErr)
}

// RateLimitRetryPolicy is the policy for chat completion (task 29): vendors
// throttle (429) and briefly fail (5xx) far more often than they drop a
// connection, so those replies are retried too — unlike embedding, where a
// rejected request is a configuration error.
func RateLimitRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxRetries: 3, BaseDelay: 2 * time.Second, MaxDelay: 20 * time.Second}
}

// IsRetryableStatus reports whether an HTTP status is worth sending again:
// 429 (rate limited) and 5xx (vendor-side failure). Everything else is the
// vendor answering the request as written — retrying would only re-bill it.
func IsRetryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}

// WaitBeforeRetry returns how long to wait before retrying a failed chat
// call: the vendor's Retry-After when present (capped so a hostile header
// cannot park the request), otherwise exponential backoff, with jitter to
// keep concurrent callers from retrying in lockstep.
func WaitBeforeRetry(err error, attempt int, policy RetryPolicy) time.Duration {
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		if hint := httpErr.RetryAfter(); hint > 0 {
			if hint > policy.MaxDelay {
				hint = policy.MaxDelay
			}
			return hint
		}
	}
	wait := policy.delay(attempt + 1)
	// +[0, 20%) 抖动（#7）：使用 Go 标准库并发安全随机源 math/rand/v2，避免同纳秒内多协程同步重试。
	jitterRange := int64(wait / 5)
	if jitterRange > 0 {
		j := rand.Int64N(jitterRange)
		wait += time.Duration(j)
	}
	return wait
}

// RetryChatCall runs one chat attempt loop with rate-limit/5xx retries
// (task 29). It exists so both the streaming and non-streaming protocols
// share one policy instead of each growing its own loop.
//
// send returns a non-nil response on success; body reads stay at the call
// site so a stream retry can be decided before any bytes reach the user.
func RetryChatCall(
	ctx context.Context, policy RetryPolicy, label string,
	send func() (*http.Response, error),
) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt <= policy.MaxRetries; attempt++ {
		if attempt > 0 {
			wait := WaitBeforeRetry(lastErr, attempt-1, policy)
			logger.Warnf(ctx, "[%s] retrying (%d/%d) in %v: %v",
				label, attempt, policy.MaxRetries, wait, lastErr)
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		resp, err := send()
		if err == nil {
			return resp, nil
		}
		lastErr = err
		var transportErr *TransportError
		var httpErr *HTTPError
		switch {
		case errors.As(err, &transportErr):
			// transport failure: always retryable
		case errors.As(err, &httpErr) && IsRetryableStatus(httpErr.StatusCode):
			// 429 / 5xx: retryable
		default:
			return nil, err
		}
	}
	return nil, fmt.Errorf("%s: retries exhausted: %w", label, lastErr)
}

// RetryChatValue is RetryChatCall for protocol clients whose send returns a
// decoded value instead of an *http.Response. The same retryable error rules
// apply; the value of the successful attempt is returned.
func RetryChatValue[T any](
	ctx context.Context, policy RetryPolicy, label string,
	send func() (T, error),
) (T, error) {
	var zero T
	var lastErr error
	for attempt := 0; attempt <= policy.MaxRetries; attempt++ {
		if attempt > 0 {
			wait := WaitBeforeRetry(lastErr, attempt-1, policy)
			logger.Warnf(ctx, "[%s] retrying (%d/%d) in %v: %v",
				label, attempt, policy.MaxRetries, wait, lastErr)
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return zero, ctx.Err()
			}
		}
		value, err := send()
		if err == nil {
			return value, nil
		}
		lastErr = err
		var transportErr *TransportError
		var httpErr *HTTPError
		switch {
		case errors.As(err, &transportErr):
		case errors.As(err, &httpErr) && IsRetryableStatus(httpErr.StatusCode):
		default:
			return value, err
		}
	}
	return zero, fmt.Errorf("%s: retries exhausted: %w", label, lastErr)
}
