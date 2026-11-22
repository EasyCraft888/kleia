// Package session runs the agent on the user's conversations: it loads a
// conversation, sends the user's message through the agent loop with the
// conversation's model, saves the result, records the usage, and lets the
// user stop a running request. One request at a time per conversation.
package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Model designates a model of a provider.
type Model struct {
	Provider string
	Model    string
}

// ModelInfo is a model offered to the user.
type ModelInfo struct {
	Model
	// Local: the model runs on this machine or the local network (no cost).
	Local bool
}

// Models gives access to the configured models.
type Models interface {
	// Available lists the models of every provider, in the settings order.
	Available() []ModelInfo
	// LLM returns the port of a provider, ready to serve the given model.
	LLM(provider, model string) (ports.LLM, error)
	// Default returns the default model, false if none is configured.
	Default() (Model, bool)
}

// Usage prices and records the token usage of the model calls
// (cost.Tracker).
type Usage interface {
	// Price computes the cost of a call from the current price grid.
	Price(providerID, model string, u ports.Usage) (cost float64, priced, local bool)
	Record(ctx context.Context, conv ports.ConversationID, providerID, model string, u ports.Usage) error
}

// Deps are the dependencies of a Manager.
type Deps struct {
	Store  ports.ConversationStore
	Models Models
	Usage  Usage       // optional
	Tools  agent.Tools // optional
	Sink   agent.Sink  // events to the interface; optional
	System string
	// Skills are the user's skills (E18, optional): the enabled ones are
	// listed in the system prompt at each message, and the skills.load tool
	// is offered only while one is enabled.
	Skills ports.SkillStore
	// Changed is called once a conversation and its usage have been saved
	// (list and costs refresh).
	Changed func(ports.ConversationID)
	Now     func() time.Time
}

// Manager runs requests on conversations.
type Manager struct {
	d       Deps
	mu      sync.Mutex
	running map[ports.ConversationID]context.CancelFunc
}

// New creates a Manager.
func New(d Deps) (*Manager, error) {
	if d.Store == nil || d.Models == nil {
		return nil, errors.New("session : store et modèles obligatoires")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Changed == nil {
		d.Changed = func(ports.ConversationID) {}
	}
	return &Manager{d: d, running: map[ports.ConversationID]context.CancelFunc{}}, nil
}

// TitleLength is the maximum length of a title taken from the first message.
const TitleLength = 60

// Title derives a conversation title from the first message: its first line,
// cut at TitleLength characters.
func Title(text string) string {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(text), "\n", 2)[0])
	if utf8.RuneCountInString(line) <= TitleLength {
		return line
	}
	r := []rune(line)
	return strings.TrimSpace(string(r[:TitleLength-1])) + "…"
}

// Start sends the user's message and runs the agent in the background. It
// returns at once; the returned channel receives the outcome (nil, or an
// error with a code). A conversation already running is refused with
// errcode.AgentBusy.
func (m *Manager) Start(ctx context.Context, id ports.ConversationID, text string) (<-chan error, error) {
	return m.StartWithSkill(ctx, id, text, "")
}

// StartWithSkill is Start with a skill the user invoked from the composer
// (E18-8): unless skill is "", skills.load runs for that skill before the
// model is called, the user as the caller, through the security core.
func (m *Manager) StartWithSkill(ctx context.Context, id ports.ConversationID, text, skillName string) (<-chan error, error) {
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("session : %w", errcode.New(errcode.CommandInvalidArguments))
	}
	conv, err := m.d.Store.Load(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("session : %w", err)
	}
	model, err := m.model(&conv)
	if err != nil {
		return nil, err
	}
	llm, err := m.d.Models.LLM(model.Provider, model.Model)
	if err != nil {
		return nil, fmt.Errorf("session : %w", errcode.Wrap(errcode.ModelNotConfigured, err))
	}

	m.mu.Lock()
	if _, busy := m.running[id]; busy {
		m.mu.Unlock()
		return nil, fmt.Errorf("session : %w", errcode.New(errcode.AgentBusy))
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	m.running[id] = cancel
	m.mu.Unlock()

	if conv.Title == "" {
		conv.Title = Title(text)
	}
	done := make(chan error, 1)
	go func() {
		defer cancel()
		err := m.run(runCtx, &conv, llm, model, text, skillName)
		m.mu.Lock()
		delete(m.running, id)
		m.mu.Unlock()
		done <- err
		close(done)
	}()
	return done, nil
}

// model returns the conversation's model, the default one for a new
// conversation.
func (m *Manager) model(conv *ports.Conversation) (Model, error) {
	if conv.Provider != "" && conv.Model != "" {
		return Model{Provider: conv.Provider, Model: conv.Model}, nil
	}
	def, ok := m.d.Models.Default()
	if !ok {
		return Model{}, fmt.Errorf("session : %w", errcode.New(errcode.ModelNotConfigured))
	}
	conv.Provider, conv.Model = def.Provider, def.Model
	return def, nil
}

func (m *Manager) run(ctx context.Context, conv *ports.Conversation, llm ports.LLM, model Model, text, skillName string) error {
	first := len(conv.Messages)
	hub := agent.NewHub(func(id ports.ConversationID, e agent.Event) {
		if m.d.Sink != nil {
			m.d.Sink(id, e)
		}
	})
	system, tools, index := m.skills(ctx)
	a, err := agent.New(llm, tools, agent.Config{Model: model.Model, System: system, SkillTokens: skill.Tokens(index)}, agent.WithHub(hub))
	if err != nil {
		return fmt.Errorf("session : %w", err)
	}
	var preload []ports.ToolCall
	if skillName != "" {
		args, err := json.Marshal(map[string]string{"name": skillName})
		if err != nil {
			return fmt.Errorf("session : %w", err)
		}
		preload = append(preload, ports.ToolCall{ID: "skill-" + skillName, Name: skill.LoadTool, Args: args})
	}
	sendErr := a.SendWith(ctx, conv, text, preload...)
	calls := m.price(conv, first, model)
	// The conversation is saved whatever the outcome: the user's message and
	// the partial answer are kept.
	saveCtx := context.WithoutCancel(ctx)
	if err := m.d.Store.Save(saveCtx, *conv); err != nil {
		return errors.Join(sendErr, fmt.Errorf("session : %w", err))
	}
	if sendErr != nil {
		sendErr = fmt.Errorf("session : %w", sendErr)
	}
	// One ledger row per model call: the costs of the messages add up to the
	// conversation's total. Usage is recorded before Changed: a listener
	// refreshing on Changed (the costs screen) then sees the conversation and
	// its usage. A failed record stops the loop but the conversation is saved,
	// so Changed is still called.
	if m.d.Usage != nil {
		for _, u := range calls {
			if err := m.d.Usage.Record(saveCtx, conv.ID, model.Provider, model.Model, u); err != nil {
				sendErr = errors.Join(sendErr, fmt.Errorf("session : %w", err))
				break
			}
		}
	}
	m.d.Changed(conv.ID)
	return sendErr
}

// skills returns the system prompt and the tools of a message: the index of
// the enabled skills is added to the prompt; with none (or no readable
// store), the prompt is unchanged and skills.load is not offered.
func (m *Manager) skills(ctx context.Context) (system string, tools agent.Tools, index string) {
	if m.d.Skills == nil {
		return m.d.System, m.d.Tools, ""
	}
	list, err := m.d.Skills.List(ctx)
	if err != nil {
		list = nil
	}
	index = skill.Index(list)
	if index == "" && m.d.Tools != nil {
		return m.d.System, without{m.d.Tools, skill.LoadTool}, ""
	}
	return skill.WithIndex(m.d.System, list), m.d.Tools, index
}

// without hides one tool: it is neither offered to the model nor run.
type without struct {
	tools agent.Tools
	name  string
}

func (w without) Tools() []ports.ToolSpec {
	all := w.tools.Tools()
	out := make([]ports.ToolSpec, 0, len(all))
	for _, t := range all {
		if t.Name != w.name {
			out = append(out, t)
		}
	}
	return out
}

func (w without) Execute(ctx context.Context, inv command.Invocation, call ports.ToolCall) (command.Result, error) {
	if call.Name == w.name {
		return command.Result{Status: command.StatusUnknownTool, Decision: ports.DecisionNone, Note: "outil inconnu : " + call.Name}, nil
	}
	res, err := w.tools.Execute(ctx, inv, call)
	if err != nil {
		return res, fmt.Errorf("session : %w", err)
	}
	return res, nil
}

// Cancel stops the running request of a conversation, immediately. It
// returns false if nothing was running.
func (m *Manager) Cancel(id ports.ConversationID) bool {
	m.mu.Lock()
	cancel, ok := m.running[id]
	m.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

// Running tells whether a request is running on the conversation.
func (m *Manager) Running(id ports.ConversationID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.running[id]
	return ok
}

// Selection returns the model of a conversation: its own, or the default
// one for a conversation that has none yet. ok is false without any model.
func (m *Manager) Selection(ctx context.Context, id ports.ConversationID) (ModelInfo, bool, error) {
	model := Model{}
	if id != "" {
		conv, err := m.d.Store.Load(ctx, id)
		if err != nil {
			return ModelInfo{}, false, fmt.Errorf("session : %w", err)
		}
		model = Model{Provider: conv.Provider, Model: conv.Model}
	}
	if model.Provider == "" || model.Model == "" {
		def, ok := m.d.Models.Default()
		if !ok {
			return ModelInfo{}, false, nil
		}
		model = def
	}
	return m.info(model), true, nil
}

func (m *Manager) info(model Model) ModelInfo {
	for _, a := range m.d.Models.Available() {
		if a.Model == model {
			return a
		}
	}
	return ModelInfo{Model: model}
}

// SetModel changes the model of a conversation; the next message uses it.
func (m *Manager) SetModel(ctx context.Context, id ports.ConversationID, model Model) error {
	known := false
	for _, a := range m.d.Models.Available() {
		known = known || a.Model == model
	}
	if !known {
		return fmt.Errorf("session : %w", errcode.New(errcode.ModelNotConfigured))
	}
	conv, err := m.d.Store.Load(ctx, id)
	if err != nil {
		return fmt.Errorf("session : %w", err)
	}
	conv.Provider, conv.Model = model.Provider, model.Model
	if err := m.d.Store.Save(ctx, conv); err != nil {
		return fmt.Errorf("session : %w", err)
	}
	m.d.Changed(id)
	return nil
}

// price completes the usage of the assistant messages added by the run with
// the model and the cost at the time of the exchange; a later change of the
// price grid does not change it. It returns the usage of each call.
func (m *Manager) price(conv *ports.Conversation, first int, model Model) []ports.Usage {
	var calls []ports.Usage
	for i := first; i < len(conv.Messages); i++ {
		u := conv.Messages[i].Usage
		if conv.Messages[i].Role != ports.RoleAssistant || u == nil || u.Provider != "" {
			continue
		}
		call := ports.Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens}
		priced := *u
		priced.Provider, priced.Model = model.Provider, model.Model
		if m.d.Usage != nil {
			priced.Cost, priced.Priced, priced.Local = m.d.Usage.Price(model.Provider, model.Model, call)
		}
		conv.Messages[i].Usage = &priced
		calls = append(calls, call)
	}
	return calls
}
