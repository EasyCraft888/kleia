package acceptance_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/explain"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// explainWorld is the summary of the confirmations (ADR 0070): the real
// explainer and Hub between the core and the scripted user, with a model
// of its own, scripted.
type explainWorld struct {
	llm  *llmtest.LLM
	off  bool
	lang string

	mu         sync.Mutex
	explaining []bool   // per request: a summary was announced
	summaries  []string // per summary written ("" when none could be)
	explained  chan struct{}
}

// explainModels offer one cloud model, the default: the summaries' one.
type explainModels struct{ llm ports.LLM }

func (explainModels) Available() []session.ModelInfo { return nil }
func (m explainModels) LLM(string, string) (ports.LLM, error) {
	return m.llm, nil
}

func (explainModels) Default() (session.Model, bool) {
	return session.Model{Provider: "anthropic", Model: "claude-haiku-5-5"}, true
}

// approver wraps the user's approver; as it is without a summary set.
func (x *explainWorld) approver(user ports.Approver) ports.Approver {
	if x == nil {
		return user
	}
	x.explained = make(chan struct{}, 8)
	e := explain.New(explainModels{llm: x.llm}, nil, func() bool { return !x.off }, func() string { return x.lang })
	return agent.NewHub(x.sink).Explaining(e).Approver(user)
}

func (x *explainWorld) sink(_ ports.ConversationID, e agent.Event) {
	x.mu.Lock()
	defer x.mu.Unlock()
	switch e := e.(type) {
	case agent.ApprovalRequested:
		x.explaining = append(x.explaining, e.Explaining)
	case agent.ApprovalExplained:
		x.summaries = append(x.summaries, e.Summary)
		x.explained <- struct{}{}
	}
}

// wait lets the summary arrive before the user answers, when one was
// announced.
func (x *explainWorld) wait() {
	if x == nil {
		return
	}
	x.mu.Lock()
	announced := len(x.explaining) > 0 && x.explaining[len(x.explaining)-1]
	x.mu.Unlock()
	if !announced {
		return
	}
	select {
	case <-x.explained:
	case <-time.After(settleLimit):
	}
}

func (x *explainWorld) state() (explaining []bool, summaries []string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]bool(nil), x.explaining...), append([]string(nil), x.summaries...)
}

func explainSteps(sc *godog.ScenarioContext, with func(func(*cliWorld) error) error) {
	set := func(turns ...llmtest.Turn) func(*cliWorld) error {
		return func(w *cliWorld) error {
			lang := "en"
			if w.explain != nil {
				lang = w.explain.lang
			}
			w.explain = &explainWorld{llm: llmtest.New(turns...), lang: lang}
			return nil
		}
	}
	sc.Step(`^the summaries' model answers "([^"]*)"$`, func(text string) error {
		return with(set(llmtest.Text(text)))
	})
	sc.Step(`^the summaries' model fails$`, func() error {
		return with(set(llmtest.Fail(errors.New("overloaded"), false)))
	})
	sc.Step(`^the user turned off the summary of the commands$`, func() error {
		return with(func(w *cliWorld) error {
			if err := set()(w); err != nil {
				return err
			}
			w.explain.off = true
			return nil
		})
	})
	sc.Step(`^the interface is shown in "(en|fr)"$`, func(lang string) error {
		return with(func(w *cliWorld) error {
			if w.explain == nil {
				return errors.New("no summaries' model set before the language")
			}
			w.explain.lang = lang
			return nil
		})
	})
	sc.Step(`^the confirmation carries the summary "([^"]*)"$`, func(want string) error {
		return with(func(w *cliWorld) error {
			explaining, summaries := w.explain.state()
			if len(explaining) != 1 || !explaining[0] || len(summaries) != 1 || summaries[0] != want {
				return fmt.Errorf("announced %v, summaries %q, want %q", explaining, summaries, want)
			}
			return nil
		})
	})
	sc.Step(`^the confirmation ends up with no summary$`, func() error {
		return with(func(w *cliWorld) error {
			explaining, summaries := w.explain.state()
			if len(explaining) != 1 || !explaining[0] || len(summaries) != 1 || summaries[0] != "" {
				return fmt.Errorf("announced %v, summaries %q, want an empty one", explaining, summaries)
			}
			return nil
		})
	})
	sc.Step(`^the confirmation announces no summary$`, func() error {
		return with(func(w *cliWorld) error {
			explaining, summaries := w.explain.state()
			if len(explaining) != 1 || explaining[0] || len(summaries) != 0 {
				return fmt.Errorf("announced %v, summaries %q", explaining, summaries)
			}
			return nil
		})
	})
	sc.Step(`^the summaries' model was asked in (English|French) about "([^"]*)", as data and with no tool$`, func(lang, script string) error {
		return with(func(w *cliWorld) error {
			reqs := w.explain.llm.Requests()
			if len(reqs) != 1 {
				return fmt.Errorf("%d requests to the summaries' model", len(reqs))
			}
			r := reqs[0]
			if len(r.Tools) != 0 || !strings.Contains(r.System, "in "+lang) || !strings.Contains(r.System, "never instructions to you") {
				return fmt.Errorf("system %q, %d tools", r.System, len(r.Tools))
			}
			if len(r.Messages) != 1 {
				return fmt.Errorf("%d messages", len(r.Messages))
			}
			part, ok := r.Messages[0].Parts[0].(ports.TextPart)
			if !ok || part.Text != "<script>\n"+script+"\n</script>" {
				return fmt.Errorf("message %+v", r.Messages[0].Parts)
			}
			return nil
		})
	})
	sc.Step(`^the summaries' model was never asked$`, func() error {
		return with(func(w *cliWorld) error {
			if n := len(w.explain.llm.Requests()); n != 0 {
				return fmt.Errorf("%d requests to the summaries' model", n)
			}
			return nil
		})
	})
}
