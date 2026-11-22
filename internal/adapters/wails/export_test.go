package wails

import "time"

// SetConnectionClock sets the clock of the pending sign-ins (tests only).
func SetConnectionClock(s *SettingsService, now func() time.Time) { s.connections.now = now }

// PendingConnections is the number of sign-ins held in memory (tests only).
func PendingConnections(s *SettingsService) int {
	s.connections.mu.Lock()
	defer s.connections.mu.Unlock()
	return len(s.connections.pending)
}
