package resources

import "time"

func init() {
	enrollmentPoll = 20 * time.Millisecond
}
