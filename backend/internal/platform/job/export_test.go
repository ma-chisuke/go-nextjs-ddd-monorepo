package job

import (
	"testing"
	"time"
)

// LockAttempts is lockAttempts, for the tests of RunTask.
const LockAttempts = lockAttempts

// PauseBetweenLocks sets the pause between two attempts to take the lock of
// a job for the test, and puts it back after it.
func PauseBetweenLocks(t *testing.T, pause time.Duration) {
	t.Helper()
	before := lockPause
	lockPause = pause
	t.Cleanup(func() { lockPause = before })
}

// The numbers from which InvocationRetention is made, for its test.
const (
	LargestRetryAge       = largestRetryAge
	LargestQueueRetention = largestQueueRetention
)
