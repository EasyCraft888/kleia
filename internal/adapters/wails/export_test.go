package wails

import (
	"context"
	"time"
)

// PresentationTemplateFilter is the filter of the file dialog of the default
// presentation template (tests only).
var PresentationTemplateFilter = presentationTemplateFilter

// AttachPaths gives the tests of the package the per-file registration of
// PickFiles and AttachDropped, which is not bound to the interface.
func (service *ChatService) AttachPaths(ctx context.Context, paths, accepted []string) ([]AttachResult, error) {
	return service.attachPaths(ctx, paths, accepted)
}

// SetConnectionClock sets the clock of the pending sign-ins (tests only).
func SetConnectionClock(service *SettingsService, now func() time.Time) {
	service.connections.now = now
}

// PendingConnections is the number of sign-ins held in memory (tests only).
func PendingConnections(service *SettingsService) int {
	service.connections.mu.Lock()
	defer service.connections.mu.Unlock()
	return len(service.connections.pending)
}
