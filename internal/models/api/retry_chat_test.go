package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务29：可重试状态判定 —— 429 与 5xx 重试，其余状态不重试。
func TestIsRetryableStatus(t *testing.T) {
	cases := map[int]bool{
		http.StatusTooManyRequests:     true,
		http.StatusInternalServerError: true,
		http.StatusBadGateway:          true,
		http.StatusServiceUnavailable:  true,
		http.StatusGatewayTimeout:      true,
		http.StatusBadRequest:          false,
		http.StatusUnauthorized:        false,
		http.StatusForbidden:           false,
		http.StatusNotFound:            false,
	}
	for status, want := range cases {
		assert.Equal(t, want, IsRetryableStatus(status), "status=%d", status)
	}
}

// 429 → 第三次成功：共调用 3 次。
func TestRetryChatCallRetriesRateLimit(t *testing.T) {
	policy := RetryPolicy{MaxRetries: 3, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond}
	attempts := 0
	resp, err := RetryChatCall(context.Background(), policy, "chat", func() (*http.Response, error) {
		attempts++
		if attempts < 3 {
			return nil, &HTTPError{StatusCode: http.StatusTooManyRequests, Body: "slow down"}
		}
		return &http.Response{StatusCode: 200}, nil
	})
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, 3, attempts)
}

// 400 → 不重试（配置错误，重发只会重复计费）。
func TestRetryChatCallDoesNotRetryClientError(t *testing.T) {
	policy := RetryPolicy{MaxRetries: 3, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond}
	attempts := 0
	_, err := RetryChatCall(context.Background(), policy, "chat", func() (*http.Response, error) {
		attempts++
		return nil, &HTTPError{StatusCode: http.StatusBadRequest, Body: "bad request"}
	})
	require.Error(t, err)
	assert.Equal(t, 1, attempts)
}

// 传输错误 → 重试直到预算耗尽。
func TestRetryChatCallRetriesTransportErrors(t *testing.T) {
	policy := RetryPolicy{MaxRetries: 2, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond}
	attempts := 0
	_, err := RetryChatCall(context.Background(), policy, "chat", func() (*http.Response, error) {
		attempts++
		return nil, &TransportError{Op: "send", Err: errors.New("connection reset")}
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "retries exhausted")
	assert.Equal(t, 3, attempts, "1 initial + 2 retries")
}

// Retry-After 提示优先于自身退避，且被 MaxDelay 截断。
func TestWaitBeforeRetryHonoursRetryAfter(t *testing.T) {
	policy := RetryPolicy{MaxRetries: 3, BaseDelay: time.Second, MaxDelay: 20 * time.Second}

	hint := &HTTPError{StatusCode: 429, Header: http.Header{"Retry-After": []string{"3"}}}
	assert.Equal(t, 3*time.Second, WaitBeforeRetry(hint, 0, policy))

	hostile := &HTTPError{StatusCode: 429, Header: http.Header{"Retry-After": []string{"3600"}}}
	assert.Equal(t, policy.MaxDelay, WaitBeforeRetry(hostile, 0, policy),
		"a hostile Retry-After must be capped by MaxDelay")

	// 无提示 → 指数退避（含 ±20% 抖动，只断言下界）。
	plain := &HTTPError{StatusCode: 503}
	assert.GreaterOrEqual(t, WaitBeforeRetry(plain, 0, policy), policy.BaseDelay)
}

// 上下文取消 → 立即返回，不再重试。
func TestRetryChatCallStopsOnContextCancel(t *testing.T) {
	policy := RetryPolicy{MaxRetries: 5, BaseDelay: 50 * time.Millisecond, MaxDelay: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	go func() { time.Sleep(10 * time.Millisecond); cancel() }()
	_, err := RetryChatCall(ctx, policy, "chat", func() (*http.Response, error) {
		attempts++
		return nil, &HTTPError{StatusCode: http.StatusServiceUnavailable}
	})
	require.Error(t, err)
	assert.LessOrEqual(t, attempts, 2, "cancellation must interrupt the backoff wait")
}
