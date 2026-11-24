package wails

import (
	"context"
	"time"
)

// AttachPaths gives the tests of the package the per-file registration of
// PickFiles and AttachDropped, which is not bound to the interface. It is
// not a method, so that the bindings of the tests are those of the app.
func AttachPaths(s *ChatService, ctx context.Context, paths, accepted []string) ([]AttachResult, error) {
	return s.attachPaths(ctx, paths, accepted)
}

// SetConnectionClock sets the clock of the pending sign-ins (tests only).
func SetConnectionClock(s *SettingsService, now func() time.Time) { s.connections.now = now }

// PendingConnections is the number of sign-ins held in memory (tests only).
func PendingConnections(s *SettingsService) int {
	s.connections.mu.Lock()
	defer s.connections.mu.Unlock()
	return len(s.connections.pending)
}

// SchedulesError is the code a refused call of the schedules screen gets
// (tests only).
var SchedulesError = schedulesError
