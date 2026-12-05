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
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Model designates a model of a provider.
type Model struct {
	Provider string
	Model    string
}

type modelKey struct{}

// WithModel returns a context carrying the model of the running request:
// what a tool reads to run on the conversation's model (a sub-agent
// without a model of its own, E37-1).
func WithModel(ctx context.Context, model Model) context.Context {
	return context.WithValue(ctx, modelKey{}, model)
}

// ModelFrom returns the model of the running request, false outside one.
func ModelFrom(ctx context.Context) (Model, bool) {
	m, ok := ctx.Value(modelKey{}).(Model)
	return m, ok
}

// ModelInfo is a model offered to the user.
type ModelInfo struct {
	Model
	// Local: the model runs on this machine or the local network (no cost).
	Local bool
	// Capabilities are what the model can do, attachments it reads natively
	// included (E17-3); what is known so far for a server not asked yet.
	Capabilities ports.Capabilities
}

// Models gives access to the configured models.
type Models interface {
	// Available lists the models of every provider, in the settings order.
	Available() []ModelInfo
	// Discover asks the provider what the model can do, when it has to be
	// asked; best effort, the capabilities known so far stay otherwise.
	Discover(ctx context.Context, model Model)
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

// Attachments are the attachments the user registered for a message not
// sent yet (attachment.Keeper).
type Attachments interface {
	// Claim returns the registered attachments of the refs, in order, each
	// under its file name, checked against the limits; an id or a name
	// registered by no one is attachment.not_found.
	Claim(refs []ports.AttachmentRef) ([]ports.AttachmentPart, error)
	// Peek returns them as Claim does, without claiming them: a message
	// to come is estimated (E17-15).
	Peek(refs []ports.AttachmentRef) ([]ports.AttachmentPart, error)
	// Release ends a Claim; saved: the message referencing them is saved.
	Release(ctx context.Context, refs []ports.AttachmentRef, saved bool)
}

// Deps are the dependencies of a Manager.
type Deps struct {
	Store  ports.ConversationStore
	Models Models
	Usage  Usage       // optional
	Tools  agent.Tools // optional
	Sink   agent.Sink  // events to the interface; optional
	// Attachments and Blobs carry the attachments of a message to the agent;
	// optional: without them, a message with attachments is refused.
	Attachments Attachments
	Blobs       agent.Blobs
	// Summaries make the summaries of text attachments over the text
	// budget (E17-9), and the transcripts of audio and video (E17-13);
	// optional: without them, Summarize and Transcribe fail.
	Summaries Summaries
	// Transcriber transcribes audio and video on the provider chosen for
	// transcription (E17-12, ADR 0057); optional: without it, Transcribe
	// is transcription.unavailable.
	Transcriber ports.Transcriber
	// Limits gives the attachment limits of the settings (the text
	// budget); optional: the defaults.
	Limits func() ports.AttachmentLimits
	// Extractor reads the text of the PDFs a model does not read natively
	// (E17-10); nil: such a PDF is attachment.kind_not_supported.
	Extractor ports.TextExtractor
	System    string
	// Skills are the user's skills (E18, optional): the enabled ones are
	// listed in the system prompt at each message, and the skills.load tool
	// is offered only while one is enabled.
	Skills ports.SkillStore
	// Scratchpads are the conversations' scratchpads (ADR 0052, optional):
	// a non-empty one is recalled in the system prompt at each message, so
	// the model finds its working state again.
	Scratchpads ports.ScratchpadStore
	// Settings are the conversations' own settings (ADR 0069, optional):
	// their instructions are added to the system prompt at each message,
	// after the global prompt.
	Settings ports.ConversationSettingsStore
	// Changed is called once a request ended: the conversation and its usage
	// saved, or a refused resume or edit left as stored (list and costs
	// refresh).
	Changed func(ports.ConversationID)
	// Titler titles a conversation after its first turn (F15-5, ADR 0098);
	// optional: nil, the title stays the one taken from the first message.
	Titler Titler
	// Suggester suggests the next message after each turn that ended
	// properly (F15-4, ADR 0098); optional: nil, no suggestion.
	Suggester Suggester
	Now       func() time.Time
}

// Manager runs requests on conversations.
type Manager struct {
	d       Deps
	mu      sync.Mutex
	running map[ports.ConversationID]run
	// summarizing are the summaries being made, by attachment id.
	summarizing map[string]context.CancelFunc
	// transcribing are the transcriptions being made, by attachment id.
	transcribing map[string]context.CancelFunc
	// images are the images prepared for the models, kept across requests.
	images *agent.ImageCache
}

// run is a request in progress: done is closed once it has saved and left.
type run struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// New creates a Manager.
func New(d Deps) (*Manager, error) {
	if d.Store == nil || d.Models == nil {
		return nil, errors.New("session: store and models required")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Changed == nil {
		d.Changed = func(ports.ConversationID) {}
	}
	m := &Manager{
		d: d, running: map[ports.ConversationID]run{},
		summarizing: map[string]context.CancelFunc{}, transcribing: map[string]context.CancelFunc{},
		images: agent.NewImageCache(agent.DefaultImageCacheBytes),
	}
	if d.Summaries != nil {
		// A summary or a transcription of an attachment no one holds any
		// more is cancelled.
		d.Summaries.OnForget(func(id string) {
			m.cancelSummaryOf(id)
			m.cancelTranscriptionOf(id)
		})
	}
	return m, nil
}

// Titler titles a conversation once its first turn ended properly (F15-5).
type Titler interface {
	// Title is given the conversation as saved at the end of its first
	// turn, which ended properly (not failed, not cancelled). It returns at
	// once: the title is written in the background, or not at all.
	Title(ctx context.Context, conversation ports.Conversation)
}

// Suggester suggests the user's next message once a turn ended properly
// (F15-4).
type Suggester interface {
	// Suggest is given the conversation as saved at the end of a turn that
	// ended properly (not failed, not cancelled). It returns at once: the
	// suggestion is made in the background, or not at all.
	Suggest(ctx context.Context, conversation ports.Conversation)
}

// TitleLength is the maximum length of a title taken from the first message.
const TitleLength = 60

// Title derives a conversation title from the first message: its first line,
// cut at TitleLength characters (CutTitle). A message without text is titled
// after its first attachment.
func Title(text string, attachments ...ports.AttachmentPart) string {
	if strings.TrimSpace(text) == "" && len(attachments) > 0 {
		text = attachments[0].Name
	}
	return CutTitle(strings.SplitN(strings.TrimSpace(text), "\n", 2)[0])
}

// CutTitle is line trimmed and cut at TitleLength characters, a cut one
// ending with "…".
func CutTitle(line string) string {
	line = strings.TrimSpace(line)
	if utf8.RuneCountInString(line) <= TitleLength {
		return line
	}
	r := []rune(line)
	return strings.TrimSpace(string(r[:TitleLength-1])) + "…"
}

// Start sends the user's message, with the registered attachments of refs
// (id and file name) in that order, and runs the agent in the background. A
// message needs a text or at least one attachment. It returns at once; the
// returned channel receives the outcome (nil, or an error with a code). A
// conversation already running is refused with errcode.AgentBusy.
func (m *Manager) Start(ctx context.Context, id ports.ConversationID, text string, refs ...ports.AttachmentRef) (<-chan error, error) {
	return m.StartWithSkill(ctx, id, text, "", refs...)
}

// StartWithSkill is Start with a skill the user invoked from the composer
// (E18-8): unless skill is "", skills.load runs for that skill before the
// model is called, the user as the caller, through the security core.
func (m *Manager) StartWithSkill(ctx context.Context, id ports.ConversationID, text, skillName string, refs ...ports.AttachmentRef) (<-chan error, error) {
	if strings.TrimSpace(text) == "" && len(refs) == 0 {
		return nil, fmt.Errorf("session: %w", errcode.New(errcode.CommandInvalidArguments))
	}
	// Claimed before m.mu: the Keeper's lock (a large registration) never
	// blocks Cancel or the other conversations.
	attachments, err := m.claim(refs)
	if err != nil {
		return nil, err
	}
	slot, err := m.reserve(ctx, id)
	if err != nil {
		m.release(ctx, refs, false)
		return nil, err
	}
	history, llm, model, err := m.open(ctx, id)
	if err == nil {
		err = m.settleText(ctx, llm, attachments)
	}
	if err != nil {
		m.free(id, slot)
		m.release(ctx, refs, false)
		return nil, err
	}
	if history.Title == "" {
		history.Title = Title(text, attachments...)
	}
	return m.launch(id, slot, &history, llm, model, message{text: text, skill: skillName, refs: refs, attachments: attachments}), nil
}

// Resume resumes the failed turn of a conversation (ADR 0089): its failure
// marker, the last message, is removed and the loop runs again on the
// history as it stands, on the conversation's current model. It returns at
// once, as Start does. A conversation whose last message is not a failure
// marker, or whose history the model cannot go on from
// (conversation.Resumable), is refused with errcode.AgentNotResumable and
// left as stored; one already running with errcode.AgentBusy. The marker is
// removed in memory only: the save at the end of the run writes its removal
// with the new messages.
func (m *Manager) Resume(ctx context.Context, id ports.ConversationID) (<-chan error, error) {
	slot, err := m.reserve(ctx, id)
	if err != nil {
		return nil, err
	}
	history, err := m.d.Store.Load(ctx, id)
	if err != nil {
		m.free(id, slot)
		return nil, fmt.Errorf("session: %w", err)
	}
	if !conversation.DropFailure(&history) || !conversation.Resumable(history) {
		m.free(id, slot)
		return nil, fmt.Errorf("session: %w", errcode.New(errcode.AgentNotResumable))
	}
	model, llm, err := m.llm(&history)
	if err != nil {
		m.free(id, slot)
		return nil, err
	}
	return m.launch(id, slot, &history, llm, model, message{resume: true}), nil
}

// Edit sends again, with a new text, the message the user wrote at index in
// the history (ADR 0090): the history is cut before it in memory
// (conversation.Rewind) and the message runs again with the new text and its
// attachments as stored, checked again like a new message's. It returns at
// once, as Start does. A position that names no message the user wrote, or a
// blank text with no attachment, is errcode.CommandInvalidArguments; a
// conversation already running errcode.AgentBusy. A kept document the
// current model cannot read with no choice made (over its text budget, or a
// PDF without a text layer) is refused at once, as Start refuses it; one
// already settled with a stored choice is not. A refused request leaves the
// conversation as stored: the cut is saved only with the new turn.
func (m *Manager) Edit(ctx context.Context, id ports.ConversationID, index int, text string) (<-chan error, error) {
	slot, err := m.reserve(ctx, id)
	if err != nil {
		return nil, err
	}
	history, err := m.d.Store.Load(ctx, id)
	if err != nil {
		m.free(id, slot)
		return nil, fmt.Errorf("session: %w", err)
	}
	kept, ok := conversation.Rewind(&history, index)
	if !ok || (strings.TrimSpace(text) == "" && len(kept) == 0) {
		m.free(id, slot)
		return nil, fmt.Errorf("session: %w", errcode.New(errcode.CommandInvalidArguments))
	}
	model, llm, err := m.llm(&history)
	if err == nil {
		err = m.settleText(ctx, llm, attachmentsOf(kept))
	}
	if err != nil {
		m.free(id, slot)
		return nil, err
	}
	return m.launch(id, slot, &history, llm, model, message{edit: true, text: text, kept: kept}), nil
}

// attachmentsOf returns the attachments among the parts, in order.
func attachmentsOf(parts []ports.Part) []ports.AttachmentPart {
	attachments := make([]ports.AttachmentPart, 0, len(parts))
	for _, part := range parts {
		if attachment, ok := part.(ports.AttachmentPart); ok {
			attachments = append(attachments, attachment)
		}
	}
	return attachments
}

// open loads a conversation and the model it runs on.
func (m *Manager) open(ctx context.Context, id ports.ConversationID) (ports.Conversation, ports.LLM, Model, error) {
	history, err := m.d.Store.Load(ctx, id)
	if err != nil {
		return ports.Conversation{}, nil, Model{}, fmt.Errorf("session: %w", err)
	}
	model, llm, err := m.llm(&history)
	if err != nil {
		return ports.Conversation{}, nil, Model{}, err
	}
	return history, llm, model, nil
}

// llm returns the conversation's model (see model) and its client.
func (m *Manager) llm(history *ports.Conversation) (Model, ports.LLM, error) {
	model, err := m.model(history)
	if err != nil {
		return Model{}, nil, err
	}
	llm, err := m.d.Models.LLM(model.Provider, model.Model)
	if err != nil {
		return Model{}, nil, fmt.Errorf("session: %w", errcode.Wrap(errcode.ModelNotConfigured, err))
	}
	return model, llm, nil
}

// reserve takes the conversation's slot, one request at a time, before the
// conversation is loaded: a request that loads it once another has started
// is refused with errcode.AgentBusy, so a stale copy never overwrites a
// save. From then on, the request is running: Cancel and Stop reach it.
func (m *Manager) reserve(ctx context.Context, id ports.ConversationID) (run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, busy := m.running[id]; busy {
		return run{}, fmt.Errorf("session: %w", errcode.New(errcode.AgentBusy))
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	slot := run{ctx: runCtx, cancel: cancel, done: make(chan struct{})}
	m.running[id] = slot
	return slot, nil
}

// free gives the slot of a request back, once it has left or was refused.
func (m *Manager) free(id ports.ConversationID, slot run) {
	m.mu.Lock()
	delete(m.running, id)
	m.mu.Unlock()
	slot.cancel()
	close(slot.done)
}

// launch runs the request in the background, in the slot reserved for it.
func (m *Manager) launch(id ports.ConversationID, slot run, history *ports.Conversation, llm ports.LLM, model Model, request message) <-chan error {
	done := make(chan error, 1)
	go func() {
		err := m.run(slot.ctx, history, llm, model, request)
		m.free(id, slot)
		done <- err
		close(done)
	}()
	return done
}

// claim takes the registered attachments of a message.
func (m *Manager) claim(refs []ports.AttachmentRef) ([]ports.AttachmentPart, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	if m.d.Attachments == nil {
		return nil, fmt.Errorf("session: %w", errcode.New(errcode.AttachmentNotFound, "id", refs[0].ID))
	}
	parts, err := m.d.Attachments.Claim(refs)
	if err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	return parts, nil
}

// model returns the conversation's model, the default one for a new
// conversation or for one whose model is no longer offered (a provider
// removed, a model unticked).
func (m *Manager) model(conv *ports.Conversation) (Model, error) {
	if own := (Model{Provider: conv.Provider, Model: conv.Model}); m.usable(own) {
		return own, nil
	}
	def, ok := m.d.Models.Default()
	if !ok {
		return Model{}, fmt.Errorf("session: %w", errcode.New(errcode.ModelNotConfigured))
	}
	conv.Provider, conv.Model = def.Provider, def.Model
	return def, nil
}

// message is what the user sends: the text, a skill invoked from the
// composer, and the registered attachments with their refs; or, with resume,
// nothing new: the failed turn goes on (ADR 0089); or, with edit, a message
// sent again with a new text and the attachments it kept (ADR 0090).
type message struct {
	resume      bool
	edit        bool
	kept        []ports.Part
	text        string
	skill       string
	refs        []ports.AttachmentRef
	attachments []ports.AttachmentPart
}

func (m *Manager) run(ctx context.Context, conv *ports.Conversation, llm ports.LLM, model Model, msg message) error {
	ids := msg.refs
	// The tools of the request know its model (a sub-agent runs on it).
	ctx = WithModel(ctx, model)
	// What the model reads (attachments, tools) is known before the call.
	m.d.Models.Discover(ctx, model)
	first := len(conv.Messages)
	hub := agent.NewHub(func(id ports.ConversationID, e agent.Event) {
		if m.d.Sink != nil {
			m.d.Sink(id, e)
		}
	})
	system, tools, index := m.skills(ctx)
	system = m.scratchpad(ctx, system, conv.ID)
	system = m.instructions(ctx, system, conv.ID)
	a, err := agent.New(llm, tools, agent.Config{Model: model.Model, System: system, SkillTokens: skill.Tokens(index)}, agent.WithHub(hub), agent.WithBlobs(m.d.Blobs), agent.WithImageCache(m.images), agent.WithAttachmentLimits(m.limits()), agent.WithTextExtractor(m.d.Extractor))
	if err != nil {
		m.release(ctx, ids, false)
		return fmt.Errorf("session: %w", err)
	}
	parts := make([]ports.Part, len(msg.attachments), len(msg.attachments)+len(msg.kept))
	for i, p := range msg.attachments {
		parts[i] = p
	}
	parts = append(parts, msg.kept...)
	m.markExternal(conv, msg.refs)
	var preload []ports.ToolCall
	if msg.skill != "" {
		args, err := json.Marshal(map[string]string{"name": msg.skill})
		if err != nil {
			m.release(ctx, ids, false)
			return fmt.Errorf("session: %w", err)
		}
		preload = append(preload, ports.ToolCall{ID: "skill-" + msg.skill, Name: skill.LoadTool, Args: args})
	}
	// The message's scope (ADR 0061): a sub-agent started in it works until
	// the message ends. Once the loop returned, what still works is stopped
	// and waited for, and what each one left is written back on the call
	// that started it, before the pricing and the save.
	scope := newTurn(ctx)
	var sendErr error
	if msg.resume {
		sendErr = a.Resume(ports.WithTurnScope(ctx, scope), conv)
	} else {
		sendErr = a.SendParts(ports.WithTurnScope(ctx, scope), conv, msg.text, parts, preload...)
	}
	for callID, late := range scope.close() {
		conversation.SetLateResult(conv, callID, late)
	}
	if msg.resume && refused(sendErr) {
		// Refused by the agent, nothing ran: the conversation stays as
		// stored, its marker included (ADR 0089: refused, never repaired).
		m.d.Changed(conv.ID)
		return fmt.Errorf("session: %w", sendErr)
	}
	// The agent added the user's message unless it refused it.
	added := len(conv.Messages) > first
	if msg.edit && !added {
		// An edited message refused: nothing is saved, or the cut history
		// would be stored without its new message (ADR 0090).
		m.d.Changed(conv.ID)
		return fmt.Errorf("session: %w", sendErr)
	}
	calls := m.price(conv, first, model)
	// A turn that failed leaves its marker, in the same save (ADR 0089); a
	// message refused before it was added leaves none.
	if sendErr != nil && (added || msg.resume) {
		conversation.Append(conv, conversation.FailureMessage(agent.Failure(sendErr)), m.d.Now())
	}
	// The conversation is saved whatever the outcome: the user's message and
	// the partial answer are kept.
	saveCtx := context.WithoutCancel(ctx)
	if err := m.d.Store.Save(saveCtx, *conv); err != nil {
		m.release(ctx, ids, false)
		return errors.Join(sendErr, fmt.Errorf("session: %w", err))
	}
	// Saved: the database references the attachments from now on.
	m.release(ctx, ids, added)
	// A turn ended properly: neither failed nor cancelled, and it added to
	// the conversation (a resume adds the rest of the failed turn). The
	// light model may suggest the next message, in the background (F15-4).
	ended := sendErr == nil && (added || msg.resume)
	// The conversation's first turn, ended properly: the light model may
	// write its title, in the background (F15-5). A fork, a resumed or an
	// edited turn never trigger it.
	titled := ended && first == 0 && !msg.resume && !msg.edit
	if sendErr != nil {
		sendErr = fmt.Errorf("session: %w", sendErr)
	}
	// One ledger row per model call: the costs of the messages add up to the
	// conversation's total. Usage is recorded before Changed: a listener
	// refreshing on Changed (the costs screen) then sees the conversation and
	// its usage. A failed record stops the loop but the conversation is saved,
	// so Changed is still called.
	if m.d.Usage != nil {
		for _, u := range calls {
			if err := m.d.Usage.Record(saveCtx, conv.ID, model.Provider, model.Model, u); err != nil {
				sendErr = errors.Join(sendErr, fmt.Errorf("session: %w", err))
				break
			}
		}
	}
	m.d.Changed(conv.ID)
	if titled && m.d.Titler != nil {
		m.d.Titler.Title(saveCtx, *conv)
	}
	if ended && m.d.Suggester != nil {
		m.d.Suggester.Suggest(saveCtx, *conv)
	}
	return sendErr
}

// refused tells whether the agent refused to resume the history.
func refused(err error) bool {
	coded, ok := errcode.As(err)
	return ok && coded.Code == errcode.AgentNotResumable
}

// markExternal marks the conversation contaminated when the message holds
// an attachment of external content (an artifact read back, ADR 0088),
// before the model reads it: its tool calls are under the rules of a
// contaminated conversation, and the mark is saved with it.
func (m *Manager) markExternal(conv *ports.Conversation, refs []ports.AttachmentRef) {
	if conv.Contaminated || !slices.ContainsFunc(refs, func(ref ports.AttachmentRef) bool { return ref.External }) {
		return
	}
	conversation.MarkContaminated(conv)
	if m.d.Sink != nil {
		m.d.Sink(conv.ID, agent.Contaminated{})
	}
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

// scratchpad adds to the system prompt a one-line recall of the
// conversation's scratchpad, if it has a non-empty one: its size and date,
// not its content (the model reads it with scratchpad.read when it needs
// it). An unreadable store adds nothing.
func (m *Manager) scratchpad(ctx context.Context, system string, id ports.ConversationID) string {
	if m.d.Scratchpads == nil {
		return system
	}
	p, err := m.d.Scratchpads.Scratchpad(ctx, id)
	if err != nil || p.Content == "" {
		return system
	}
	return system + "\n\n" + ScratchpadRecall(len(p.Content), p.UpdatedAt)
}

// ScratchpadRecall is the line recalling a non-empty scratchpad in the
// system prompt.
func ScratchpadRecall(size int, updated time.Time) string {
	return fmt.Sprintf("This conversation has a scratchpad (%d bytes, updated %s): your working notes for it. "+
		"Call scratchpad.read before resuming a task.", size, updated.UTC().Format(time.RFC3339))
}

// instructions adds to the system prompt the conversation's own
// instructions (ADR 0069), under InstructionsHeading, after the global
// prompt. They are read at each message, so a change applies from the next
// one. Blank instructions or an unreadable store add nothing.
func (m *Manager) instructions(ctx context.Context, system string, id ports.ConversationID) string {
	if m.d.Settings == nil {
		return system
	}
	s, _, err := m.d.Settings.ConversationSettings(ctx, id)
	text := strings.TrimSpace(s.Instructions)
	if err != nil || text == "" {
		return system
	}
	return system + "\n\n" + InstructionsHeading + "\n" + text
}

// InstructionsHeading introduces the conversation's instructions in the
// system prompt.
const InstructionsHeading = "The user's instructions for this conversation:"

// without hides one tool: it is neither offered to the model nor run.
type without struct {
	tools agent.Tools
	name  string
}

func (w without) Tools(ctx context.Context, conv ports.ConversationID) []ports.ToolSpec {
	all := w.tools.Tools(ctx, conv)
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
		return command.Result{Status: command.StatusUnknownTool, Decision: ports.DecisionNone, Note: "unknown tool: " + call.Name}, nil
	}
	res, err := w.tools.Execute(ctx, inv, call)
	if err != nil {
		return res, fmt.Errorf("session: %w", err)
	}
	return res, nil
}

// Describe reads a call as the tools do: hiding a tool from the model does
// not change how its calls read (F1-8).
func (w without) Describe(name string, arguments json.RawMessage) (string, bool) {
	return w.tools.Describe(name, arguments)
}

func (m *Manager) release(ctx context.Context, ids []ports.AttachmentRef, saved bool) {
	if len(ids) > 0 && m.d.Attachments != nil {
		// Released even when the request was cancelled.
		m.d.Attachments.Release(context.WithoutCancel(ctx), ids, saved)
	}
}

// Cancel stops the running request of a conversation, immediately. It
// returns false if nothing was running.
func (m *Manager) Cancel(id ports.ConversationID) bool {
	m.mu.Lock()
	r, ok := m.running[id]
	m.mu.Unlock()
	if ok {
		r.cancel()
	}
	return ok
}

// Stop cancels the running request of a conversation and waits until it has
// left, so that nothing saves the conversation afterwards (deleting it). It
// returns at once if nothing runs, and the context's error if it ends first.
func (m *Manager) Stop(ctx context.Context, id ports.ConversationID) error {
	m.mu.Lock()
	r, ok := m.running[id]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	r.cancel()
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("session: %w", ctx.Err())
	}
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
			return ModelInfo{}, false, fmt.Errorf("session: %w", err)
		}
		model = Model{Provider: conv.Provider, Model: conv.Model}
	}
	if !m.usable(model) {
		def, ok := m.d.Models.Default()
		if !ok {
			return ModelInfo{}, false, nil
		}
		model = def
	}
	return m.info(model), true, nil
}

// usable: a conversation's model can still serve it, offered in the
// settings or the default model.
func (m *Manager) usable(model Model) bool {
	if model.Provider == "" || model.Model == "" {
		return false
	}
	for _, a := range m.d.Models.Available() {
		if a.Model == model {
			return true
		}
	}
	def, ok := m.d.Models.Default()
	return ok && def == model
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
		return fmt.Errorf("session: %w", errcode.New(errcode.ModelNotConfigured))
	}
	conv, err := m.d.Store.Load(ctx, id)
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	previous := Model{Provider: conv.Provider, Model: conv.Model}
	conv.Provider, conv.Model = model.Provider, model.Model
	if err := m.d.Store.Save(ctx, conv); err != nil {
		return fmt.Errorf("session: %w", err)
	}
	m.d.Changed(id)
	if previous != model {
		m.d.Models.Discover(ctx, model)
		m.noticeOmitted(&conv, model)
	}
	return nil
}

// noticeOmitted tells the user, once at the switch, that the new model
// cannot read the earlier images of the conversation: the agent gives it
// their file name instead.
func (m *Manager) noticeOmitted(conv *ports.Conversation, model Model) {
	unreadable := agent.Unreadable(summary.Context(conv), m.info(model).Capabilities)
	if len(unreadable) == 0 || m.d.Sink == nil {
		return
	}
	var names []string
	for _, n := range unreadable {
		if n != "" {
			names = append(names, n)
		}
	}
	m.d.Sink(conv.ID, agent.Notice{Code: errcode.AttachmentImagesOmitted, Params: map[string]string{
		"model": model.Model, "count": strconv.Itoa(len(unreadable)), "names": strings.Join(names, ", "),
	}})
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
		call := ports.Usage{
			InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
			CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
			Cost: u.Cost, Reported: u.Reported,
		}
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
