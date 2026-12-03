package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of an artifact keeping its contamination origin (F7-6, ADR 0088,
// "Reading an artifact back"), in the world of the web page artifact: the
// page is made by artifact.create through the real security core, file
// system and store; it is read back by files.read through the same core, in
// a new conversation, or attached by the user through the interface's
// ChatService on the send world's real session manager. What F7-6 adds is
// reached through artifact_origin_seam_test.go only.

// originReadCall is the id of the model's call to files.read.
const originReadCall = "read-1"

// trustWords are the words of an operation that would lift the mark of an
// artifact: none may name a tool or an action on artifacts.
var trustWords = regexp.MustCompile(`(?i)trust|untaint|decontaminat|clean|clear|unmark|whitelist|allowlist`)

// artifactOrigin is the state of a scenario of origin.feature.
type artifactOrigin struct {
	// readers are the conversations that read a page, by id, once read.
	readers  map[ports.ConversationID]ports.Conversation
	finished []agent.ToolCallFinished
	// send is the world of the user's attachments, nil until one is sent;
	// sent is the conversation it was sent in.
	send *sendWorld
	sent ports.ConversationID
	// tools and actions are the names of the assistant's tools and of the
	// interface's actions on artifacts.
	tools, actions []string
}

// read has the model read the page named with files.read, once, in a new
// clean conversation.
func (origin *artifactOrigin) read(ctx context.Context, world *artifactWorld, name string, id ports.ConversationID) error {
	raw, err := json.Marshal(map[string]any{"path": filepath.Join(world.artifacts, name)})
	if err != nil {
		return err
	}
	llm := llmtest.New(llmtest.Calls("", llmtest.Call(originReadCall, files.ReadName, string(raw))), llmtest.Text("Done."))
	rules, err := policy.WithDefaults(nil, files.Defaults()...)
	if err != nil {
		return err
	}
	core, err := command.NewCore(command.Deps{Policy: rules, Approver: world.approver, Journal: world.journal})
	if err != nil {
		return err
	}
	deps := files.Deps{Settings: func() ports.Settings { return world.settings }, Protected: world.app.Protected()}
	withArtifactOrigins(&deps, world.store)
	tools := registry.New()
	for _, handler := range files.Handlers(deps) {
		wrapped, err := core.Wrap(handler)
		if err != nil {
			return err
		}
		if err := tools.Register(wrapped); err != nil {
			return err
		}
	}
	hub := agent.NewHub(func(_ ports.ConversationID, event agent.Event) {
		if finished, ok := event.(agent.ToolCallFinished); ok {
			origin.finished = append(origin.finished, finished)
		}
	})
	assistant, err := agent.New(llm, tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	conversation := ports.Conversation{ID: id}
	if err := assistant.Send(ctx, &conversation, "Read my page."); err != nil {
		return err
	}
	origin.readers[id] = conversation
	return nil
}

// reader is a conversation that read a page.
func (origin *artifactOrigin) reader(id string) (ports.Conversation, error) {
	conversation, ok := origin.readers[ports.ConversationID(id)]
	if !ok {
		return ports.Conversation{}, fmt.Errorf("the conversation %s read no page", id)
	}
	return conversation, nil
}

// attach has the user pick the page named in the native dialog, then send
// it in a new conversation, through the interface's ChatService.
func (origin *artifactOrigin) attach(ctx context.Context, world *artifactWorld, name string, id ports.ConversationID) error {
	send, err := newSendWorld(ctx)
	if err != nil {
		return err
	}
	origin.send, origin.sent = send, id
	withAttachmentOrigins(send, world.store)
	if err := send.services(); err != nil {
		return err
	}
	if err := send.createConversation(ctx, id); err != nil {
		return err
	}
	send.picker.paths = []string{filepath.Join(world.artifacts, name)}
	results, err := send.chat.PickFiles(ctx, "register", nil)
	send.keep(results, err)
	if send.regErr != nil {
		return fmt.Errorf("attaching %s: %w", name, send.regErr)
	}
	if err := send.sendNames(ctx, id, "Look at this page.", name); err != nil {
		return err
	}
	if send.sendErr != nil {
		return fmt.Errorf("sending %s: %w", name, send.sendErr)
	}
	return nil
}

func initArtifactOrigin(sc *godog.ScenarioContext, current func() *artifactWorld) {
	var origin *artifactOrigin
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		origin = &artifactOrigin{readers: map[ports.ConversationID]ports.Conversation{}}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if origin != nil && origin.send != nil {
			if origin.send.manager != nil {
				origin.send.manager.Cancel(origin.sent)
			}
			origin.send.close()
		}
		return ctx, nil
	})

	// What happened to the page before.
	step(sc, `^the model rewrote the page "([^"]+)" with "([^"]*)" in the clean conversation "([^"]+)"$`,
		func(ctx context.Context, name, content, id string) error {
			world := current()
			world.conversation, world.contaminated = ports.ConversationID(id), false
			if err := world.change(ctx, name, map[string]any{"content": content}); err != nil {
				return err
			}
			_, err := world.succeeded()
			return err
		})

	// The reading.
	step(sc, `^the model reads the page "([^"]+)" in the new conversation "([^"]+)"$`, func(ctx context.Context, name, id string) error {
		return origin.read(ctx, current(), name, ports.ConversationID(id))
	})
	step(sc, `^the user attaches the page "([^"]+)" from disk and sends it in the new conversation "([^"]+)"$`,
		func(ctx context.Context, name, id string) error {
			return origin.attach(ctx, current(), name, ports.ConversationID(id))
		})
	step(sc, `^the user and the assistant look for a way to mark an artifact as trusted$`, func() {
		for _, handler := range artifact.Handlers(current().deps()) {
			origin.tools = append(origin.tools, handler.Spec().Name)
		}
		service := reflect.TypeFor[*wails.ArtifactService]()
		for index := range service.NumMethod() {
			origin.actions = append(origin.actions, service.Method(index).Name)
		}
	})

	// The outcome.
	step(sc, `^the model is given "([^"]*)" as the content of "([^"]+)"$`, func(content, name string) error {
		for _, finished := range origin.finished {
			if finished.Name != files.ReadName {
				continue
			}
			if finished.Status != command.StatusSuccess || !strings.Contains(finished.Result, content) {
				return fmt.Errorf("reading %s: status %s, result %q, want %q", name, finished.Status, finished.Result, content)
			}
			return nil
		}
		return fmt.Errorf("%s was not read", name)
	})
	step(sc, `^the conversation "([^"]+)" is treated as having read external content$`, func(id string) error {
		conversation, err := origin.reader(id)
		if err != nil {
			return err
		}
		if !conversation.Contaminated {
			return fmt.Errorf("the conversation %s is not marked as having read external content", id)
		}
		return nil
	})
	step(sc, `^the conversation "([^"]+)" has not read external content$`, func(id string) error {
		conversation, err := origin.reader(id)
		if err != nil {
			return err
		}
		if conversation.Contaminated {
			return fmt.Errorf("the conversation %s is marked as having read external content", id)
		}
		return nil
	})
	step(sc, `^the reading of "([^"]+)" is external content in the history of "([^"]+)"$`, func(name, id string) error {
		conversation, err := origin.reader(id)
		if err != nil {
			return err
		}
		for _, message := range conversation.Messages {
			for _, part := range message.Parts {
				result, ok := part.(ports.ToolResultPart)
				if !ok || result.CallID != originReadCall {
					continue
				}
				if !result.Untrusted || message.Origin != ports.OriginExternal {
					return fmt.Errorf("the reading of %s is in the history as untrusted %v, origin %s", name, result.Untrusted, message.Origin)
				}
				return nil
			}
		}
		return fmt.Errorf("no reading of %s in the history of %s", name, id)
	})
	step(sc, `^the conversation "([^"]+)", once sent, is treated as having read external content$`, func(ctx context.Context, id string) error {
		if origin.send == nil {
			return errors.New("nothing was sent")
		}
		saved, err := origin.send.db.Load(ctx, ports.ConversationID(id))
		if err != nil {
			return err
		}
		if !saved.Contaminated {
			return fmt.Errorf("the conversation %s is saved as not having read external content", id)
		}
		return nil
	})
	step(sc, `^the record of "([^"]+)" is still contaminated, with the hash of "([^"]*)"$`, func(ctx context.Context, name, content string) error {
		record, err := current().recordOf(ctx, name)
		if err != nil {
			return err
		}
		if !record.Contaminated || record.Hash != artifactHash(content) {
			return fmt.Errorf("record %+v, want it contaminated with the hash %s", record, artifactHash(content))
		}
		return nil
	})
	step(sc, `^no tool of the assistant on artifacts marks one as trusted$`, func() error {
		return noTrustOperation("tools", origin.tools)
	})
	step(sc, `^no action of the interface on artifacts marks one as trusted$`, func() error {
		return noTrustOperation("actions", origin.actions)
	})
}

// noTrustOperation fails when one of the names of operations would lift
// the mark of an artifact, or when there are no names to look at.
func noTrustOperation(kind string, names []string) error {
	if len(names) == 0 {
		return fmt.Errorf("no %s on artifacts were found", kind)
	}
	for _, name := range names {
		if trustWords.MatchString(name) {
			return fmt.Errorf("the %s on artifacts include %s, which marks one as trusted", kind, name)
		}
	}
	return nil
}
