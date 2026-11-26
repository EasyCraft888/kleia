package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Opening an email search result (E24-5, ADR 0068 § Opening a result): on
// the email indexing world (E24-3) — real indexer, real SQLite index, real
// IMAP adapter against the in-memory IMAP server — the agent runs a
// scripted model that calls knowledge.search, then email.read with the
// source of the first passage it read, as a real model would. Both tools
// are wrapped by the real security core with their modules' defaults, and
// registered as cmd/assistant registers them.

// Call ids of the scripted model.
const (
	resultSearchCall = "search-1"
	resultReadCall   = "read-1"
)

// emailResultsWorld is the agent side of the scenario; the mailbox and
// the index are the email indexing world's (eiw).
type emailResultsWorld struct {
	model    *emailResultsModel
	conv     ports.Conversation
	finished []agent.ToolCallFinished
	sendErr  error
}

// emailResultsModel is the scripted model: it searches the knowledge,
// then, when read is set, calls email.read with the source of the first
// passage of the text it received — the model never sees the result's
// data (ADR 0011) — then answers.
type emailResultsModel struct {
	*llmtest.LLM
	query  string
	read   bool
	answer string
	turn   int
	// source is the source the model read the mail with; err why it read
	// none.
	source string
	err    error
}

// firstPassage is the source line of the first passage knowledge.search
// renders: "1. <source> (passage <n>)".
var firstPassage = regexp.MustCompile(`(?m)^1\. (\S+) \(passage \d+\)$`)

func (m *emailResultsModel) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	m.turn++
	switch {
	case m.turn == 1:
		args, _ := json.Marshal(map[string]any{"query": m.query, "limit": 20}) // a map of plain values always marshals
		m.Push(llmtest.Calls("", llmtest.Call(resultSearchCall, knowledge.SearchName, string(args))))
	case m.turn == 2 && m.read:
		content, err := resultContent(req, resultSearchCall)
		if err == nil {
			if found := firstPassage.FindStringSubmatch(content); found != nil {
				m.source = found[1]
			} else {
				err = fmt.Errorf("no passage in the knowledge result %q", content)
			}
		}
		if err != nil {
			// Nothing to open: the model gives up, the checks report why.
			m.err = err
			m.Push(llmtest.Text("I found nothing to open."))
			break
		}
		args, _ := json.Marshal(map[string]string{"id": m.source}) // a map of strings always marshals
		m.Push(llmtest.Calls("", llmtest.Call(resultReadCall, email.ToolRead, string(args))))
	default:
		m.Push(llmtest.Text(m.answer))
	}
	return m.LLM.Complete(ctx, req) //nolint:wrapcheck // the fake's own error
}

// resultPart is the result of a call among the parts of a request.
func resultPart(req ports.Request, callID string) (ports.ToolResultPart, error) {
	for _, msg := range req.Messages {
		for _, p := range msg.Parts {
			if r, ok := p.(ports.ToolResultPart); ok && r.CallID == callID {
				return r, nil
			}
		}
	}
	return ports.ToolResultPart{}, fmt.Errorf("the model received no result for the call %s", callID)
}

func resultContent(req ports.Request, callID string) (string, error) {
	r, err := resultPart(req, callID)
	return r.Content, err
}

func initEmailResults(sc *godog.ScenarioContext) {
	var w *emailResultsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &emailResultsWorld{}
		return ctx, nil
	})
	mailWorld := func() (*emailIndexWorld, error) {
		if eiw == nil {
			return nil, errors.New("no mail: the Background declares it")
		}
		return eiw, nil
	}

	// What the model does.
	step(sc, `^the model searches the knowledge for "([^"]+)", then reads the first passage's source with email\.read$`, func(q string) {
		w.model = &emailResultsModel{LLM: llmtest.New(), query: q, read: true, answer: "Here it is."}
	})
	step(sc, `^the model searches the knowledge for "([^"]+)", then answers "([^"]+)"$`, func(q, answer string) {
		w.model = &emailResultsModel{LLM: llmtest.New(), query: q, answer: answer}
	})

	// The action.
	step(sc, `^the user asks Kleia about their mail "([^"]+)"$`, func(ctx context.Context, text string) error {
		mw, err := mailWorld()
		if err != nil {
			return err
		}
		if w.model == nil {
			return errors.New("no model planned")
		}
		return w.send(ctx, mw, text)
	})

	// What the model and the result view received.
	step(sc, `^the result view receives an email passage from the account "([^"]+)" for "([^"]+)"$`, func(account, word string) error {
		hit, err := w.firstEmailHit()
		if err != nil {
			return err
		}
		if hit["account"] != account {
			return fmt.Errorf("the email passage from %v carries the account %v, want %q", hit["source"], hit["account"], account)
		}
		source, _ := hit["source"].(string)
		if name, _, _, err := email.ParseRef(source); err != nil || name != account {
			return fmt.Errorf("the email passage's source %q is not a message reference of the account %q", source, account)
		}
		if text, _ := hit["text"].(string); !strings.Contains(strings.ToLower(text), strings.ToLower(word)) {
			return fmt.Errorf("the email passage %q does not hold %q", text, word)
		}
		return nil
	})
	step(sc, `^the model receives no email passage$`, func() error {
		data, err := w.searchData()
		if err != nil {
			return err
		}
		for _, r := range data {
			if r["kind"] == ports.KnowledgeEmail {
				return fmt.Errorf("the model received the email passage from %v", r["source"])
			}
		}
		return nil
	})
	step(sc, `^the call to "email\.read" succeeds, with the source of that passage$`, func() error {
		hit, err := w.firstEmailHit()
		if err != nil {
			return err
		}
		f, err := w.call(email.ToolRead)
		if err != nil {
			return err
		}
		if f.Status != command.StatusSuccess {
			return fmt.Errorf("email.read ended %q (%s)", f.Status, f.Result)
		}
		if w.model.source != hit["source"] {
			return fmt.Errorf("email.read was called with %q, the passage's source is %v", w.model.source, hit["source"])
		}
		return nil
	})
	step(sc, `^the model reads the mail "([^"]+)" from "([^"]+)" with its body$`, func(subject, from string) error {
		mw, err := mailWorld()
		if err != nil {
			return err
		}
		body, ok := mw.bodies[subject]
		if !ok {
			return fmt.Errorf("the scenario wrote no mail %q", subject)
		}
		req, ok := w.model.LastRequest()
		if !ok {
			return errors.New("the model received nothing")
		}
		content, err := resultContent(req, resultReadCall)
		if err != nil {
			return err
		}
		var msg struct {
			ID, From, Subject, Text string
		}
		if err := json.Unmarshal([]byte(content), &msg); err != nil {
			return fmt.Errorf("email.read result %q: %w", content, err)
		}
		if msg.ID != w.model.source || msg.From != from || msg.Subject != subject || !strings.Contains(msg.Text, body) {
			return fmt.Errorf("the model read %+v, want %q from %q holding %q", msg, subject, from, body)
		}
		return nil
	})
	step(sc, `^the call to "email\.read" fails with the code "([^"]+)"$`, func(code string) error {
		f, err := w.call(email.ToolRead)
		if err != nil {
			return err
		}
		if f.Status == command.StatusSuccess {
			return fmt.Errorf("email.read succeeded: %s", f.Result)
		}
		if f.Error == nil {
			return fmt.Errorf("email.read ended %q with no error code (%s), want the code %q", f.Status, f.Result, code)
		}
		if string(f.Error.Code) != code {
			return fmt.Errorf("email.read ended %q with the code %q, want %q", f.Status, f.Error.Code, code)
		}
		return nil
	})
	step(sc, `^the index still holds the passages of that mail$`, func(ctx context.Context) error {
		mw, err := mailWorld()
		if err != nil {
			return err
		}
		if err := w.exchanged(); err != nil {
			return err
		}
		if w.model.source == "" {
			return errors.New("the model opened no mail")
		}
		sources, err := mw.index.Sources(ctx)
		if err != nil {
			return fmt.Errorf("indexed sources: %w", err)
		}
		for _, s := range sources {
			if s.Kind == ports.KnowledgeEmail && s.Ref == w.model.source {
				return nil
			}
		}
		return fmt.Errorf("the index no longer holds the mail %q: %v", w.model.source, sources)
	})
	step(sc, `^the conversation is tainted by the email passage$`, func() error {
		req, ok := w.model.LastRequest()
		if !ok {
			return errors.New("the model received nothing")
		}
		r, err := resultPart(req, resultSearchCall)
		if err != nil {
			return err
		}
		if !w.conv.Contaminated || !r.Untrusted {
			return fmt.Errorf("contaminated %v, knowledge result untrusted %v", w.conv.Contaminated, r.Untrusted)
		}
		return nil
	})
}

// send assembles what cmd/assistant assembles — knowledge.search in the
// active scope and the email tools, each wrapped by the core with its
// module's defaults, in one registry — and runs one exchange of the agent.
func (w *emailResultsWorld) send(ctx context.Context, mw *emailIndexWorld, text string) error {
	if mw.index == nil {
		return errors.New("no pass made: there is no index to search")
	}
	defaults := append([]ports.PermissionRule{}, knowledge.Defaults()...)
	defaults = append(defaults, email.DefaultRules...)
	p, err := policy.WithDefaults(nil, defaults...)
	if err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	core, err := command.NewCore(command.Deps{
		Policy: p, Approver: &commandtest.Approver{Log: &commandtest.Log{}},
		Journal: &commandtest.Journal{Log: &commandtest.Log{}}, Timeout: agentToolTimeout,
	})
	if err != nil {
		return fmt.Errorf("core: %w", err)
	}
	search, err := core.Wrap(knowledge.NewSearch(knowledge.SearchDeps{
		Index:    mw.index,
		Embedder: func() (ports.Embedder, error) { return mw.embedder, nil },
		Scope:    func(context.Context) (ports.KnowledgeScope, error) { return scope.Active(mw.knowledge()), nil },
	}))
	if err != nil {
		return fmt.Errorf("wrap: %w", err)
	}
	tools := registry.New()
	if err := builtin.New(tools, builtin.Module{Manifest: knowledge.Manifest(), Commands: []*command.Command{search}}).
		Apply(ports.Settings{}); err != nil {
		return fmt.Errorf("modules: %w", err)
	}
	for _, h := range email.Tools(mw.emailDeps()) {
		cmd, err := core.Wrap(h)
		if err != nil {
			return fmt.Errorf("tool %s: %w", h.Spec().Name, err)
		}
		if err := tools.Register(cmd); err != nil {
			return fmt.Errorf("registry: %w", err)
		}
	}
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if f, ok := e.(agent.ToolCallFinished); ok {
			w.finished = append(w.finished, f)
		}
	})
	a, err := agent.New(w.model, tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	w.conv = ports.Conversation{ID: "mail-results"}
	w.sendErr = a.Send(ctx, &w.conv, text)
	return nil
}

// exchanged reports why the exchange did not happen as planned.
func (w *emailResultsWorld) exchanged() error {
	if w.model == nil {
		return errors.New("the user asked nothing")
	}
	return errors.Join(w.sendErr, w.model.err)
}

// call is the end of the tool's call.
func (w *emailResultsWorld) call(tool string) (agent.ToolCallFinished, error) {
	if err := w.exchanged(); err != nil {
		return agent.ToolCallFinished{}, err
	}
	for _, f := range w.finished {
		if f.Name == tool {
			return f, nil
		}
	}
	return agent.ToolCallFinished{}, fmt.Errorf("%s was not called", tool)
}

// searchData are the passages the result view received, as raw JSON
// objects: the view reads the fields by name.
func (w *emailResultsWorld) searchData() ([]map[string]any, error) {
	if err := w.exchanged(); err != nil {
		return nil, err
	}
	req, ok := w.model.LastRequest()
	if !ok {
		return nil, errors.New("the model received nothing")
	}
	r, err := resultPart(req, resultSearchCall)
	if err != nil {
		return nil, err
	}
	if r.IsError {
		return nil, fmt.Errorf("knowledge.search failed: %s", r.Content)
	}
	if len(r.Data) == 0 {
		return nil, nil // "No passage matches"
	}
	var data struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.Unmarshal(r.Data, &data); err != nil {
		return nil, fmt.Errorf("data %s: %w", r.Data, err)
	}
	return data.Results, nil
}

// firstEmailHit is the first email passage the result view received.
func (w *emailResultsWorld) firstEmailHit() (map[string]any, error) {
	data, err := w.searchData()
	if err != nil {
		return nil, err
	}
	for _, r := range data {
		if r["kind"] == ports.KnowledgeEmail {
			return r, nil
		}
	}
	return nil, fmt.Errorf("the result view received no email passage among %v", data)
}
