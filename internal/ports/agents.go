package ports

import "context"

// AgentProfile is a reusable sub-agent (ADR 0061): the format of a
// standard agent and of a user's one. internal/domain/agentprofile parses
// and checks it.
type AgentProfile struct {
	// Name is the agent's name, the slug of a sub-agent's name.
	Name string
	// Description tells the assistant what the agent does.
	Description string
	// Prompt is the agent's system prompt, the body of the file.
	Prompt string
	// Tools are the names of the tools the agent uses.
	Tools []string
	// Model is the "<provider>/<model>" the agent prefers; empty: none, the
	// conversation's model.
	Model string
}

// AgentStore is the port of the user's own agents (E39-3, ADR 0061): one
// profile file per agent, its name the file's. The adapter checks a file on
// load (format, name, the tools a sub-agent never gets) and on save; the
// tools the assistant has now are the caller's to check.
//
// Every refusal is an *errcode.Error with its parameters
// (agent_profile.duplicate_name, agent_profile.not_found and the
// agent_profile.* codes of the format), never human text.
type AgentStore interface {
	// List reads every agent file now, sorted by name; a file in error is
	// listed with its error, never left out.
	List(ctx context.Context) ([]AgentEntry, error)
	// Create adds an agent; its name must be free.
	Create(ctx context.Context, p AgentProfile) error
	// Update replaces the agent of the file name, which may hold a file in
	// error; the profile may rename it, to a free name.
	Update(ctx context.Context, name string, p AgentProfile) error
	// Delete removes the agent of the file name.
	Delete(ctx context.Context, name string) error
}

// AgentEntry is a user's agent file as listed: a valid profile, or the
// error that makes the file unusable.
type AgentEntry struct {
	// Name is the file's name without its extension.
	Name string
	// Profile is the agent, when Err is nil.
	Profile AgentProfile
	// Err is why the file cannot be used as an agent, an *errcode.Error
	// with its code; nil: it can.
	Err error
}
