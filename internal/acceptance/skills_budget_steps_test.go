package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
)

// answerUsage is the usage of the assistant messages of the conversation.
func (w *skillsWorld) answerUsage() ([]*ports.MessageUsage, error) {
	conv, err := w.agent.store.Load(context.Background(), skillsConversation)
	if err != nil {
		return nil, err
	}
	var out []*ports.MessageUsage
	for _, m := range conv.Messages {
		if m.Role == ports.RoleAssistant && m.Usage != nil {
			out = append(out, m.Usage)
		}
	}
	if len(out) != 2 {
		return nil, fmt.Errorf("%d model calls with usage, want 2", len(out))
	}
	return out, nil
}

// indexTokens is the estimate of the index the model received.
func (w *skillsWorld) indexTokens() (int, error) {
	reqs := w.agent.fake.Requests()
	if len(reqs) == 0 {
		return 0, errors.New("no model request")
	}
	return skill.Tokens(strings.TrimPrefix(reqs[0].System, skillsSystem+"\n\n")), nil
}

func initSkillsBudget(sc *godog.ScenarioContext, world func() *skillsWorld) {
	step(sc, `^incognito is on and the user's audit log switch is (on|off)$`, func(sw string) {
		f := incognitotest.New()
		f.Set(true, ports.IncognitoSettings{AuditLog: sw == "on", History: true, Logs: true})
		world().agent.incognito = f
	})
	step(sc, `^no journal entry was written for the session$`, func() error {
		if n := len(world().agent.journal.Entries()); n != 0 {
			return fmt.Errorf("%d journal entries, want none", n)
		}
		return nil
	})
	step(sc, `^the model received the instructions "([^"]+)"$`, func(text string) error {
		for _, req := range world().agent.fake.Requests() {
			for _, m := range req.Messages {
				for _, p := range m.Parts {
					if r, ok := p.(ports.ToolResultPart); ok && strings.Contains(r.Content, text) {
						return nil
					}
				}
			}
		}
		return fmt.Errorf("the model never received %q", text)
	})
	step(sc, `^the model's context window is (\d+) tokens$`, func(n int) {
		w := world()
		w.agent.script()
		w.agent.fake.WithCapabilities(ports.Capabilities{Tools: true, ContextWindow: n})
	})
	step(sc, `^the first model call of the answer counts the index of the skills only$`, func() error {
		w := world()
		usage, err := w.answerUsage()
		if err != nil {
			return err
		}
		index, err := w.indexTokens()
		if err != nil {
			return err
		}
		if index == 0 || usage[0].SkillTokens != index {
			return fmt.Errorf("first call: %d skill tokens, want the index's %d", usage[0].SkillTokens, index)
		}
		return nil
	})
	step(sc, `^the second model call counts the index and the loaded skill$`, func() error {
		w := world()
		usage, err := w.answerUsage()
		if err != nil {
			return err
		}
		index, err := w.indexTokens()
		if err != nil {
			return err
		}
		f, err := w.skillCall()
		if err != nil {
			return err
		}
		if want := index + skill.Tokens(f.Result); usage[1].SkillTokens != want {
			return fmt.Errorf("second call: %d skill tokens, want %d", usage[1].SkillTokens, want)
		}
		return nil
	})
	step(sc, `^the thread shows the skill tokens of each call$`, func() error {
		conv, err := world().agent.store.Load(context.Background(), skillsConversation)
		if err != nil {
			return err
		}
		for _, m := range wails.Transcript(conv.Messages, nil) {
			if m.Role != "assistant" {
				continue
			}
			if len(m.Usage) != 2 || m.Usage[0].SkillTokens == 0 || m.Usage[1].SkillTokens <= m.Usage[0].SkillTokens {
				return fmt.Errorf("usage of the answer: %+v", m.Usage)
			}
			return nil
		}
		return errors.New("no answer in the thread")
	})
	step(sc, `^the skill call fails with the code "([^"]+)" for the skill "([^"]+)"$`, func(code, name string) error {
		f, err := world().skillCall()
		if err != nil {
			return err
		}
		if f.Status != command.StatusFailed || !strings.Contains(f.Result, code) || !strings.Contains(f.Result, "name="+name) {
			return fmt.Errorf("status %s, result %q", f.Status, f.Result)
		}
		return nil
	})
	step(sc, `^the model receives no part of the instructions$`, func() error {
		for _, req := range world().agent.fake.Requests() {
			for _, m := range req.Messages {
				for _, p := range m.Parts {
					if r, ok := p.(ports.ToolResultPart); ok && strings.Contains(r.Content, "List the open tasks") {
						return errors.New("the instructions reached the model")
					}
				}
			}
		}
		return nil
	})
}
