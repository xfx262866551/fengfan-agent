package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/ratelimit"
	"github.com/gin-gonic/gin"
)

func TestSlidingWindowRateLimitEmits429AndRetryAfterConcurrently(t *testing.T) {
	gin.SetMode(gin.TestMode)
	lim := ratelimit.New(nil, "test:mw:rl:", 2*time.Second, "mw-inst")
	r := gin.New()
	r.Use(ErrorHandler())
	r.Use(NewSlidingWindowRateLimit(
		lim,
		func() int { return 4 },
		func(c *gin.Context) string { return c.ClientIP() },
		"too many attempts",
	))
	r.POST("/login", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	var okCount atomic.Int32
	var throttledCount atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/login", nil)
			req.RemoteAddr = "10.0.0.42:12345"
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			switch w.Code {
			case http.StatusOK:
				okCount.Add(1)
			case http.StatusTooManyRequests:
				throttledCount.Add(1)
				rawRetry := w.Header().Get("Retry-After")
				sec, err := strconv.Atoi(rawRetry)
				if err != nil || sec < 1 {
					t.Errorf("invalid Retry-After header %q (err=%v)", rawRetry, err)
				}
			default:
				t.Errorf("unexpected HTTP status %d", w.Code)
			}
		}()
	}
	wg.Wait()

	if okCount.Load() != 4 {
		t.Fatalf("allowed=%d, want 4", okCount.Load())
	}
	if throttledCount.Load() != 8 {
		t.Fatalf("throttled=%d, want 8", throttledCount.Load())
	}
}
