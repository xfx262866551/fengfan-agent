package container

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCleanupSkipsHangingHookAfterTimeout verifies #20: a single hanging cleanup hook
// times out after hookTimeout without preventing remaining cleanup hooks from executing.
func TestCleanupSkipsHangingHookAfterTimeout(t *testing.T) {
	c := &ResourceCleaner{
		cleanups:    make([]cleanupEntry, 0),
		hookTimeout: 40 * time.Millisecond,
	}
	var ranAfterHang bool
	unblock := make(chan struct{})
	defer close(unblock)

	// LIFO order: hanging hook runs first, tail hook runs second.
	c.RegisterWithName("tail", func() error {
		ranAfterHang = true
		return nil
	})
	c.RegisterWithName("hanging", func() error {
		<-unblock
		return nil
	})

	errs := c.Cleanup(context.Background())
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0].Error(), "timed out")
	assert.True(t, ranAfterHang, "remaining cleanup hook must still execute after a hanging hook times out")
}
