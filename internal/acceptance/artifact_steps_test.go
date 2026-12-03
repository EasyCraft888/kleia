package acceptance_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of the web page artifact (F7-2, ADR 0088): a scripted model calls
// artifact.create through the real security core, on the real file system,
// fsguard and SQLite store; the viewer's asset route is the Wails adapter's
// handler, asked as the WebView would.

// artifactConversation is the conversation of a scenario that names none.
const artifactConversation = ports.ConversationID("chat")

// artifactQuoted is a quoted argument: in double quotes, or in single quotes
// when it holds double quotes (HTML attributes).
const artifactQuoted = `(?:"([^"]*)"|'([^']*)')`

// artifactCardView is the data of the card (Output.Data of artifact.create).
type artifactCardView struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
	// Changed: the card is the change of an artifact (artifact.update).
	Changed bool `json:"changed"`
}

type artifactWorld struct {
	root      string // temporary root, resolved (no symbolic link)
	projects  string // the allowed folder "Projects"
	artifacts string // the artifacts folder, created on first use
	outside   string // a folder outside the allowed ones
	app       appdirs.Dirs
	settings  ports.Settings
	store     *sqlite.Store
	mode      *incognito.Mode
	approver  *commandtest.Approver
	journal   *commandtest.Journal
	// permissions hold the conversations' dedicated grants, grants save the
	// ones "always, even in contaminated conversations" grants (ADR 0079);
	// defaultGrants are the dedicated grants of the user's defaults.
	permissions   *commandtest.Permissions
	grants        *commandtest.Grants
	defaultGrants []ports.Grant
	// rules are the user's permission rules, before the module's defaults.
	rules []ports.PermissionRule
	// whileAsked are what the user does while a confirmation waits, before
	// answering it: run once, at the next confirmation (F7-11).
	whileAsked []func() error
	llm        *llmtest.LLM
	finished   []agent.ToolCallFinished
	// conversation is the conversation of the next call; contaminated, when
	// it has read external content.
	conversation ports.ConversationID
	contaminated bool
	// tool is the artifact tool the model called last.
	tool string
	// answer is what the asset route answered the viewer.
	answer *httptest.ResponseRecorder
}

func newArtifactWorld(ctx context.Context) (*artifactWorld, error) {
	temporary, err := os.MkdirTemp("", "kleia-artifacts-")
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(temporary)
	if err != nil {
		return nil, err
	}
	world := &artifactWorld{
		root:         root,
		projects:     filepath.Join(root, "Projects"),
		artifacts:    filepath.Join(root, "Documents", "Kleia"),
		outside:      filepath.Join(root, "outside"),
		app:          appdirs.In(filepath.Join(root, "Application Support", appdirs.Name)),
		journal:      &commandtest.Journal{Log: &commandtest.Log{}},
		approver:     &commandtest.Approver{Log: &commandtest.Log{}},
		permissions:  &commandtest.Permissions{},
		conversation: artifactConversation,
	}
	world.grants = &commandtest.Grants{Perms: world.permissions}
	for _, folder := range []string{world.projects, world.outside} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return nil, err
		}
	}
	// Every switch of incognito on, as a fresh configuration has them.
	world.settings.Incognito = ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}
	world.mode = incognito.New(func() ports.Settings { return world.settings })
	world.store, err = openStore(ctx, ":memory:")
	if err != nil {
		return nil, err
	}
	return world, nil
}

func (world *artifactWorld) close() {
	if world.store != nil {
		_ = world.store.Close()
	}
	_ = os.RemoveAll(world.root)
}

// deps are the module's dependencies, as the composition root builds them.
func (world *artifactWorld) deps() artifact.Deps {
	return artifact.Deps{
		Settings:  func() ports.Settings { return world.settings },
		Protected: world.app.Protected(),
		Store:     world.store,
		Incognito: world.mode,
	}
}

// create has the model call artifact.create once in the world's
// conversation, then answer.
func (world *artifactWorld) create(ctx context.Context, args map[string]any) error {
	return world.call(ctx, artifact.CreateName, args)
}

// call has the model call the artifact tool once in the world's
// conversation, then answer.
func (world *artifactWorld) call(ctx context.Context, tool string, args map[string]any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	world.tool = tool
	world.llm = llmtest.New(llmtest.Calls("", llmtest.Call("a1", tool, string(raw))), llmtest.Text("Done."))
	rules, err := policy.WithDefaults(world.rules, artifact.Defaults()...)
	if err != nil {
		return err
	}
	core, err := command.NewCore(command.Deps{
		Policy: rules.WithGrants(world.defaultGrants), Approver: waitingApprover{world: world}, Journal: world.journal,
		Permissions: world.permissions, Grants: world.grants,
	})
	if err != nil {
		return err
	}
	tools := registry.New()
	for _, handler := range artifact.Handlers(world.deps()) {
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
			world.finished = append(world.finished, finished)
		}
	})
	assistant, err := agent.New(world.llm, tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	active := world.mode.State().Active
	conversation := ports.Conversation{ID: world.conversation, Contaminated: world.contaminated, Incognito: active}
	// A conversation outside incognito is saved before its replies, as the
	// session manager does: its records belong to a stored conversation.
	if !active {
		if err := world.store.Save(ctx, conversation); err != nil {
			return err
		}
	}
	return assistant.Send(ctx, &conversation, "Make me a page.")
}

func (world *artifactWorld) createPage(ctx context.Context, name, content string) error {
	return world.create(ctx, map[string]any{"name": name, "content": content})
}

// last is the end of the model's last call to an artifact tool.
func (world *artifactWorld) last() (agent.ToolCallFinished, error) {
	for index := len(world.finished) - 1; index >= 0; index-- {
		if world.finished[index].Name == world.tool {
			return world.finished[index], nil
		}
	}
	return agent.ToolCallFinished{}, fmt.Errorf("%s was not called", world.tool)
}

func (world *artifactWorld) succeeded() (agent.ToolCallFinished, error) {
	finished, err := world.last()
	if err != nil {
		return finished, err
	}
	if finished.Status != command.StatusSuccess {
		return finished, fmt.Errorf("status %s: %s (error %s)", finished.Status, finished.Result, artifactErrorText(finished))
	}
	return finished, nil
}

func (world *artifactWorld) card() (artifactCardView, error) {
	finished, err := world.succeeded()
	if err != nil {
		return artifactCardView{}, err
	}
	var card artifactCardView
	if err := json.Unmarshal(finished.Data, &card); err != nil {
		return artifactCardView{}, fmt.Errorf("card data %q: %w", finished.Data, err)
	}
	return card, nil
}

func (world *artifactWorld) folder(name string) string {
	switch name {
	case "Projects":
		return world.projects
	default:
		return filepath.Join(world.root, name)
	}
}

// artifactErrorText is the error code of a call, for a failure message: the
// call's error may be a nil pointer, which wrapping would dereference.
func artifactErrorText(finished agent.ToolCallFinished) string {
	if finished.Error == nil {
		return "none"
	}
	return finished.Error.Error()
}

func artifactText(double, single string) string {
	if single != "" {
		return single
	}
	return double
}

func artifactHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func artifactHolds(folder, name, content string) error {
	data, err := os.ReadFile(filepath.Join(folder, name))
	if err != nil {
		return err
	}
	if string(data) != content {
		return fmt.Errorf("%s reads %q, want %q", name, data, content)
	}
	return nil
}

func artifactAbsent(folder, name string) error {
	_, err := os.Stat(filepath.Join(folder, name))
	if err == nil {
		return fmt.Errorf("%s was written in %s", name, folder)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func initArtifacts(sc *godog.ScenarioContext) {
	var world *artifactWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		var err error
		world, err = newArtifactWorld(ctx)
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if world != nil {
			world.close()
		}
		return ctx, nil
	})

	initScriptedPage(sc, func() *artifactWorld { return world })
	initChangingPage(sc, func() *artifactWorld { return world })
	initRecheckedChange(sc, func() *artifactWorld { return world })
	initBrokeredRequest(sc, func() *artifactWorld { return world })
	initArtifactOrigin(sc, func() *artifactWorld { return world })
	initCodeFiles(sc, func() *artifactWorld { return world })

	// The setting.
	step(sc, `^the user allowed the folder "Projects"$`, func() {
		world.settings.AllowedFolders = []string{world.projects}
	})
	step(sc, `^the artifacts folder is "Documents/Kleia", which does not exist yet$`, func() error {
		world.settings.ArtifactsFolder = world.artifacts
		return artifactAbsent(filepath.Dir(world.artifacts), filepath.Base(world.artifacts))
	})
	step(sc, `^the artifacts folder already holds "([^"]+)" with "([^"]*)"(?: and "([^"]+)" with "([^"]*)")?$`,
		func(name, content, otherName, otherContent string) error {
			if err := writeFile(filepath.Join(world.artifacts, name), content); err != nil {
				return err
			}
			if otherName == "" {
				return nil
			}
			return writeFile(filepath.Join(world.artifacts, otherName), otherContent)
		})
	step(sc, `^the conversation "([^"]+)" has read external content$`, func(id string) {
		world.conversation = ports.ConversationID(id)
		world.contaminated = true
	})
	step(sc, `^incognito is on$`, func(ctx context.Context) error { return world.mode.Activate(ctx) })

	// The model's call.
	step(sc, `^the model creates the page "([^"]+)" with `+artifactQuoted+`$`, func(ctx context.Context, name, double, single string) error {
		return world.createPage(ctx, name, artifactText(double, single))
	})
	step(sc, `^the model creates the page "([^"]+)" with "([^"]*)" in the folder "([^"]+)"$`, func(ctx context.Context, name, content, folder string) error {
		return world.create(ctx, map[string]any{"name": name, "content": content, "folder": world.folder(folder)})
	})
	step(sc, `^the model creates the page "([^"]+)" with "([^"]*)" in a folder outside the allowed folders$`, func(ctx context.Context, name, content string) error {
		return world.create(ctx, map[string]any{"name": name, "content": content, "folder": world.outside})
	})
	step(sc, `^the model created the page "([^"]+)" with "([^"]*)" in the conversation "([^"]+)"$`, func(ctx context.Context, name, content, id string) error {
		world.conversation = ports.ConversationID(id)
		if err := world.createPage(ctx, name, content); err != nil {
			return err
		}
		_, err := world.succeeded()
		return err
	})
	step(sc, `^the user deletes the conversation "([^"]+)" that wrote artifacts$`, func(ctx context.Context, id string) error {
		_, err := world.store.Delete(ctx, ports.ConversationID(id))
		return err
	})

	// The outcome of the call.
	step(sc, `^the page is created without asking the user$`, func() error {
		if _, err := world.succeeded(); err != nil {
			return err
		}
		if requests := world.approver.Requests(); len(requests) > 0 {
			return fmt.Errorf("the user was asked to confirm %s", requests[0].Tool)
		}
		return nil
	})
	step(sc, `^the artifacts folder holds "([^"]+)" with `+artifactQuoted+`$`, func(name, double, single string) error {
		return artifactHolds(world.artifacts, name, artifactText(double, single))
	})
	step(sc, `^the folder "Projects" holds "([^"]+)" with "([^"]*)"$`, func(name, content string) error {
		if _, err := world.succeeded(); err != nil {
			return err
		}
		return artifactHolds(world.projects, name, content)
	})
	step(sc, `^the artifacts folder does not hold "([^"]+)"$`, func(name string) error {
		return artifactAbsent(world.artifacts, name)
	})
	step(sc, `^the folder outside the allowed folders does not hold "([^"]+)"$`, func(name string) error {
		return artifactAbsent(world.outside, name)
	})
	step(sc, `^the model is told the path of "([^"]+)" in the artifacts folder$`, func(name string) error {
		finished, err := world.succeeded()
		if err != nil {
			return err
		}
		path := filepath.Join(world.artifacts, name)
		if !strings.Contains(finished.Result, path) {
			return fmt.Errorf("the model read %q, without %s", finished.Result, path)
		}
		return nil
	})
	step(sc, `^the journal keeps for "([^"]+)" the path of "([^"]+)", the kind "([^"]+)", the size (\d+) and the hash of "([^"]*)"$`,
		func(tool, name, kind string, size int, content string) error {
			if _, err := world.succeeded(); err != nil {
				return err
			}
			entries := world.journal.Entries()
			if len(entries) != 1 || entries[0].Tool != tool {
				return fmt.Errorf("journal %+v", entries)
			}
			facts := entries[0].Facts
			want := map[string]string{
				"path": filepath.Join(world.artifacts, name),
				"kind": kind,
				"size": strconv.Itoa(size),
				"hash": artifactHash(content),
			}
			for key, value := range want {
				if facts[key] != value {
					return fmt.Errorf("fact %s = %q, want %q (facts %v)", key, facts[key], value, facts)
				}
			}
			return nil
		})
	step(sc, `^the artifacts journal holds no "([^"]+)"$`, func(text string) error {
		encoded, err := json.Marshal(world.journal.Entries())
		if err != nil {
			return err
		}
		if strings.Contains(string(encoded), text) {
			return fmt.Errorf("the journal holds %q: %s", text, encoded)
		}
		return nil
	})
	step(sc, `^Kleia keeps a record of "([^"]+)" of kind "([^"]+)", from the conversation "([^"]+)", with the hash of "([^"]*)", (contaminated|not contaminated)$`,
		func(ctx context.Context, name, kind, conversation, content, contamination string) error {
			if _, err := world.succeeded(); err != nil {
				return err
			}
			path := filepath.Join(world.artifacts, name)
			record, err := world.store.ArtifactByPath(ctx, path)
			if err != nil {
				return err
			}
			if record.ID == "" || record.Path != path || string(record.Kind) != kind ||
				string(record.Conversation) != conversation || record.Hash != artifactHash(content) ||
				record.Contaminated != (contamination == "contaminated") {
				return fmt.Errorf("record %+v", record)
			}
			stored, err := world.store.Artifact(ctx, record.ID)
			if err != nil {
				return err
			}
			if stored.Path != path {
				return fmt.Errorf("the record %s reads the path %s", record.ID, stored.Path)
			}
			return nil
		})
	step(sc, `^Kleia keeps no record of "([^"]+)"$`, func(ctx context.Context, name string) error {
		record, err := world.store.ArtifactByPath(ctx, filepath.Join(world.artifacts, name))
		if err == nil {
			return fmt.Errorf("a record is kept: %+v", record)
		}
		if !errors.Is(err, ports.ErrArtifactNotFound) {
			return err
		}
		return nil
	})
	step(sc, `^the card of the call names "([^"]+)" of kind "([^"]+)" and size (\d+), with the id of its record$`,
		func(ctx context.Context, name, kind string, size int64) error {
			card, err := world.card()
			if err != nil {
				return err
			}
			path := filepath.Join(world.artifacts, name)
			record, err := world.store.ArtifactByPath(ctx, path)
			if err != nil {
				return err
			}
			if card.Name != name || card.Kind != kind || card.Size != size || card.Path != path || card.ID != record.ID {
				return fmt.Errorf("card %+v, record %s", card, record.ID)
			}
			return nil
		})
	step(sc, `^the card of the call names "([^"]+)" with no record id$`, func(name string) error {
		card, err := world.card()
		if err != nil {
			return err
		}
		if card.Name != name || card.Path != filepath.Join(world.artifacts, name) || card.ID != "" {
			return fmt.Errorf("card %+v", card)
		}
		return nil
	})
	step(sc, `^the call fails with the artifact error "([^"]+)"(?: naming "([^"]+)")?$`, func(code, reference string) error {
		finished, err := world.last()
		if err != nil {
			return err
		}
		if finished.Error == nil || string(finished.Error.Code) != code {
			return fmt.Errorf("status %s, error %s: %s", finished.Status, artifactErrorText(finished), finished.Result)
		}
		if reference != "" && finished.Error.Params["reference"] != reference {
			return fmt.Errorf("params %v, want the reference %q", finished.Error.Params, reference)
		}
		return nil
	})
	step(sc, `^the page is refused because "([^"]+)"$`, func(reason string) error {
		finished, err := world.last()
		if err != nil {
			return err
		}
		if finished.Status != command.StatusFailed || !strings.Contains(finished.Result, reason) {
			return fmt.Errorf("status %s, result %q, want the reason %q", finished.Status, finished.Result, reason)
		}
		return nil
	})

	// The viewer's asset route.
	step(sc, `^the viewer asks for "([^"]+)" through its view token$`, func(name string) error {
		service := wails.NewArtifactService(wails.ArtifactDeps{
			Settings:  func() ports.Settings { return world.settings },
			Protected: world.app.Protected(),
		})
		token, err := service.ViewToken(filepath.Join(world.artifacts, name))
		if err != nil {
			return err
		}
		request := httptest.NewRequest(http.MethodGet, wails.ArtifactViewRoute+token, nil)
		world.answer = httptest.NewRecorder()
		wails.ArtifactViewHandler(service).ServeHTTP(world.answer, request)
		return nil
	})
	step(sc, `^the page answers (\d+) with "([^"]*)" as "([^"]+)", never sniffed nor cached$`, func(status int, body, contentType string) error {
		header := world.answer.Header()
		if world.answer.Code != status || world.answer.Body.String() != body || header.Get("Content-Type") != contentType ||
			header.Get("X-Content-Type-Options") != "nosniff" || header.Get("Cache-Control") != "no-store" {
			return fmt.Errorf("answer %d %v %q", world.answer.Code, header, world.answer.Body.String())
		}
		return nil
	})
	step(sc, `^the page answers with exactly the Content-Security-Policy$`, func(policy *godog.DocString) error {
		if got := world.answer.Header().Values("Content-Security-Policy"); len(got) != 1 || got[0] != policy.Content {
			return fmt.Errorf("Content-Security-Policy %q, want %q", got, policy.Content)
		}
		return nil
	})
}
