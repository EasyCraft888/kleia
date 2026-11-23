// Package platformauthtest is a scripted double of ports.PlatformAuthenticator:
// it never prompts anyone.
package platformauthtest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.PlatformAuthenticator = (*Fake)(nil)

// ErrNotScripted is what Prompt returns when no result is scripted.
var ErrNotScripted = errors.New("platformauthtest: no prompt result scripted")

// Fake offers Offered with the finger set FingerSet, and answers each prompt
// with the next entry of Results. Set its fields before the lock uses it;
// Prompt and Reasons are safe for concurrent use.
type Fake struct {
	// Offered is the method this machine offers; "" is none.
	Offered ports.PlatformMethod
	// FingerSet is the domain state DomainState returns.
	FingerSet []byte
	// Results are the answers of the next prompts, in order: nil confirms,
	// an error is returned as is.
	Results []error

	mu      sync.Mutex
	reasons []string
}

// Method returns Offered, or none.
func (f *Fake) Method(context.Context) ports.PlatformMethod {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Offered == "" {
		return ports.PlatformNone
	}
	return f.Offered
}

// DomainState returns a copy of FingerSet.
func (f *Fake) DomainState(context.Context) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.FingerSet)
}

// Prompt records reason and returns the next scripted result, ErrNotScripted
// when none is left, or ctx's error when ctx is done.
func (f *Fake) Prompt(ctx context.Context, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reasons = append(f.reasons, reason)
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("platformauthtest: %w", err)
	}
	if len(f.Results) == 0 {
		return ErrNotScripted
	}
	result := f.Results[0]
	f.Results = f.Results[1:]
	return result
}

// Reasons returns the reason of every prompt shown, in order.
func (f *Fake) Reasons() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reasons)
}
