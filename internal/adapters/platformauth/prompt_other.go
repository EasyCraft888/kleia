//go:build !windows && !(darwin && cgo)

package platformauth

import (
	"context"

	"github.com/easycraft/kleia/internal/ports"
)

// No platform authenticator on this operating system (Linux, or macOS built
// without cgo).

func osMethod(context.Context) ports.PlatformMethod { return ports.PlatformNone }

func osDomainState(context.Context) []byte { return nil }

func osPrompt(context.Context, uintptr, string) error { return unavailable() }
