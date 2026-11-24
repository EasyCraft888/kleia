package schedules

import "time"

// NewIn is New reading the wall times in zone instead of the machine's.
func NewIn(svc Scheduler, zone *time.Location) *Create {
	return &Create{svc: svc, zone: zone}
}
