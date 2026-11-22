package wails

import "context"

// AttachPaths gives the tests of the package the per-file registration of
// PickFiles and AttachDropped, which is not bound to the interface.
func (s *ChatService) AttachPaths(ctx context.Context, paths, accepted []string) ([]AttachResult, error) {
	return s.attachPaths(ctx, paths, accepted)
}
