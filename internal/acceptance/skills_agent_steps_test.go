package acceptance_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/modules/skills"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// skillsSystem is the system prompt of the skill scenarios, before the
// index.
const skillsSystem = "You are Kleia."

const skillsConversation = ports.ConversationID("skills")

// skillsAgent is the agent side of the skill scenarios: the real session,
// security core and skills.load tool, on the store of the skillsWorld, with
// a scripted model or a real adapter replaying recorded responses.
type skillsAgent struct {
	fake      *llmtest.LLM // scripted model; nil when a provider replays
	llm       ports.LLM
	store     *sqlite.Store
	manager   *session.Manager
	approver  *commandtest.Approver
	journal   *commandtest.Journal
	incognito *incognitotest.Incognito // nil unless a scenario turns incognito on (E15)
	rules     []ports.PermissionRule   // the user's rules
	tainted   bool                     // the conversation starts tainted

	outcome error // of the last request

	mu       sync.Mutex
	finished []agent.ToolCallFinished
	events   []agent.Event
}

func (a *skillsAgent) script(turns ...llmtest.Turn) {
	if a.fake == nil {
		a.fake = llmtest.New()
		a.llm = a.fake
	}
	a.fake.Push(turns...)
}

// start builds the session once, on the world's store.
func (w *skillsWorld) start() error {
	a := &w.agent
	if a.manager != nil {
		return nil
	}
	store, err := openStore(context.Background(), ":memory:")
	if err != nil {
		return err
	}
	a.store = store
	now := time.Now()
	if err := store.Save(context.Background(), ports.Conversation{
		ID: skillsConversation, CreatedAt: now, UpdatedAt: now, Contaminated: a.tainted,
	}); err != nil {
		return err
	}
	rules, err := policy.WithDefaults(a.rules, skills.Defaults()...)
	if err != nil {
		return err
	}
	a.approver = &commandtest.Approver{Log: &commandtest.Log{}}
	a.journal = &commandtest.Journal{Log: &commandtest.Log{}}
	core, err := command.NewCore(command.Deps{Policy: rules, Approver: a.approver, Journal: a.journal, Incognito: a.incognitoPort()})
	if err != nil {
		return err
	}
	tools := registry.New()
	load, err := core.Wrap(skills.New(w.store))
	if err != nil {
		return err
	}
	if err := tools.Register(load); err != nil {
		return err
	}
	for _, h := range w.extraTools {
		cmd, err := core.Wrap(h)
		if err != nil {
			return err
		}
		if err := tools.Register(cmd); err != nil {
			return err
		}
	}
	if a.llm == nil {
		a.script()
	}
	a.manager, err = session.New(session.Deps{
		Store: store, Models: fixedModels{llm: a.llm}, Tools: tools, System: skillsSystem, Skills: w.store,
		Sink: func(_ ports.ConversationID, e agent.Event) {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.events = append(a.events, e)
			if f, ok := e.(agent.ToolCallFinished); ok {
				a.finished = append(a.finished, f)
			}
		},
	})
	return err
}

func (w *skillsWorld) ask(text string) error {
	if err := w.start(); err != nil {
		return err
	}
	done, err := w.agent.manager.Start(context.Background(), skillsConversation, text)
	if err != nil {
		return err
	}
	select {
	case err := <-done:
		w.agent.outcome = err
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("the request did not end")
	}
}

func (w *skillsWorld) lastRequest() (ports.Request, error) {
	if w.agent.fake == nil {
		return ports.Request{}, errors.New("no scripted model")
	}
	reqs := w.agent.fake.Requests()
	if len(reqs) == 0 {
		return ports.Request{}, errors.New("the model received no request")
	}
	return reqs[len(reqs)-1], nil
}

// skillCall is the end of the single skills.load call.
func (w *skillsWorld) skillCall() (agent.ToolCallFinished, error) {
	w.agent.mu.Lock()
	defer w.agent.mu.Unlock()
	var calls []agent.ToolCallFinished
	for _, f := range w.agent.finished {
		if f.Name == skills.Name {
			calls = append(calls, f)
		}
	}
	if len(calls) != 1 {
		return agent.ToolCallFinished{}, fmt.Errorf("%d calls of %s, want 1 (outcome: %w)", len(calls), skills.Name, w.agent.outcome)
	}
	return calls[0], nil
}

func initSkillsAgent(sc *godog.ScenarioContext, world func() *skillsWorld) {
	step(sc, `^the user created the skill "([^"]+)" described "([^"]*)" with the instructions "([^"]*)"$`, func(name, desc, body string) error {
		w := world()
		w.create([]ports.SkillFile{{Path: "SKILL.md", Content: []byte("---\nname: " + name + "\ndescription: " + desc + "\n---\n" + body + "\n")}})
		return w.err
	})
	step(sc, `^the skill "([^"]+)" has the resource "([^"]+)" reading "([^"]*)"$`, func(name, path, content string) error {
		p := filepath.Join(world().dir(), name, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		return os.WriteFile(p, []byte(content+"\n"), 0o600)
	})
	step(sc, `^the model replies "([^"]*)" without loading a skill$`, func(text string) {
		world().agent.script(llmtest.Text(text))
	})
	step(sc, `^the model loads the skill "([^"]+)"$`, func(name string) {
		world().agent.script(llmtest.Calls("", llmtest.Call("s1", skills.Name, `{"name":"`+name+`"}`)), llmtest.Text("Done."))
	})
	step(sc, `^the model loads the resource "([^"]+)" of the skill "([^"]+)"$`, func(path, name string) {
		world().agent.script(llmtest.Calls("", llmtest.Call("s1", skills.Name, `{"name":"`+name+`","resource":"`+path+`"}`)), llmtest.Text("Done."))
	})
	step(sc, `^the user asks "([^"]*)"$`, func(text string) error { return world().ask(text) })
	step(sc, `^the provider "(Anthropic|OpenRouter|LM Studio)" replays a load of the skill "weekly-review" then an answer$`, func(name string) error {
		adapter, answer := adapterOpenAI, "lmstudio_text.sse"
		if name == adapterAnthropic {
			adapter, answer = adapterAnthropic, "text.sse"
		}
		if err := providers.use(adapter); err != nil {
			return err
		}
		if name == "OpenRouter" {
			providers.baseURL, providers.withKey = openai.OpenRouterURL, true
		}
		for _, file := range []string{"skills_load.sse", answer} {
			r, err := providers.recorded(file)
			if err != nil {
				return err
			}
			providers.transport.responses = append(providers.transport.responses, r)
		}
		if err := providers.build(); err != nil {
			return err
		}
		world().agent.llm = providers.llm
		return nil
	})
	initSkillsAgentThen(sc, world)
}

var indexLine = regexp.MustCompile(`(?m)^- ([a-z0-9-]+): (.*)$`)

func initSkillsAgentThen(sc *godog.ScenarioContext, world func() *skillsWorld) {
	step(sc, `^the system prompt lists the skills:$`, func(table *godog.Table) error {
		req, err := world().lastRequest()
		if err != nil {
			return err
		}
		var got, want []string
		for _, m := range indexLine.FindAllStringSubmatch(req.System, -1) {
			got = append(got, m[1]+": "+m[2])
		}
		for _, row := range table.Rows[1:] {
			want = append(want, strings.TrimSpace(row.Cells[0].Value)+": "+strings.TrimSpace(row.Cells[1].Value))
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("index %q, want %q, in:\n%s", got, want, req.System)
		}
		return nil
	})
	step(sc, `^the system prompt does not contain "([^"]*)"$`, func(text string) error {
		req, err := world().lastRequest()
		if err != nil {
			return err
		}
		if strings.Contains(req.System, text) {
			return fmt.Errorf("the system prompt contains %q:\n%s", text, req.System)
		}
		return nil
	})
	step(sc, `^the system prompt is the one without skills$`, func() error {
		req, err := world().lastRequest()
		if err != nil {
			return err
		}
		if req.System != skillsSystem {
			return fmt.Errorf("system prompt %q, want %q", req.System, skillsSystem)
		}
		return nil
	})
	step(sc, `^the tool "([^"]+)" is (offered|not offered) to the model$`, func(name, word string) error {
		req, err := world().lastRequest()
		if err != nil {
			return err
		}
		offered := slices.ContainsFunc(req.Tools, func(t ports.ToolSpec) bool { return t.Name == name })
		if offered != (word == "offered") {
			return fmt.Errorf("%s offered: %v", name, offered)
		}
		return nil
	})
	step(sc, `^the skill call succeeds without asking the user$`, func() error {
		w := world()
		f, err := w.skillCall()
		if err != nil {
			return err
		}
		if f.Status != command.StatusSuccess || f.Decision != ports.DecisionAuto {
			return fmt.Errorf("status %s, decision %s: %s", f.Status, f.Decision, f.Result)
		}
		if n := len(w.agent.approver.Requests()); n != 0 {
			return fmt.Errorf("%d validations asked", n)
		}
		return nil
	})
	step(sc, `^the model receives the skill text:$`, func(doc *godog.DocString) error {
		f, err := world().skillCall()
		if err != nil {
			return err
		}
		if strings.TrimSpace(f.Result) != strings.TrimSpace(doc.Content) {
			return fmt.Errorf("the model received:\n%s", f.Result)
		}
		return nil
	})
	step(sc, `^the skill call fails with "([^"]+)" and the parameters "([^"]*)"$`, func(code, params string) error {
		f, err := world().skillCall()
		if err != nil {
			return err
		}
		want := code
		if params != "" {
			kv := strings.Split(params, ", ")
			slices.Sort(kv)
			want += " " + strings.Join(kv, " ")
		}
		if f.Status != command.StatusFailed || !strings.Contains(f.Result, want) {
			return fmt.Errorf("status %s, result %q, want the code %q", f.Status, f.Result, want)
		}
		return nil
	})
	step(sc, `^the journal records the call of "([^"]+)" with the arguments "(.*)" decided "([^"]+)"$`, func(tool, args, decision string) error {
		// The journal keeps the digest of the arguments, never their
		// content (ADR 0025).
		want, err := argsDigest(args)
		if err != nil {
			return err
		}
		for _, e := range world().agent.journal.Entries() {
			if e.Tool == tool && e.ArgsDigest == want && string(e.Decision) == decision {
				return nil
			}
		}
		return fmt.Errorf("no journal entry %s %s %s in %+v", tool, args, decision, world().agent.journal.Entries())
	})
	step(sc, `^the first provider request has the line "([^"]*)" in its system prompt$`, func(line string) error {
		reqs := providers.transport.received()
		if len(reqs) == 0 {
			return errors.New("no request reached the provider")
		}
		if !strings.Contains(reqs[0].system(), line+"\n") {
			return fmt.Errorf("system prompt:\n%s", reqs[0].system())
		}
		return nil
	})
	step(sc, `^the first provider request declares the tool "([^"]+)"$`, func(name string) error {
		reqs := providers.transport.received()
		if len(reqs) == 0 || !slices.Contains(reqs[0].toolNames(), name) {
			return fmt.Errorf("tools declared: %v", func() []string {
				if len(reqs) == 0 {
					return nil
				}
				return reqs[0].toolNames()
			}())
		}
		return nil
	})
	step(sc, `^the second provider request returns "([^"]*)" for the call "([^"]+)"$`, func(text, id string) error {
		reqs := providers.transport.received()
		if len(reqs) != 2 {
			return fmt.Errorf("%d provider requests, want 2 (outcome: %w)", len(reqs), world().agent.outcome)
		}
		got, ok := reqs[1].toolResult(id)
		if !ok || !strings.Contains(got, text) {
			raw, _ := json.Marshal(reqs[1].body)
			return fmt.Errorf("result of %s: %q in %s", id, got, raw)
		}
		return nil
	})
}

// argsDigest is what the journal keeps of arguments (ADR 0025): "sha256:"
// and the hex SHA-256 of their canonical JSON (compact, keys sorted).
func argsDigest(args string) (string, error) {
	var v any
	if err := json.Unmarshal([]byte(args), &v); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// incognitoPort is the incognito fake, or a nil interface when no scenario
// turned incognito on (a typed nil would not mean "never incognito").
func (a *skillsAgent) incognitoPort() ports.Incognito {
	if a.incognito == nil {
		return nil
	}
	return a.incognito
}
