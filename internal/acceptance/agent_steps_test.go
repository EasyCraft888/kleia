package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of the agent loop: answer and history (E3-2), tool calls (E3-3),
// turn limit and cancellation (E3-4), origin (E3-5), event stream (E3-6) and
// summary (E3-7).
//
// The agent runs with a fake LLM (llmtest) whose answers are described by a
// table, and with the real core of the shared world (policy, Command,
// registry), whose validations go through the agent's Hub.
//
// Grammar of the "the model answers in turn" table: each row adds an element
// to its turn's answer, in order.
//
//	text "…"              a chunk of text
//	call tool {json}      a tool call (optional arguments: {})
//	failure "…"           the model's stream ends on this error
//	hang                  the model stays blocked until the cancellation
//
// A turn that holds a call ends with "tools requested", otherwise with "end
// of turn".

// agentToolTimeout is a tool's timeout in these scenarios: long enough for a
// cancellation never to be taken for a timeout.
const agentToolTimeout = 5 * time.Second

// waitTimeout bounds the wait for a blocking point, so that a failing
// scenario does not block the suite.
const waitTimeout = 5 * time.Second

// agentWorld is the agent's state for a scenario.
type agentWorld struct {
	turns     []llmtest.Turn
	hangs     map[int]int // blocking turn → number of events emitted before
	loopTool  string      // tool called at every turn, endlessly
	maxTurns  int
	window    int
	oldTurns  int
	oldWords  int
	summaryAt string // answer of the model in charge of the summary

	llm     *llmtest.LLM
	sumLLM  *llmtest.LLM
	agent   *agent.Agent
	conv    *ports.Conversation
	initial int // the conversation's messages before the first send

	blocked chan string // blocking point reached: "model" or "tool"
	sendErr error

	mu     sync.Mutex
	events []agent.Event
}

var agentState *agentWorld

func newAgentWorld() *agentWorld {
	return &agentWorld{hangs: make(map[int]int), blocked: make(chan string, 4)}
}

func (w *agentWorld) record(_ ports.ConversationID, e agent.Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events = append(w.events, e)
}

func (w *agentWorld) recorded() []agent.Event {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.events)
}

// setup assembles the agent at the first send: the conversation, the fake
// LLM, the shared world's core with its validations relayed by the Hub, and
// the summary.
func (w *agentWorld) setup() error {
	if w.agent != nil {
		return nil
	}
	hub := agent.NewHub(w.record)
	reg, err := buildRegistry(hub)
	if err != nil {
		return err
	}
	if w.loopTool != "" {
		limit := w.maxTurns
		if limit == 0 {
			limit = agent.DefaultMaxTurns
		}
		for i := range limit + 5 {
			w.turns = append(w.turns, llmtest.Calls("", llmtest.Call(fmt.Sprintf("loop-%d", i), w.loopTool, `{}`)))
		}
	}
	caps := ports.Capabilities{Tools: true, ContextWindow: 200_000}
	if w.window > 0 {
		caps.ContextWindow = w.window
	}
	w.llm = llmtest.New(w.turns...).WithCapabilities(caps)
	var sumTurns []llmtest.Turn
	if w.summaryAt != "" {
		sumTurns = append(sumTurns, llmtest.Text(w.summaryAt))
	}
	w.sumLLM = llmtest.New(sumTurns...).WithCapabilities(caps)
	sum, err := summary.New(w.sumLLM, summary.Config{})
	if err != nil {
		return fmt.Errorf("summary: %w", err)
	}
	a, err := agent.New(&blockingLLM{LLM: w.llm, world: w}, reg, agent.Config{MaxTurns: w.maxTurns},
		agent.WithHub(hub), agent.WithSummarizer(sum))
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	w.agent = a
	w.conv = &ports.Conversation{ID: "conversation", Contaminated: world.contaminated}
	at := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	for i := range w.oldTurns {
		text := fmt.Sprintf("Old request #%d:%s", i+1, strings.Repeat(" blabla", w.oldWords))
		conversation.Append(w.conv, conversation.UserMessage(text), at)
		conversation.Append(w.conv, assistantText(fmt.Sprintf("Answer #%d.", i+1)), at)
	}
	w.initial = len(w.conv.Messages)
	return nil
}

// buildRegistry assembles the shared world's core like world.build, but with
// the Approver wrapped by the Hub so that the validations show in the event
// stream.
func buildRegistry(hub *agent.Hub) (*registry.Registry, error) {
	if world.core != nil {
		return nil, errors.New("the core was already assembled without the agent's Hub")
	}
	p, err := policy.New(world.rules)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	c, err := command.NewCore(command.Deps{
		Policy: p, Approver: hub.Approver(world.approver), Journal: world.journal, Timeout: agentToolTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("core: %w", err)
	}
	reg := registry.New()
	for _, name := range world.order {
		cmd, err := c.Wrap(world.handlers[name])
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", name, err)
		}
		if err := reg.Register(cmd); err != nil {
			return nil, fmt.Errorf("registry: %w", err)
		}
	}
	world.core, world.registry = c, reg
	return reg, nil
}

// blockingLLM relays the fake LLM and signals, for a "hang" turn, the moment
// the agent has received every event that precedes the block.
type blockingLLM struct {
	*llmtest.LLM
	world *agentWorld
	calls int
}

func (l *blockingLLM) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	turn := l.calls
	l.calls++
	in, err := l.LLM.Complete(ctx, req)
	before, hangs := l.world.hangs[turn]
	if err != nil || !hangs {
		return in, err
	}
	out := make(chan ports.Event)
	go func() {
		defer close(out)
		sent := 0
		if before == 0 {
			l.world.blocked <- "model"
		}
		for e := range in {
			out <- e
			if sent++; sent == before {
				l.world.blocked <- "model"
			}
		}
	}()
	return out, nil
}

func assistantText(text string) ports.Message {
	return ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: text}}}
}

var (
	textRe = regexp.MustCompile(`^text "(.*)"$`)
	callRe = regexp.MustCompile(`^call (\S+)(?: (.+))?$`)
	failRe = regexp.MustCompile(`^failure "(.*)"$`)
)

// parseTurns translates the table of the model's answers into turns of the fake
// LLM.
func parseTurns(table *godog.Table) ([]llmtest.Turn, map[int]int, error) {
	var turns []llmtest.Turn
	hangs := make(map[int]int)
	ended := map[int]bool{}
	usage := ports.Usage{InputTokens: 10, OutputTokens: 5}
	for _, row := range table.Rows[1:] {
		n, err := strconv.Atoi(row.Cells[0].Value)
		if err != nil || n < 1 || n > len(turns)+1 || n < len(turns) {
			return nil, nil, fmt.Errorf("turn %q: turns are numbered 1, 2, 3… in order", row.Cells[0].Value)
		}
		if n == len(turns)+1 {
			turns = append(turns, llmtest.Turn{})
		}
		i := n - 1
		if ended[i] {
			return nil, nil, fmt.Errorf("turn %d: nothing can follow \"failure\" or \"hang\"", n)
		}
		t := &turns[i]
		cell := row.Cells[1].Value
		switch {
		case textRe.MatchString(cell):
			t.Events = append(t.Events, ports.TextDelta{Text: textRe.FindStringSubmatch(cell)[1]})
		case callRe.MatchString(cell):
			m := callRe.FindStringSubmatch(cell)
			args := m[2]
			if args == "" {
				args = "{}"
			}
			if !json.Valid([]byte(args)) {
				return nil, nil, fmt.Errorf("turn %d: invalid JSON arguments %s", n, args)
			}
			t.Events = append(t.Events, llmtest.Call(fmt.Sprintf("call-%d-%d", n, len(t.Events)+1), m[1], args))
		case failRe.MatchString(cell):
			t.Events = append(t.Events, ports.Failure{Err: errors.New(failRe.FindStringSubmatch(cell)[1])})
			ended[i] = true
		case cell == "hang":
			hangs[i] = len(t.Events)
			t.Block = true
			ended[i] = true
		default:
			return nil, nil, fmt.Errorf("turn %d: unknown answer %q (expected: text \"…\", call tool {…}, failure \"…\" or hang)", n, cell)
		}
	}
	for i := range turns {
		if ended[i] {
			continue
		}
		reason := ports.StopEndTurn
		if slices.ContainsFunc(turns[i].Events, func(e ports.Event) bool { _, ok := e.(ports.ToolCall); return ok }) {
			reason = ports.StopToolUse
		}
		turns[i].Events = append(turns[i].Events, ports.Done{Reason: reason, Usage: usage})
	}
	return turns, hangs, nil
}

// Vocabulary of the messages.

var roleWords = map[ports.Role]string{
	ports.RoleUser:      "user",
	ports.RoleAssistant: "assistant",
	ports.RoleTool:      "tool",
}

var originWords = map[ports.Origin]string{
	ports.OriginUser:     "user",
	ports.OriginModel:    "model",
	ports.OriginTool:     "tool",
	ports.OriginExternal: "external",
}

// render describes a message: its parts, separated by "+".
func render(m ports.Message) string {
	parts := make([]string, 0, len(m.Parts))
	for _, p := range m.Parts {
		switch p := p.(type) {
		case ports.TextPart:
			parts = append(parts, p.Text)
		case ports.ToolCallPart:
			parts = append(parts, "call "+p.Name)
		case ports.ToolResultPart:
			parts = append(parts, p.Content)
		case ports.TurnFailurePart:
			parts = append(parts, "failure "+failureText(p.Code, p.Params))
		default:
			parts = append(parts, fmt.Sprintf("%T", p))
		}
	}
	return strings.Join(parts, " + ")
}

// failureText describes a failure marker: its code, then its params as
// key=value, sorted by key ("agent.turn_limit max=20").
func failureText(code string, params map[string]string) string {
	words := []string{code}
	for _, key := range slices.Sorted(maps.Keys(params)) {
		words = append(words, key+"="+params[key])
	}
	return strings.Join(words, " ")
}

func statusWord(s command.Status) string {
	for word, st := range statuses {
		if st == s {
			return word
		}
	}
	return string(s)
}

// describe translates an agent event into the scenarios' vocabulary.
func describe(e agent.Event) (kind, detail string) {
	switch e := e.(type) {
	case agent.TextDelta:
		return "text", e.Text
	case agent.ToolCallStarted:
		return "tool call", e.Call.Name
	case agent.ApprovalRequested:
		return "validation requested", e.Request.Tool
	case agent.ApprovalResolved:
		if e.Verdict == ports.VerdictApproved {
			return "validation resolved", "approved"
		}
		return "validation resolved", "rejected"
	case agent.ToolCallFinished:
		return "call end", e.Name + ": " + statusWord(e.Status)
	case agent.Contaminated:
		return "taint", ""
	case agent.ToolsUnavailable:
		return "tools unavailable", ""
	case agent.Finished:
		if e.Err != nil {
			return "end", "error"
		}
		return "end", "success"
	default:
		return fmt.Sprintf("%T", e), ""
	}
}

func (w *agentWorld) send(ctx context.Context, text string) error {
	if err := w.setup(); err != nil {
		return err
	}
	w.sendErr = w.agent.Send(ctx, w.conv, text)
	return nil
}

// sendAndCancel sends the message, waits for the loop to be blocked at the
// expected point (model's answer or tool), then cancels the request.
func (w *agentWorld) sendAndCancel(text, where string) error {
	if err := w.setup(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.agent.Send(ctx, w.conv, text) }()
	select {
	case got := <-w.blocked:
		if got != where {
			cancel()
			w.sendErr = <-done
			return fmt.Errorf("the loop waits for the %s, not the %s", got, where)
		}
		cancel()
	case err := <-done:
		return fmt.Errorf("the request ended without waiting for a cancellation: %w", err)
	case <-time.After(waitTimeout):
		return errors.New("the loop never waited for a cancellation")
	}
	select {
	case w.sendErr = <-done:
		return nil
	case <-time.After(waitTimeout):
		return errors.New("the request did not stop after the cancellation")
	}
}

func (w *agentWorld) request(turn int) (ports.Request, error) {
	if w.llm == nil {
		return ports.Request{}, errors.New("no message sent")
	}
	reqs := w.llm.Requests()
	if turn < 1 || turn > len(reqs) {
		return ports.Request{}, fmt.Errorf("the model was called %d times, no turn %d", len(reqs), turn)
	}
	return reqs[turn-1], nil
}

func (w *agentWorld) lastRequest() (ports.Request, error) {
	if w.llm == nil {
		return ports.Request{}, errors.New("no message sent")
	}
	req, ok := w.llm.LastRequest()
	if !ok {
		return ports.Request{}, errors.New("the model was not called")
	}
	return req, nil
}

func initAgent(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		agentState = newAgentWorld()
		return ctx, nil
	})

	// The model.
	step(sc, `^the model answers in turn:$`, func(table *godog.Table) error {
		turns, hangs, err := parseTurns(table)
		if err != nil {
			return err
		}
		agentState.turns, agentState.hangs = turns, hangs
		return nil
	})
	step(sc, `^the model requests "([^"]+)" at every turn, without ever concluding$`, func(name string) {
		agentState.loopTool = name
	})
	step(sc, `^the maximum number of turns is (\d+|the default one)$`, func(word string) error {
		if word == "the default one" {
			return nil
		}
		n, err := strconv.Atoi(word)
		if err != nil {
			return fmt.Errorf("limit %q: %w", word, err)
		}
		agentState.maxTurns = n
		return nil
	})
	step(sc, `^the agent's model has a context window of (\d+) tokens$`, func(n int) {
		agentState.window = n
	})
	step(sc, `^the model summarises the old messages as "([^"]+)"$`, func(text string) {
		agentState.summaryAt = text
	})
	step(sc, `^the conversation already has (\d+) exchanges of (\d+) words$`, func(turns, words int) {
		agentState.oldTurns, agentState.oldWords = turns, words
	})

	// Tools.
	step(sc, `^the tool "([^"]+)" works until cancellation$`, func(name string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Fn = func(ctx context.Context, _ json.RawMessage) (command.Output, error) {
			agentState.blocked <- "tool"
			<-ctx.Done()
			return command.Output{}, ctx.Err()
		}
		return nil
	})

	// Actions.
	step(sc, `^the user writes "([^"]*)"$`, func(ctx context.Context, text string) error {
		return agentState.send(ctx, text)
	})
	step(sc, `^the user writes "([^"]*)" then cancels during (the model's answer|the tool's run)$`,
		func(text, where string) error {
			point := "model"
			if where == "the tool's run" {
				point = "tool"
			}
			return agentState.sendAndCancel(text, point)
		})

	// Checks: answer and history.
	step(sc, `^the assistant answers "([^"]*)"$`, func(text string) error {
		w := agentState
		if w.sendErr != nil {
			return fmt.Errorf("the request failed: %w", w.sendErr)
		}
		last := w.conv.Messages[len(w.conv.Messages)-1]
		if last.Role != ports.RoleAssistant || conversation.Text(last) != text {
			return fmt.Errorf("last message: %s %q, expected the answer %q", roleWords[last.Role], render(last), text)
		}
		return nil
	})
	step(sc, `^the conversation history contains, in order:$`, func(table *godog.Table) error {
		var want, got []string
		for _, row := range table.Rows[1:] {
			want = append(want, fmt.Sprintf("%s | %s | %s", row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value))
		}
		for _, m := range agentState.conv.Messages[agentState.initial:] {
			got = append(got, fmt.Sprintf("%s | %s | %s", roleWords[m.Role], originWords[m.Origin], render(m)))
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("history:\n  %s\nexpected:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
		return nil
	})
	step(sc, `^at turn (\d+), the model receives the following results:$`, func(turn int, table *godog.Table) error {
		req, err := agentState.request(turn)
		if err != nil {
			return err
		}
		return expectResults(req, table)
	})

	// Checks: turn limit and cancellation.
	step(sc, `^the request stops with the message "([^"]+)"$`, func(text string) error {
		if err := agentState.sendErr; err == nil || !strings.Contains(err.Error(), text) {
			return fmt.Errorf("%s, expected a message containing %q", outcomeText(err), text)
		}
		return nil
	})
	step(sc, `^the model was called (\d+) times?$`, func(n int) error {
		if agentState.llm == nil {
			return errors.New("no message sent")
		}
		if got := len(agentState.llm.Requests()); got != n {
			return fmt.Errorf("model called %d times, expected %d", got, n)
		}
		return nil
	})
	step(sc, `^the tool "([^"]+)" was run (\d+) times?$`, func(name string, n int) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		if got := len(h.Calls()); got != n {
			return fmt.Errorf("tool run %d times, expected %d", got, n)
		}
		return nil
	})
	step(sc, `^the request is cancelled$`, func() error {
		if !errors.Is(agentState.sendErr, context.Canceled) {
			return fmt.Errorf("%s, expected a cancellation", outcomeText(agentState.sendErr))
		}
		return nil
	})
	step(sc, `^the run of "([^"]+)" ends with "([^"]+)"$`, func(name, word string) error {
		want, err := lookup(statuses, "status", word)
		if err != nil {
			return err
		}
		for _, e := range agentState.recorded() {
			if f, ok := e.(agent.ToolCallFinished); ok && f.Name == name {
				if f.Status != want {
					return fmt.Errorf("status %q, expected %q", f.Status, want)
				}
				return nil
			}
		}
		return fmt.Errorf("no call end of %q", name)
	})

	// Checks: origin.
	step(sc, `^the conversation is marked tainted$`, func() error {
		if !agentState.conv.Contaminated {
			return errors.New("the conversation is not tainted")
		}
		return nil
	})

	// Checks: event stream.
	step(sc, `^the following events are emitted, in order:$`, func(table *godog.Table) error {
		var want, got []string
		for _, row := range table.Rows[1:] {
			want = append(want, strings.TrimSpace(row.Cells[0].Value+" | "+row.Cells[1].Value))
		}
		for _, e := range agentState.recorded() {
			kind, detail := describe(e)
			got = append(got, strings.TrimSpace(kind+" | "+strings.TrimSpace(detail)))
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("events:\n  %s\nexpected:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
		return nil
	})

	// Checks: summary.
	step(sc, `^the model first receives the summary "([^"]+)"$`, func(text string) error {
		req, err := agentState.lastRequest()
		if err != nil {
			return err
		}
		if len(req.Messages) == 0 || !strings.Contains(conversation.Text(req.Messages[0]), text) {
			return fmt.Errorf("first message sent to the model: %q, expected the summary %q", render(req.Messages[0]), text)
		}
		return nil
	})
	step(sc, `^the recent messages are sent to it whole, starting from "([^"]+)"$`, func(first string) error {
		w := agentState
		req, err := w.lastRequest()
		if err != nil {
			return err
		}
		if w.conv.Summary == nil {
			return errors.New("no summary")
		}
		// The last message of the history is the answer to this request.
		recent := w.conv.Messages[w.conv.Summary.Covers : len(w.conv.Messages)-1]
		if len(req.Messages) == 0 || !messagesEqual(req.Messages[1:], recent) {
			return fmt.Errorf("recent messages sent: %d, expected the last %d messages of the history, intact", len(req.Messages)-1, len(recent))
		}
		if got := conversation.Text(recent[0]); !strings.HasPrefix(got, first) {
			return fmt.Errorf("first recent message: %q, expected %q", got, first)
		}
		return nil
	})
	step(sc, `^the older messages are handed to the summary, starting from "([^"]+)"$`, func(first string) error {
		reqs := agentState.sumLLM.Requests()
		if len(reqs) != 1 {
			return fmt.Errorf("%d summary request(s), expected 1", len(reqs))
		}
		if got := conversation.Text(reqs[0].Messages[0]); !strings.Contains(got, first) {
			return fmt.Errorf("transcript handed to the summary: %q, expected it to contain %q", got, first)
		}
		return nil
	})
	step(sc, `^no summary is produced$`, func() error {
		if n := len(agentState.sumLLM.Requests()); n != 0 || agentState.conv.Summary != nil {
			return fmt.Errorf("%d summary request(s)", n)
		}
		req, err := agentState.lastRequest()
		if err != nil {
			return err
		}
		if !messagesEqual(req.Messages, agentState.conv.Messages[:len(agentState.conv.Messages)-1]) {
			return errors.New("the model does not receive the whole history")
		}
		return nil
	})
	step(sc, `^the full history is kept$`, func() error {
		// The user's message and the answer are added to the history.
		if got, want := len(agentState.conv.Messages), agentState.initial+2; got != want {
			return fmt.Errorf("%d messages in the history, expected %d", got, want)
		}
		return nil
	})
	step(sc, `^the summary and the summarised transcript are treated as external content$`, func() error {
		req, err := agentState.lastRequest()
		if err != nil {
			return err
		}
		if o := req.Messages[0].Origin; o != ports.OriginExternal {
			return fmt.Errorf("summary sent with the origin %q, expected external", o)
		}
		sumReqs := agentState.sumLLM.Requests()
		if len(sumReqs) != 1 {
			return fmt.Errorf("%d summary request(s), expected 1", len(sumReqs))
		}
		if o := sumReqs[0].Messages[0].Origin; o != ports.OriginExternal {
			return fmt.Errorf("transcript handed to the summary with the origin %q, expected external", o)
		}
		return nil
	})
}

// expectResults checks the tool results fed back in a request: the last tool
// message, matched with the calls of the message that precedes it.
func expectResults(req ports.Request, table *godog.Table) error {
	at := -1
	for i, m := range req.Messages {
		if m.Role == ports.RoleTool {
			at = i
		}
	}
	if at < 1 {
		return errors.New("no tool result in the request")
	}
	names := map[string]string{}
	for _, p := range req.Messages[at-1].Parts {
		if c, ok := p.(ports.ToolCallPart); ok {
			names[c.ID] = c.Name
		}
	}
	var got []ports.ToolResultPart
	for _, p := range req.Messages[at].Parts {
		if r, ok := p.(ports.ToolResultPart); ok {
			got = append(got, r)
		}
	}
	rows := table.Rows[1:]
	if len(got) != len(rows) {
		return fmt.Errorf("%d result(s) fed back, expected %d", len(got), len(rows))
	}
	for i, row := range rows {
		r, tool, issue, extract := got[i], row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value
		gotIssue := "success"
		if r.IsError {
			gotIssue = "error"
		}
		if names[r.CallID] != tool || gotIssue != issue || !strings.Contains(r.Content, extract) {
			return fmt.Errorf("result %d: %s, %s, %q; expected %s, %s, containing %q",
				i+1, names[r.CallID], gotIssue, r.Content, tool, issue, extract)
		}
	}
	return nil
}

// outcomeText describes the outcome of a request, successful or not.
func outcomeText(err error) string {
	if err == nil {
		return "the request succeeded"
	}
	return "error \"" + err.Error() + "\""
}

func messagesEqual(a, b []ports.Message) bool {
	return reflect.DeepEqual(a, b)
}
