package common

import "sync"

var (
	serverShutdownMu   sync.RWMutex
	serverShutdownCh   = make(chan struct{})
	serverShuttingDown bool
)

// NotifyServerShuttingDown broadcasts a process-wide shutdown signal so
// long-lived SSE / streaming handlers exit within milliseconds during rolling
// deploys instead of holding open connections until ShutdownTimeout expires.
func NotifyServerShuttingDown() {
	serverShutdownMu.Lock()
	if !serverShuttingDown {
		serverShuttingDown = true
		close(serverShutdownCh)
	}
	serverShutdownMu.Unlock()
}

// ServerShutdownChan returns a channel closed as soon as server shutdown starts.
func ServerShutdownChan() <-chan struct{} {
	serverShutdownMu.RLock()
	ch := serverShutdownCh
	serverShutdownMu.RUnlock()
	return ch
}

// IsServerShuttingDown reports whether process shutdown has started.
func IsServerShuttingDown() bool {
	serverShutdownMu.RLock()
	down := serverShuttingDown
	serverShutdownMu.RUnlock()
	return down
}

// ResetServerShutdownForTest resets the global shutdown channel for unit tests.
func ResetServerShutdownForTest() {
	serverShutdownMu.Lock()
	serverShutdownCh = make(chan struct{})
	serverShuttingDown = false
	serverShutdownMu.Unlock()
}
