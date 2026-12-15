package kibotos

import "time"

// SetWaitRequestGraceForTest overrides waitRequestGrace and returns a restore func.
func SetWaitRequestGraceForTest(d time.Duration) func() {
	old := waitRequestGrace
	waitRequestGrace = d
	return func() { waitRequestGrace = old }
}
