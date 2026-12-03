package api

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestJitterDistribution verifies WaitBeforeRetry produces non-constant jitter in [BaseDelay, BaseDelay*1.2) (#7).
func TestJitterDistribution(t *testing.T) {
	policy := RetryPolicy{MaxRetries: 3, BaseDelay: time.Second, MaxDelay: 10 * time.Second}
	err := errors.New("503 unavailable")
	seen := make(map[time.Duration]struct{}, 64)
	maxAllowed := policy.BaseDelay + policy.BaseDelay/5

	for i := 0; i < 1000; i++ {
		d := WaitBeforeRetry(err, 0, policy)
		assert.GreaterOrEqual(t, d, policy.BaseDelay)
		assert.Less(t, d, maxAllowed)
		seen[d] = struct{}{}
	}
	assert.Greater(t, len(seen), 50, "jitter must spread concurrent retries rather than returning a constant")
}
