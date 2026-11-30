package wire

import (
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// storeStatus is the failure of a semantic index call that FromStatus
// reads apart, nil for the others. A gateway that does not serve the
// index (no Qdrant upstream, or older than the index) is
// knowledge.store_not_hosted, never a fallback to the local index; a key
// the gateway refuses is settings.provider_unauthorized. Both wrap a store
// sentinel, so that the failure stays the store's.
func storeStatus(capability ports.Capability, err error) error {
	if capability != ports.CapabilityVectorStore {
		return nil
	}
	grpcStatus, ok := status.FromError(err)
	if !ok {
		return nil
	}
	switch grpcStatus.Code() { //nolint:exhaustive // the other codes read as for any capability
	case codes.Unimplemented:
		return errcode.Wrap(errcode.KnowledgeStoreNotHosted,
			fmt.Errorf("%w: %w", ports.ErrKnowledgeStoreUnreachable, grpcStatus.Err()), "id", ports.KleiaToolkit)
	case codes.Unauthenticated:
		return errcode.Wrap(errcode.SettingsProviderUnauthorized,
			fmt.Errorf("%w: %w", ports.ErrKnowledgeStoreUnauthorized, grpcStatus.Err()), "id", ports.KleiaToolkit)
	}
	return nil
}
