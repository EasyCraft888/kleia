package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/help"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// helpWorld drives the help module through the agent loop: a scripted model
// calls the tools, the real Command and the embedded user guide answer.
type helpWorld struct {
	language string // interface language
	approver *commandtest.Approver
	finished []agent.ToolCallFinished
	tainted  bool // the conversation once the model answered
}

// calls has the model call help tools one after the other, then answer.
func (w *helpWorld) calls(calls ...[2]string) error {
	guide, err := help.Load(kleia.UserGuide)
	if err != nil {
		return err
	}
	responses := make([]llmtest.Turn, 0, len(calls)+1)
	for i, c := range calls {
		responses = append(responses, llmtest.Calls("", llmtest.Call(fmt.Sprintf("h%d", i), c[0], c[1])))
	}
	responses = append(responses, llmtest.Text("Done."))
	rules, err := policy.WithDefaults(nil, help.Defaults()...)
	if err != nil {
		return err
	}
	w.approver = &commandtest.Approver{Log: &commandtest.Log{}}
	core, err := command.NewCore(command.Deps{
		Policy:   rules,
		Approver: w.approver,
		Journal:  &commandtest.Journal{Log: &commandtest.Log{}},
	})
	if err != nil {
		return err
	}
	tools := registry.New()
	for _, h := range help.Handlers(help.Deps{Guide: guide, Language: func() string { return w.language }}) {
		cmd, err := core.Wrap(h)
		if err != nil {
			return err
		}
		if err := tools.Register(cmd); err != nil {
			return err
		}
	}
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if f, ok := e.(agent.ToolCallFinished); ok {
			w.finished = append(w.finished, f)
		}
	})
	a, err := agent.New(llmtest.New(responses...), tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	conv := ports.Conversation{ID: "help"}
	if err := a.Send(context.Background(), &conv, "How does Kleia work?"); err != nil {
		return err
	}
	w.tainted = conv.Contaminated
	return nil
}

func readArgs(ref string) string {
	page, section, _ := strings.Cut(ref, "#")
	raw, _ := json.Marshal(map[string]string{"page": page, "section": section})
	return string(raw)
}

// finishedCall is the end of the n-th help call of the step.
func (w *helpWorld) finishedCall(n int) (agent.ToolCallFinished, error) {
	if len(w.finished) <= n {
		return agent.ToolCallFinished{}, fmt.Errorf("%d help calls finished, want more than %d", len(w.finished), n)
	}
	return w.finished[n], nil
}

func (w *helpWorld) lastCall() (agent.ToolCallFinished, error) {
	return w.finishedCall(len(w.finished) - 1)
}

func initHelp(sc *godog.ScenarioContext) {
	var w *helpWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &helpWorld{}
		return ctx, nil
	})
	initHelpWhen(sc, func() *helpWorld { return w })
	initHelpThen(sc, func() *helpWorld { return w })
}

func initHelpWhen(sc *godog.ScenarioContext, world func() *helpWorld) {
	step(sc, `^the interface language is "([^"]*)"$`, func(lang string) error {
		world().language = lang
		return nil
	})
	step(sc, `^the model searches the user guide for "([^"]+)", then reads the section "([^"]+)"$`, func(query, ref string) error {
		raw, err := json.Marshal(map[string]string{"query": query})
		if err != nil {
			return err
		}
		return world().calls([2]string{help.SearchName, string(raw)}, [2]string{help.ReadName, readArgs(ref)})
	})
	step(sc, `^the model reads the section "([^"]+)" of the user guide$`, func(ref string) error {
		return world().calls([2]string{help.ReadName, readArgs(ref)})
	})
	step(sc, `^the model reads the page "([^"]+)" of the user guide$`, func(page string) error {
		return world().calls([2]string{help.ReadName, fmt.Sprintf(`{"page": %q}`, page)})
	})
	step(sc, `^the model lists the pages of the user guide$`, func() error {
		return world().calls([2]string{help.ListName, `{}`})
	})
}

func initHelpThen(sc *godog.ScenarioContext, world func() *helpWorld) {
	step(sc, `^every help call succeeds without asking the user$`, func() error {
		w := world()
		if len(w.finished) == 0 {
			return fmt.Errorf("no help call")
		}
		for _, f := range w.finished {
			if f.Status != command.StatusSuccess {
				return fmt.Errorf("%s: status %s: %s", f.Name, f.Status, f.Result)
			}
			if f.Untrusted {
				return fmt.Errorf("%s: result marked untrusted", f.Name)
			}
		}
		if n := len(w.approver.Requests()); n != 0 {
			return fmt.Errorf("%d approval requests, want none", n)
		}
		return nil
	})
	step(sc, `^the help conversation is not tainted$`, func() error {
		if world().tainted {
			return fmt.Errorf("the conversation is tainted")
		}
		return nil
	})
	step(sc, `^the first hit of the search is "([^"]+)"$`, func(ref string) error {
		f, err := world().finishedCall(0)
		if err != nil {
			return err
		}
		var res help.SearchResult
		if err := json.Unmarshal(f.Data, &res); err != nil {
			return err
		}
		if len(res.Hits) == 0 {
			return fmt.Errorf("no hit: %s", f.Result)
		}
		if got := res.Hits[0].Page + "#" + res.Hits[0].Section; got != ref {
			return fmt.Errorf("first hit %s, want %s:\n%s", got, ref, f.Result)
		}
		return nil
	})
	step(sc, `^the model receives the section "([^"]+)" in "([^"]+)", starting with "([^"]+)"$`, func(ref, lang, start string) error {
		f, err := world().lastCall()
		if err != nil {
			return err
		}
		var res help.ReadResult
		if err := json.Unmarshal(f.Data, &res); err != nil {
			return err
		}
		if got := res.Page + "#" + res.Section; got != ref || res.Lang != lang {
			return fmt.Errorf("read %s in %s, want %s in %s", got, res.Lang, ref, lang)
		}
		header := fmt.Sprintf("User guide, %s (%s):\n\n", ref, lang)
		if !strings.HasPrefix(f.Result, header+start) {
			return fmt.Errorf("the model received:\n%s", f.Result)
		}
		return nil
	})
	step(sc, `^the model receives every page of the table of contents, in order$`, func() error {
		f, err := world().lastCall()
		if err != nil {
			return err
		}
		var toc struct {
			Pages []string `json:"pages"`
		}
		raw, err := kleia.UserGuide.ReadFile("docs/user/toc.json")
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &toc); err != nil {
			return err
		}
		var res help.ListResult
		if err := json.Unmarshal(f.Data, &res); err != nil {
			return err
		}
		got := make([]string, 0, len(res.Pages))
		for _, p := range res.Pages {
			got = append(got, p.Slug)
		}
		if strings.Join(got, ",") != strings.Join(toc.Pages, ",") {
			return fmt.Errorf("pages %v, want %v", got, toc.Pages)
		}
		return nil
	})
	step(sc, `^the help call ends with "([^"]+)"$`, func(status string) error {
		f, err := world().lastCall()
		if err != nil {
			return err
		}
		if string(f.Status) != status {
			return fmt.Errorf("status %s, want %s: %s", f.Status, status, f.Result)
		}
		return nil
	})
	step(sc, `^the model is told to call "([^"]+)"$`, func(tool string) error {
		f, err := world().lastCall()
		if err != nil {
			return err
		}
		if !strings.Contains(f.Result, tool) {
			return fmt.Errorf("the model received: %s", f.Result)
		}
		return nil
	})
}
