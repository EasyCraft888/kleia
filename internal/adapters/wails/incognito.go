package wails

import (
	"context"

	"github.com/easycraft/kleia/internal/ports"
)

// IncognitoChangedEvent carries the new ports.IncognitoState each time
// incognito is turned on or off.
const IncognitoChangedEvent = "incognito:changed"

// CurrentConversationEvent carries the id (a string) of the conversation that
// became current when incognito was turned on or off (E15-3).
const CurrentConversationEvent = "conversation:current"

// IncognitoService lets the user turn incognito on and off (ADR 0036). It is
// a direct action of the user: no tool exposes incognito, so the model can
// neither read nor change it.
type IncognitoService struct {
	gated
	mode ports.Incognito
}

// NewIncognitoService creates the service and forwards every change of the
// mode to emit, for the lifetime of the process.
func NewIncognitoService(mode ports.Incognito, emit func(name string, data any)) *IncognitoService {
	changes, _ := mode.Subscribe()
	go func() {
		for st := range changes {
			emit(IncognitoChangedEvent, st)
		}
	}()
	return &IncognitoService{mode: mode}
}

// State returns whether incognito is on and the switches in effect.
func (s *IncognitoService) State() (ports.IncognitoState, error) {
	if err := s.closed(); err != nil {
		return ports.IncognitoState{}, err
	}
	return s.mode.State(), nil
}

// Activate turns incognito on.
func (s *IncognitoService) Activate(ctx context.Context) error {
	if err := s.closed(); err != nil {
		return err
	}
	return fail(s.mode.Activate(ctx))
}

// Deactivate turns incognito off.
func (s *IncognitoService) Deactivate(ctx context.Context) error {
	if err := s.closed(); err != nil {
		return err
	}
	return fail(s.mode.Deactivate(ctx))
}
