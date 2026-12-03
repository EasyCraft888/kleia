package ports_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// causeError is a provider's own error, kept in the chain behind the
// sentinel.
type causeError struct{ status int }

func (cause *causeError) Error() string { return fmt.Sprintf("HTTP %d", cause.status) }

// A ModelError names its provider and unwraps to both the sentinel and the
// provider's own error.
func TestModelErrorUnwrapsToTheSentinelAndTheCause(t *testing.T) {
	err := error(&ports.ModelError{
		Provider: "anthropic",
		Err:      fmt.Errorf("%w: %w", ports.ErrModelUnauthorized, &causeError{status: 401}),
	})
	if !errors.Is(err, ports.ErrModelUnauthorized) {
		t.Errorf("errors.Is(ErrModelUnauthorized) = false for %v", err)
	}
	if errors.Is(err, ports.ErrModelNotFound) {
		t.Errorf("errors.Is(ErrModelNotFound) = true for %v", err)
	}
	var cause *causeError
	if !errors.As(err, &cause) || cause.status != 401 {
		t.Errorf("the provider's error is lost from the chain of %v", err)
	}
	var modelError *ports.ModelError
	if !errors.As(fmt.Errorf("after 2 attempts: %w", err), &modelError) || modelError.Provider != "anthropic" {
		t.Errorf("the provider is lost from the chain of %v", err)
	}
	if got, want := err.Error(), "model provider anthropic: model: unauthorized: HTTP 401"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	unnamed := &ports.ModelError{Err: errors.New("boom")}
	if got, want := unnamed.Error(), "model provider: boom"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}
