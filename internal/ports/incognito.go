package ports

import "context"

// IncognitoState is the incognito mode as the rest of the application sees
// it: whether it is on, and the switches in effect. Switches are only
// meaningful while Active; they are the ones frozen at activation.
type IncognitoState struct {
	Active   bool
	Switches IncognitoSettings
}

// Incognito is the single place that knows whether incognito is on (ADR
// 0030). Activation lives in memory only: it is never persisted, journaled
// or logged. A layer asks State and, when Active and its switch is set,
// suspends its recording, never its checks.
type Incognito interface {
	// State returns the current state.
	State() IncognitoState
	// Activate turns incognito on, freezing the switches of the settings.
	Activate(ctx context.Context) error
	// Deactivate turns incognito off.
	Deactivate(ctx context.Context) error
	// Subscribe returns a channel of the state after every change, and the
	// function that ends the subscription.
	Subscribe() (<-chan IncognitoState, func())
}
