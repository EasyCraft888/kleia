package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/ports"
)

// Tools est l'accès aux outils : le registre du cœur, dont chaque exécution
// passe par une Command.
type Tools interface {
	Tools() []ports.ToolSpec
	Execute(ctx context.Context, inv command.Invocation, call ports.ToolCall) (command.Result, error)
}

// DefaultMaxTurns est le nombre maximum d'appels au modèle par message de
// l'utilisateur, si Config n'en fixe pas.
const DefaultMaxTurns = 20

// ErrTurnLimit est renvoyée quand la boucle atteint la limite de tours sans
// réponse finale du modèle.
var ErrTurnLimit = errors.New("limite de tours atteinte")

// ErrModel is attached to the errors returned by the model provider (call or
// stream failure), so the interface can tell them apart.
var ErrModel = errors.New("agent : échec du modèle")

// modelError wraps a provider error with ErrModel.
type modelError struct {
	op  string
	err error
}

func (e *modelError) Error() string   { return "agent : " + e.op + " : " + e.err.Error() }
func (e *modelError) Unwrap() []error { return []error{ErrModel, e.err} }

// TurnLimitError précise la limite atteinte.
type TurnLimitError struct {
	Max int
}

func (e *TurnLimitError) Error() string {
	return fmt.Sprintf("agent : %d tours sans réponse finale du modèle, la demande a été interrompue pour éviter une boucle infinie", e.Max)
}

// Is rattache l'erreur à ErrTurnLimit.
func (e *TurnLimitError) Is(target error) bool { return target == ErrTurnLimit }

// Config règle la boucle de l'agent.
type Config struct {
	Model       string
	System      string
	MaxTokens   int
	Temperature *float64
	MaxTurns    int // appels au modèle par message ; zéro : DefaultMaxTurns
	// SkillTokens estimates the tokens of the skill index in System (E18-9).
	SkillTokens int
}

// Agent exécute la boucle de l'agent. Un même Agent sert plusieurs
// conversations ; une conversation ne doit recevoir qu'un Send à la fois.
type Agent struct {
	llm    ports.LLM
	tools  Tools
	cfg    Config
	hub    *Hub
	sum    *summary.Summarizer
	blobs  Blobs
	images *ImageCache
	limits ports.AttachmentLimits
	// extractor reads the text of the PDFs a model does not read natively.
	extractor ports.TextExtractor
	now       func() time.Time
}

// Option règle un Agent à sa création.
type Option func(*Agent)

// WithSummarizer résume les anciens messages des longues conversations avant
// chaque appel au modèle.
func WithSummarizer(s *summary.Summarizer) Option {
	return func(a *Agent) { a.sum = s }
}

// WithHub diffuse les événements de la boucle par le Hub.
func WithHub(h *Hub) Option {
	return func(a *Agent) { a.hub = h }
}

// New crée un agent. tools peut être nil : le modèle ne reçoit alors aucun
// outil.
func New(llm ports.LLM, tools Tools, cfg Config, opts ...Option) (*Agent, error) {
	if llm == nil {
		return nil, errors.New("agent : LLM absent")
	}
	if cfg.MaxTurns <= 0 {
		cfg.MaxTurns = DefaultMaxTurns
	}
	a := &Agent{llm: llm, tools: tools, cfg: cfg, now: time.Now}
	for _, o := range opts {
		o(a)
	}
	return a, nil
}

// Send ajoute le message de l'utilisateur à la conversation et fait tourner la
// boucle jusqu'à la réponse du modèle, ajoutée elle aussi à l'historique.
// attachments are the parts the user joined to the message (ImagePart,
// AttachmentPart), in the order the user attached them: one the model cannot
// read refuses the message with errcode.AttachmentUnsupportedByModel, more
// images than the model takes in one request with
// errcode.AttachmentTooManyImages or errcode.AttachmentImagesTooLarge (the
// new message alone; earlier images over the limits are left out of the
// request, with an errcode.AttachmentImagesTrimmed notice), and
// one Kleia cannot give the model with errcode.AttachmentKindNotSupported,
// errcode.AttachmentNotFound, errcode.AttachmentImageTooLarge or
// errcode.AttachmentImageUnreadable, before it is added. A text over the
// text budget the user chose nothing for is refused with
// errcode.AttachmentOverBudget. A message with attachments may have no
// text.
//
// L'annulation de ctx interrompt l'appel au modèle ou l'outil en cours ; Send
// renvoie alors une erreur rattachée à context.Canceled. Au-delà de
// Config.MaxTurns appels au modèle, Send renvoie une TurnLimitError.
func (a *Agent) Send(ctx context.Context, conv *ports.Conversation, text string, attachments ...ports.Part) error {
	return a.SendParts(ctx, conv, text, attachments)
}

// SendWith is Send, with tool calls the user asked for (a skill invoked
// from the composer, E18-8): they run through the tools, the user as the
// caller, right after the user's message and before the model is called;
// the call and its result join the history like a call of the model, so
// every provider reads the same messages.
func (a *Agent) SendWith(ctx context.Context, conv *ports.Conversation, text string, preload ...ports.ToolCall) error {
	return a.SendParts(ctx, conv, text, nil, preload...)
}

// SendParts is Send with its attachments and SendWith's tool calls: the
// user's message with its attachments, then the calls the user asked for.
func (a *Agent) SendParts(ctx context.Context, conv *ports.Conversation, text string, attachments []ports.Part, preload ...ports.ToolCall) error {
	if conv == nil {
		return errors.New("agent : conversation absente")
	}
	var usage ports.Usage
	res := newResolver(a.blobs, a.llm.Capabilities(), a.cfg.Model, a.images, a.limits, a.extractor)
	err := a.loop(ctx, conv, conversation.UserMessage(text, attachments...), preload, res, &usage)
	a.hub.emit(conv.ID, Finished{Usage: usage, Err: err})
	return err
}

func (a *Agent) loop(ctx context.Context, conv *ports.Conversation, msg ports.Message, preload []ports.ToolCall, res *resolver, usage *ports.Usage) error {
	// The capabilities on the metadata first, then the bytes: a refused
	// message is not added.
	caps := a.llm.Capabilities()
	if err := checkParts(msg.Parts, caps, a.cfg.Model); err != nil {
		return err
	}
	settled, err := res.settle(ctx, msg.Parts)
	if err != nil {
		return err
	}
	msg.Parts = settled
	resolved, err := res.parts(ctx, msg.Parts)
	if err != nil {
		return err
	}
	if err := checkNewImages(resolved, caps, a.cfg.Model); err != nil {
		return err
	}
	conversation.Append(conv, msg, a.now())
	if len(preload) > 0 {
		parts := make([]ports.Part, 0, len(preload))
		for _, c := range preload {
			parts = append(parts, ports.ToolCallPart(c))
		}
		conversation.Append(conv, ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginUser, Parts: parts}, a.now())
		if err := a.runTools(ctx, conv, preload, ports.Caller{Kind: ports.CallerUser, ID: "user"}); err != nil {
			return err
		}
	}
	if a.tools != nil && !a.llm.Capabilities().Tools {
		a.hub.emit(conv.ID, ToolsUnavailable{})
	}
	for turn := 0; ; turn++ {
		if turn == a.cfg.MaxTurns {
			return &TurnLimitError{Max: a.cfg.MaxTurns}
		}
		if err := a.summarize(ctx, conv); err != nil {
			return err
		}
		req, err := a.request(ctx, conv, res)
		if err != nil {
			return err
		}
		reply, err := a.complete(ctx, conv.ID, req)
		if err != nil {
			return err
		}
		usage.InputTokens += reply.done.Usage.InputTokens
		usage.OutputTokens += reply.done.Usage.OutputTokens
		msg := reply.message()
		if msg.Usage != nil {
			msg.Usage.SkillTokens = a.cfg.SkillTokens + loadedSkills(conv)
		}
		conversation.Append(conv, msg, a.now())
		if len(reply.calls) == 0 {
			return nil
		}
		if err := a.runTools(ctx, conv, reply.calls, ports.Caller{Kind: ports.CallerAgent, ID: "agent"}); err != nil {
			return err
		}
	}
}

// runTools exécute les appels d'outils d'un tour, dans l'ordre, et ajoute
// leurs résultats à l'historique en un seul message. Un refus ou un échec est
// un résultat comme un autre, renvoyé au modèle. En cas d'erreur (annulation,
// journal indisponible), les appels restants sont marqués non exécutés pour
// que l'historique reste valide, puis la boucle s'arrête.
func (a *Agent) runTools(ctx context.Context, conv *ports.Conversation, calls []ports.ToolCall, caller ports.Caller) error {
	results := make([]ports.ToolResultPart, 0, len(calls))
	var stop error
	for _, call := range calls {
		if stop != nil {
			results = append(results, ports.ToolResultPart{CallID: call.ID, Content: "non exécuté : tour interrompu", IsError: true})
			continue
		}
		a.hub.emit(conv.ID, ToolCallStarted{Call: call})
		start := time.Now()
		res, err := a.execute(ctx, conv, call, caller)
		data := viewData(res)
		a.hub.emit(conv.ID, ToolCallFinished{
			CallID: call.ID, Name: call.Name, Status: res.Status, Decision: res.Decision,
			Untrusted: res.Untrusted, Duration: time.Since(start), Result: res.Text(), Data: data,
		})
		results = append(results, ports.ToolResultPart{
			CallID:    call.ID,
			Content:   res.Text(),
			IsError:   res.Status != command.StatusSuccess,
			Untrusted: res.Untrusted,
			Data:      data,
		})
		// Contamination immédiate : l'appel suivant du même tour la voit déjà.
		if res.Untrusted && !conv.Contaminated {
			conversation.MarkContaminated(conv)
			a.hub.emit(conv.ID, Contaminated{})
		}
		if err != nil {
			stop = fmt.Errorf("agent : outil %s : %w", call.Name, err)
		}
	}
	conversation.Append(conv, conversation.ToolMessage(results), a.now())
	return stop
}

// viewData is the structured data of a result for its view (ADR 0011): only
// a successful call carries it.
func viewData(res command.Result) json.RawMessage {
	if res.Status != command.StatusSuccess || len(res.Output.Data) == 0 {
		return nil
	}
	return res.Output.Data
}

func (a *Agent) execute(ctx context.Context, conv *ports.Conversation, call ports.ToolCall, caller ports.Caller) (command.Result, error) {
	if a.tools == nil {
		return command.Result{Status: command.StatusUnknownTool, Note: "aucun outil disponible"}, nil
	}
	inv := command.Invocation{
		Conversation: conv.ID,
		Chain:        []ports.Caller{caller},
		Contaminated: conv.Contaminated,
	}
	// A tool learns what remains of the context window (a skill too large
	// for it is refused, E18-9). Attachments count as the estimator of the
	// model counts them (E17-15).
	if caps := a.llm.Capabilities(); caps.ContextWindow > 0 {
		est := attachment.Estimator{Caps: caps, Limits: a.limits}
		used := summary.Estimate(summary.Context(conv), est) + skill.Tokens(a.cfg.System)
		ctx = skill.WithBudget(ctx, max(caps.ContextWindow-used, 0))
	}
	res, err := a.tools.Execute(ctx, inv, call)
	if err != nil {
		return res, fmt.Errorf("exécution : %w", err)
	}
	return res, nil
}

// loadedSkills estimates the tokens of the skills loaded in the context sent
// to the model: the successful results of skills.load.
func loadedSkills(conv *ports.Conversation) int {
	loads := map[string]bool{}
	n := 0
	for _, m := range summary.Context(conv) {
		for _, p := range m.Parts {
			switch p := p.(type) {
			case ports.ToolCallPart:
				if p.Name == skill.LoadTool {
					loads[p.ID] = true
				}
			case ports.ToolResultPart:
				if loads[p.CallID] && !p.IsError {
					n += skill.Tokens(p.Content)
				}
			}
		}
	}
	return n
}

// request builds the model request: the history, earlier images the model
// cannot read as their placeholder, then every attachment resolved, in
// order. A provider adapter never receives an AttachmentPart.
func (a *Agent) request(ctx context.Context, conv *ports.Conversation, res *resolver) (ports.Request, error) {
	var tools []ports.ToolSpec
	if a.tools != nil && a.llm.Capabilities().Tools {
		tools = a.tools.Tools()
	}
	msgs, err := res.messages(ctx, omitUnreadable(summary.Context(conv), a.llm.Capabilities()))
	if err != nil {
		return ports.Request{}, err
	}
	for _, n := range res.notices() {
		a.hub.emit(conv.ID, n)
	}
	return ports.Request{
		Tools:       tools,
		Model:       a.cfg.Model,
		System:      a.cfg.System,
		Messages:    msgs,
		MaxTokens:   a.cfg.MaxTokens,
		Temperature: a.cfg.Temperature,
	}, nil
}

// summarize résume la conversation si nécessaire. Un échec du résumé n'arrête
// pas la boucle (le contexte complet est envoyé), sauf annulation.
func (a *Agent) summarize(ctx context.Context, conv *ports.Conversation) error {
	if a.sum == nil {
		return nil
	}
	var tools []ports.ToolSpec
	if a.tools != nil && a.llm.Capabilities().Tools {
		tools = a.tools.Tools()
	}
	if _, err := a.sum.Maybe(ctx, conv, a.cfg.System, tools...); err != nil && ctx.Err() != nil {
		return fmt.Errorf("agent : %w", ctx.Err())
	}
	return nil
}

// reply est la réponse complète du modèle à une requête.
type reply struct {
	text     strings.Builder
	calls    []ports.ToolCall
	provider []ports.ProviderPart
	done     ports.Done
}

func (r *reply) message() ports.Message {
	var parts []ports.Part
	if r.text.Len() > 0 {
		parts = append(parts, ports.TextPart{Text: r.text.String()})
	}
	for _, c := range r.calls {
		parts = append(parts, ports.ToolCallPart(c))
	}
	for _, p := range r.provider {
		parts = append(parts, p)
	}
	m := ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: parts}
	if r.done.Usage.InputTokens > 0 || r.done.Usage.OutputTokens > 0 {
		m.Usage = &ports.MessageUsage{InputTokens: r.done.Usage.InputTokens, OutputTokens: r.done.Usage.OutputTokens}
	}
	return m
}

// complete appelle le modèle et lit le flux jusqu'à sa fin.
func (a *Agent) complete(ctx context.Context, conv ports.ConversationID, req ports.Request) (*reply, error) {
	events, err := a.llm.Complete(ctx, req)
	if err != nil {
		return nil, &modelError{op: "appel du modèle", err: err}
	}
	r := &reply{}
	for e := range events {
		switch e := e.(type) {
		case ports.TextDelta:
			r.text.WriteString(e.Text)
			a.hub.emit(conv, TextDelta(e))
		case ports.ToolCall:
			r.calls = append(r.calls, e)
		case ports.ProviderData:
			r.provider = append(r.provider, ports.ProviderPart(e))
		case ports.Done:
			r.done = e
		case ports.Failure:
			return nil, &modelError{op: "réponse du modèle", err: e.Err}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("agent : %w", err)
	}
	return r, nil
}
