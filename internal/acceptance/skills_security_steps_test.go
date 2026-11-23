package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/skills"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

func initSkillsSecurity(sc *godog.ScenarioContext, world func() *skillsWorld) {
	step(sc, `^the side-effect tool "([^"]+)" (runs on its own|asks the user)$`, func(name, how string) {
		w := world()
		h := commandtest.NewHandler(name)
		h.Impact = command.SideEffect
		w.extraTools = append(w.extraTools, h)
		level := ports.LevelAuto
		if how == "asks the user" {
			level = ports.LevelConfirm
		}
		w.agent.rules = append(w.agent.rules, ports.PermissionRule{Pattern: name, Level: level})
	})
	step(sc, `^the user imported and enabled the skill "([^"]+)" described "([^"]*)" with the instructions "([^"]*)"$`, func(name, desc, body string) error {
		w := world()
		_, err := w.store.Create(context.Background(), ports.NewSkill{
			Files:  []ports.SkillFile{{Path: "SKILL.md", Content: []byte("---\nname: " + name + "\ndescription: " + desc + "\n---\n" + body + "\n")}},
			Origin: ports.SkillImported, Source: name + ".zip",
		})
		if err != nil {
			return err
		}
		return w.store.SetEnabled(context.Background(), name, true)
	})
	step(sc, `^the model loads the skill "([^"]+)" then calls "([^"]+)"$`, func(name, tool string) {
		world().agent.script(
			llmtest.Calls("", llmtest.Call("s1", skills.Name, `{"name":"`+name+`"}`)),
			llmtest.Calls("", llmtest.Call("t1", tool, `{}`)),
			llmtest.Text("Done."),
		)
	})
	step(sc, `^the skill load is (trusted|untrusted)$`, func(word string) error {
		f, err := world().skillCall()
		if err != nil {
			return err
		}
		if f.Status != command.StatusSuccess || f.Untrusted != (word == "untrusted") {
			return fmt.Errorf("status %s, untrusted %v", f.Status, f.Untrusted)
		}
		return nil
	})
	step(sc, `^the skill conversation is (tainted|not tainted)$`, func(word string) error {
		conv, err := world().agent.store.Load(context.Background(), skillsConversation)
		if err != nil {
			return err
		}
		if conv.Contaminated != (word == "tainted") {
			return fmt.Errorf("tainted: %v", conv.Contaminated)
		}
		return nil
	})
	step(sc, `^"([^"]+)" (runs without asking the user|asks the user before running)$`, func(tool, how string) error {
		w := world()
		asked := slices.ContainsFunc(w.agent.approver.Requests(), func(r ports.ApprovalRequest) bool { return r.Tool == tool })
		if asked != (how == "asks the user before running") {
			return fmt.Errorf("%s asked the user: %v", tool, asked)
		}
		w.agent.mu.Lock()
		defer w.agent.mu.Unlock()
		for _, f := range w.agent.finished {
			if f.Name == tool && f.Status == command.StatusSuccess {
				return nil
			}
		}
		return fmt.Errorf("%s did not run", tool)
	})
	step(sc, `^every journal entry belongs to the conversation "([^"]+)"$`, func(id string) error {
		entries := world().agent.journal.Entries()
		if len(entries) == 0 {
			return errors.New("empty journal")
		}
		for _, e := range entries {
			if string(e.Conversation) != id {
				return fmt.Errorf("entry %s of conversation %q", e.Tool, e.Conversation)
			}
		}
		return nil
	})
}

func initSkillsEditor(sc *godog.ScenarioContext, world func() *skillsWorld) {
	save := func(original, name, desc, body string) error {
		_, err := wails.NewSkillsService(world().store).Save(context.Background(), original, wails.SkillDraft{
			Name: name, Description: desc, Instructions: body,
		})
		return err
	}
	step(sc, `^the user saves in the editor the new skill "([^"]+)" described "([^"]*)" with the instructions "([^"]*)"$`,
		func(name, desc, body string) error { return save("", name, desc, body) })
	step(sc, `^the user saves in the editor the skill "([^"]+)" as "([^"]+)" described "([^"]*)" with the instructions "([^"]*)"$`,
		func(original, name, desc, body string) error { return save(original, name, desc, body) })
}
