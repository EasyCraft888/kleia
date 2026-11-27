// Package memory is the built-in memory module (E9-4): memory.save stores a
// durable fact the user stated, memory.search finds the saved facts that
// match a few keywords, whatever their case and accents. The memories live
// behind the ports.MemoryStore port (Kleia's database).
//
// No memory is saved during an incognito conversation (ADR 0066, which
// supersedes ADR 0036 § Memory): memory.save stays offered and fails with
// memory.incognito.
//
// Both outputs are trusted: a memory is a fact the model wrote. Saving is a
// side effect, so in a tainted conversation the security core asks the user
// before every save (ADR 0005), which is the defence against poisoning.
package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// ID is the module, and the prefix of its tools.
const ID = "memory"

// Names of the tools.
const (
	SaveName   = ID + ".save"
	SearchName = ID + ".search"
)

// Bounds of the number of memories a search returns.
const (
	defaultResults = 5
	maxResults     = 20
)

const saveSchema = `{
  "type": "object",
  "required": ["text"],
  "properties": {
    "text": {"type": "string", "minLength": 1, "description": "The fact to remember, as one self-contained sentence."}
  },
  "additionalProperties": false
}`

const searchSchema = `{
  "type": "object",
  "required": ["query"],
  "properties": {
    "query": {"type": "string", "minLength": 1, "description": "A few keywords: every word must be in the memory."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 20, "description": "How many memories to return (default 5)."}
  },
  "additionalProperties": false
}`

// textUnavailable is what the model is told when the store fails: never the
// store's own error.
const textUnavailable = "memory is unavailable"

// Manifest is the module's manifest: on by default, nothing to configure.
func Manifest() module.Manifest {
	return module.Manifest{
		ID:               ID,
		EnabledByDefault: true,
		ConfigSchema:     json.RawMessage(`{"type":"object","properties":{}}`),
		DefaultConfig:    json.RawMessage(`{}`),
	}
}

// Conversations loads the conversation a call runs in, to know whether it
// is incognito (ports.ConversationStore satisfies it).
type Conversations interface {
	Load(ctx context.Context, id ports.ConversationID) (ports.Conversation, error)
}

// New creates the tools memory.save and memory.search on this store; now
// stamps the saved memories; memory.save stores nothing while incognito is
// active, nor in a conversation created incognito (ADR 0066), which
// conversations tells — nil: none is. projects tells the project of the
// call's conversation (ADR 0082): inside a project, a memory saved gets it
// and the search finds only its memories; nil: no projects.
func New(store ports.MemoryStore, now func() time.Time, incognito ports.Incognito, conversations Conversations,
	projects ports.ConversationProjects,
) []command.Handler {
	return []command.Handler{
		&saveHandler{store: store, now: now, incognito: incognito, conversations: conversations, projects: projects},
		&searchHandler{store: store, projects: projects},
	}
}

type saveHandler struct {
	store         ports.MemoryStore
	now           func() time.Time
	incognito     ports.Incognito
	conversations Conversations
	projects      ports.ConversationProjects
}

// inIncognito tells whether the call runs while incognito is active or in a
// conversation created incognito: one the History switch kept on disk may be
// reopened with incognito off. A conversation that cannot be read is
// refused too.
func (h *saveHandler) inIncognito(ctx context.Context) (bool, error) {
	if h.incognito != nil && h.incognito.State().Active {
		return true, nil
	}
	inv, ok := command.InvocationFrom(ctx)
	if !ok || inv.Conversation == "" || h.conversations == nil {
		return false, nil
	}
	c, err := h.conversations.Load(ctx, inv.Conversation)
	switch {
	case errors.Is(err, ports.ErrConversationNotFound):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("memory.save: conversation: %w", err)
	}
	return c.Incognito, nil
}

func (h *saveHandler) Spec() command.Spec {
	return command.Spec{
		Name: SaveName,
		Description: "Remember a durable fact the user states about themselves, their contacts or their habits " +
			"(a preference, a role, a recurring constraint), to find it in later conversations. " +
			"Never save a secret: no password, API key, card or account number.",
		InputSchema: json.RawMessage(saveSchema),
	}
}

// Effects: saving changes what later conversations read.
func (h *saveHandler) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Trusted}
}

func (h *saveHandler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("memory.save: %w", command.ErrInvalidArgs)
	}
	text := oneLine(in.Text)
	if text == "" {
		return command.Output{}, fmt.Errorf("memory.save: empty text: %w", command.ErrInvalidArgs)
	}
	incognito, err := h.inIncognito(ctx)
	if err != nil {
		return command.Output{}, failure(ctx)
	}
	if incognito {
		return command.Output{}, fmt.Errorf("no memory is saved during an incognito conversation: %w", errcode.New(errcode.MemoryIncognito))
	}
	within, err := project.Items(ctx, h.projects)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", SaveName, err)
	}
	if _, err := h.store.SaveMemory(ctx, ports.Memory{Text: text, CreatedAt: h.now(), Project: project.Of(within)}); err != nil {
		return command.Output{}, failure(ctx)
	}
	return command.Output{Text: "Saved."}, nil
}

type searchHandler struct {
	store    ports.MemoryStore
	projects ports.ConversationProjects
}

func (h *searchHandler) Spec() command.Spec {
	return command.Spec{
		Name: SearchName,
		Description: "Search your memory of the user (full text, a few keywords) when their preferences, " +
			"their contacts or their habits may matter. Returns a numbered list of the saved facts that match.",
		InputSchema: json.RawMessage(searchSchema),
	}
}

func (h *searchHandler) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

func (h *searchHandler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("memory.search: %w", command.ErrInvalidArgs)
	}
	query := oneLine(in.Query)
	if query == "" {
		return command.Output{}, fmt.Errorf("memory.search: empty query: %w", command.ErrInvalidArgs)
	}
	limit := in.Limit
	if limit <= 0 {
		limit = defaultResults
	}
	limit = min(limit, maxResults)
	within, err := project.Items(ctx, h.projects)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", SearchName, err)
	}
	found, err := h.store.SearchMemories(ctx, query, limit, within)
	if err != nil {
		return command.Output{}, failure(ctx)
	}
	if len(found) == 0 {
		return command.Output{Text: fmt.Sprintf("No memory matches %s.", query)}, nil
	}
	lines := make([]string, 0, len(found))
	for i, m := range found {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, oneLine(m.Text)))
	}
	return command.Output{Text: strings.Join(lines, "\n")}, nil
}

// failure is the error the model is told. A cancelled or expired call keeps
// its context error, for the core to report it as such.
func failure(ctx context.Context) error {
	if ctx.Err() != nil {
		return fmt.Errorf("memory: %w", ctx.Err())
	}
	return errors.New(textUnavailable)
}

// oneLine keeps a text on one line, so a memory cannot forge another one.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
