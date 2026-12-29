package ratelimit

import (
	"testing"
	"time"
)

func TestOldEntriesAreRemovedByThemselves(t *testing.T) {
	limiter := NewPostLimiter(WithCleanupInterval(10*time.Millisecond), WithExpiry(time.Millisecond))
	limiter.allow("192.0.2.1")
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		limiter.RLock()
		n := len(limiter.visitors)
		limiter.RUnlock()
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("still there")
		}
	}
}
