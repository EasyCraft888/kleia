package platformauthtest_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/platformauthtest"
)

func TestFakeAnswersAsScripted(t *testing.T) {
	ctx := context.Background()
	f := &platformauthtest.Fake{}
	if got := f.Method(ctx); got != ports.PlatformNone {
		t.Errorf("method %q, expected none", got)
	}
	f.Offered, f.FingerSet = ports.PlatformTouchID, []byte("set")
	f.Results = []error{nil, ports.ErrPlatformDeclined}
	if got := f.Method(ctx); got != ports.PlatformTouchID {
		t.Errorf("method %q", got)
	}
	state := f.DomainState(ctx)
	state[0] = 'x'
	if string(f.DomainState(ctx)) != "set" {
		t.Error("the domain state is not a copy")
	}
	if err := f.Prompt(ctx, "one"); err != nil {
		t.Errorf("first prompt: %v", err)
	}
	if err := f.Prompt(ctx, "two"); !errors.Is(err, ports.ErrPlatformDeclined) {
		t.Errorf("second prompt: %v", err)
	}
	if err := f.Prompt(ctx, "three"); !errors.Is(err, platformauthtest.ErrNotScripted) {
		t.Errorf("unscripted prompt: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := f.Prompt(cancelled, "four"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled prompt: %v", err)
	}
	if got := f.Reasons(); !slices.Equal(got, []string{"one", "two", "three", "four"}) {
		t.Errorf("reasons %q", got)
	}
}
