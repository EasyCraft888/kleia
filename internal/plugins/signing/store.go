package signing

import (
	"context"

	"github.com/easycraft/kleia/internal/ports"
)

// MachineRef is the secret ref of the machine private key (ADR 0015).
// The value is the standard base64 of the 64-byte Ed25519 private key.
const MachineRef ports.SecretRef = "plugin/machine"

// Store is the write path for the machine private key. ports.Secrets is
// Get-only, so this interface is smaller than the system keychain and is
// what acceptance tests implement in memory.
type Store interface {
	Get(ctx context.Context, ref ports.SecretRef) (string, error)
	Set(ctx context.Context, ref ports.SecretRef, value string) error
}
