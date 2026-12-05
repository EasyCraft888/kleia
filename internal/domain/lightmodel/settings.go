// Package lightmodel is the one way the core's micro-features reach the
// light model (ADR 0098): a fast and cheap model for short calls, the
// suggestion of the next message, the title of a conversation, the summary
// of a command to confirm. It resolves the model the user chose, or the
// Kleia toolkit's when it offers one, reads each micro-feature's switch,
// cuts the input and caps the answer, prices and records each call with no
// conversation, and answers nothing when a call fails: a micro-feature
// helps, it is never needed.
package lightmodel

import (
	"github.com/easycraft/kleia/internal/ports"
)

// Feature is a micro-feature of the light model, by the name of its switch
// in the settings.
type Feature string

// The micro-features.
const (
	// Suggestions is the suggestion of the next message: it sends the last
	// message and the last reply of the conversation.
	Suggestions Feature = "suggestions"
	// Titles is the title of a conversation: it sends the first message
	// and the first reply.
	Titles Feature = "titles"
	// CommandSummaries is the summary of a command to confirm (ADR 0070):
	// it sends the command.
	CommandSummaries Feature = "command_summaries"
)

// Features are the micro-features, in the order of the settings.
func Features() []Feature { return []Feature{Suggestions, Titles, CommandSummaries} }

// Valid tells whether feature is a micro-feature.
func (feature Feature) Valid() bool {
	switch feature {
	case Suggestions, Titles, CommandSummaries:
		return true
	}
	return false
}

// ToolkitOffers tells whether the Kleia toolkit offers a light model in
// settings: the toolkit is in use (a capability names it,
// ports.ToolkitUsers) and it advertises the light model (advertises).
func ToolkitOffers(settings ports.Settings, advertises bool) bool {
	return advertises && len(ports.ToolkitUsers(settings)) > 0
}

// Effective is the light model in force: the user's choice, otherwise the
// Kleia toolkit when it offers one (offers, ToolkitOffers), otherwise none
// (not Chosen).
func Effective(settings ports.Settings, offers bool) ports.CapabilityChoice {
	if settings.LightModel.Chosen() {
		return settings.LightModel.CapabilityChoice
	}
	if offers {
		return ports.CapabilityChoice{Provider: ports.KleiaToolkit}
	}
	return ports.CapabilityChoice{}
}

// Default is the situation's default of a switch left absent: on when the
// light model in force is the toolkit that offers one, off otherwise.
func Default(settings ports.Settings, offers bool) bool {
	return offers && Effective(settings, offers).Provider == ports.KleiaToolkit
}

// Stored is the switch of feature as the settings hold it: nil when absent.
func Stored(lightModel ports.LightModelSettings, feature Feature) *bool {
	switch feature {
	case Suggestions:
		return lightModel.Suggestions
	case Titles:
		return lightModel.Titles
	case CommandSummaries:
		return lightModel.CommandSummaries
	}
	return nil
}

// Enabled tells whether feature is on: there is a light model in force, and
// its switch is on, explicitly or by the situation's default.
func Enabled(settings ports.Settings, offers bool, feature Feature) bool {
	if !Effective(settings, offers).Chosen() {
		return false
	}
	if stored := Stored(settings.LightModel, feature); stored != nil {
		return *stored
	}
	return Default(settings, offers)
}

// WithSwitch is lightModel with the switch of feature set to on: absent when
// on is the situation's default (byDefault), explicit otherwise. Only a
// value that differs from the default is written (ADR 0098).
func WithSwitch(lightModel ports.LightModelSettings, feature Feature, on, byDefault bool) ports.LightModelSettings {
	out := lightModel.Clone()
	var value *bool
	if on != byDefault {
		value = &on
	}
	switch feature {
	case Suggestions:
		out.Suggestions = value
	case Titles:
		out.Titles = value
	case CommandSummaries:
		out.CommandSummaries = value
	}
	return out
}
