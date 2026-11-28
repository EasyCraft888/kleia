package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/modules/notes"
	"github.com/easycraft/kleia/internal/modules/todo"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Steps of the notes, tasks and memory attached to a project (E30-7), on
// the projects' world: the real notes folder, task file and memories of
// kleia.db, their tools and knowledge.search wired through the seam
// (projects_items_seam_test.go) and wrapped by the real security core,
// called with the invocation of the scenario's conversation; the real
// resolver of the projects' world tells each call its project. The index
// is the real SQLite knowledge index on the fake embedder, filled by the
// real indexer with the notes and memory feeds.

func init() { registerProjectSteps(initProjectItems) }

// itemsWorld is the state of the steps, beside the projects' world.
type itemsWorld struct {
	kit      itemsKit
	tools    map[string]*command.Command
	ids      map[string]string // item text → id
	kinds    map[string]string // item text → kind
	index    *sqlite.Knowledge
	ix       *knowledge.Indexer
	broken   bool             // the project lookup fails
	calls    []command.Result // the tool results of the conversation
	last     command.Result
	lastErr  error
	passages []knowledge.Result
}

var itemsW *itemsWorld

// lookupOf is the project lookup the tools get: the resolver, unless the
// scenario broke it.
type itemsLookup struct{ resolver ports.ConversationProjects }

func (l itemsLookup) ProjectOf(ctx context.Context, id ports.ConversationID) (ports.Project, bool, error) {
	if itemsW != nil && itemsW.broken {
		return ports.Project{}, false, errors.New("the projects cannot be read")
	}
	return l.resolver.ProjectOf(ctx, id) //nolint:wrapcheck // test double
}

const itemsDims = 64

// items returns the steps' world, built on first use.
func items(ctx context.Context) (*projectsWorld, *itemsWorld, error) {
	w, err := projects()
	if err != nil {
		return nil, nil, err
	}
	if itemsW != nil {
		return w, itemsW, nil
	}
	now := func() time.Time { return projectsAt }
	lookup := itemsLookup{resolver: w.resolver}
	x := &itemsWorld{
		kit:   newItemsKit(filepath.Join(w.dir, "notes"), filepath.Join(w.dir, "tasks.md"), w.db, w.db, lookup, now),
		tools: map[string]*command.Command{}, ids: map[string]string{}, kinds: map[string]string{},
	}
	if x.index, err = sqlite.OpenKnowledge(ctx, filepath.Join(w.dir, "knowledge.db"), nil); err != nil {
		return nil, nil, err
	}
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: itemsDims})
	if _, err := x.index.SetModel(ctx, emb.Model()); err != nil {
		return nil, nil, err
	}
	settings := ports.KnowledgeSettings{
		DefaultScope: "items",
		Scopes: []ports.KnowledgeScope{{ID: "items", Name: "Items", Sources: []ports.KnowledgeScopeSource{
			{Kind: ports.KnowledgeNote}, {Kind: ports.KnowledgeMemory},
		}}},
	}
	x.ix = knowledge.New(knowledge.Deps{
		Index:    x.index,
		Embedder: func() (ports.Embedder, error) { return emb, nil },
		Scopes:   func() []ports.KnowledgeScope { return settings.Scopes },
		Sources:  func() []scope.FileSource { return nil },
		Content:  []ports.KnowledgeFeed{knowledge.Notes(x.kit.notes), knowledge.Memory(x.kit.memories)},
	})
	// The tools and the panels write through the index's keepers; no
	// pass runs but the ones a step asks for.
	x.kit = indexedItems(x.kit, x.ix, x.index)
	rules, err := policy.WithDefaults(nil, slices.Concat(notes.Defaults(), todo.Defaults(), knowledge.Defaults(), []ports.PermissionRule{{Pattern: "memory.*", Level: ports.LevelAuto}})...)
	if err != nil {
		return nil, nil, err
	}
	core, err := command.NewCore(command.Deps{
		Policy: rules, Approver: &commandtest.Approver{Log: &commandtest.Log{}}, Journal: &commandtest.Journal{Log: &commandtest.Log{}},
		Timeout: agentToolTimeout,
	})
	if err != nil {
		return nil, nil, err
	}
	handlers := itemsTools(x.kit, lookup, now)
	handlers = append(handlers, itemsSearch(knowledge.SearchDeps{
		Index: x.index, Embedder: func() (ports.Embedder, error) { return emb, nil },
		Scope: func(context.Context) (ports.KnowledgeScope, error) { return scope.Active(settings), nil },
	}, lookup))
	for _, h := range handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			return nil, nil, err
		}
		x.tools[cmd.Name()] = cmd
	}
	itemsW = x
	return w, x, nil
}

func withItems(ctx context.Context, fn func(*projectsWorld, *itemsWorld) error) error {
	w, x, err := items(ctx)
	if err != nil {
		return err
	}
	return fn(w, x)
}

// call runs a tool in the scenario's conversation.
func (x *itemsWorld) call(ctx context.Context, w *projectsWorld, tool string, args any) error {
	cmd, ok := x.tools[tool]
	if !ok {
		return fmt.Errorf("no tool %s", tool)
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	if s, ok := args.(string); ok {
		raw = json.RawMessage(s)
	}
	x.last, x.lastErr = cmd.Execute(ctx, command.Invocation{Conversation: w.conv}, raw)
	x.calls = append(x.calls, x.last)
	return nil
}

// id returns the id of the item of that text.
func (x *itemsWorld) id(text string) (string, error) {
	id, ok := x.ids[text]
	if !ok {
		return "", fmt.Errorf("no item %q", text)
	}
	return id, nil
}

// learn finds the id of an item the model created, by its text.
func (x *itemsWorld) learn(ctx context.Context, kind, text string) (string, error) {
	if id, ok := x.ids[text]; ok {
		return id, nil
	}
	id, err := findItem(ctx, x.kit, kind, text)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", fmt.Errorf("no %s %q was kept", kind, text)
	}
	x.ids[text], x.kinds[text] = id, kind
	return id, nil
}

// refOf names the item a passage comes from.
func (x *itemsWorld) refOf(r knowledge.Result) string {
	for text, id := range x.ids {
		if id == r.Source && x.kinds[text] == r.Kind {
			return text
		}
	}
	return r.Kind + ":" + r.Source
}

func initProjectItems(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		itemsW = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if itemsW != nil && itemsW.index != nil {
			_ = itemsW.index.Close()
		}
		itemsW = nil
		return ctx, nil
	})
	initProjectItemsGiven(sc)
	initProjectItemsWhen(sc)
	initProjectItemsThen(sc)
}

func initProjectItemsGiven(sc *godog.ScenarioContext) {
	step(sc, `^the items of the projects are:$`, func(ctx context.Context, t *godog.Table) error {
		return withItems(ctx, func(w *projectsWorld, x *itemsWorld) error {
			for _, row := range t.Rows[1:] {
				kind, text, name := row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value
				project, err := w.projectOf(name)
				if err != nil {
					return err
				}
				id, err := seedItem(ctx, x.kit, kind, text, ports.ProjectID(project))
				if err != nil {
					return fmt.Errorf("%s %q: %w", kind, text, err)
				}
				x.ids[text], x.kinds[text] = id, kind
			}
			return nil
		})
	})
	step(sc, `^the project of a conversation can no longer be looked up$`, func(ctx context.Context) error {
		return withItems(ctx, func(_ *projectsWorld, x *itemsWorld) error { x.broken = true; return nil })
	})
	step(sc, `^the notes and the memories of the projects are indexed$`, func(ctx context.Context) error {
		return withItems(ctx, func(_ *projectsWorld, x *itemsWorld) error { return x.ix.Run(ctx) })
	})
	step(sc, `^the user moves the note "([^"]+)" to the project "([^"]+)"$`, func(ctx context.Context, text, name string) error {
		return withItems(ctx, func(w *projectsWorld, x *itemsWorld) error {
			id, err := x.id(text)
			if err != nil {
				return err
			}
			project, err := w.projectID(name)
			if err != nil {
				return err
			}
			return moveNote(ctx, x.kit, id, ports.ProjectID(project))
		})
	})
}

func initProjectItemsWhen(sc *godog.ScenarioContext) {
	step(sc, `^the model creates the (note|task|memory) "([^"]+)" in that conversation$`, func(ctx context.Context, kind, text string) error {
		return withItems(ctx, func(w *projectsWorld, x *itemsWorld) error {
			tool, args := map[string]string{"note": notes.CreateName, "task": todo.AddName, "memory": memory.SaveName}[kind], map[string]any{}
			switch kind {
			case "note":
				args["title"], args["content"] = text, "Written in the conversation."
			case "task":
				args["title"] = text
			default:
				args["text"] = text
			}
			if err := x.call(ctx, w, tool, args); err != nil {
				return err
			}
			if x.last.Status != command.StatusSuccess {
				return fmt.Errorf("%s: %s %s (%w)", tool, x.last.Status, x.last.Note, x.lastErr)
			}
			_, err := x.learn(ctx, kind, text)
			return err
		})
	})
	step(sc, `^the model calls "([^"]+)" with (\{.*\}) in that conversation$`, func(ctx context.Context, tool, args string) error {
		return withItems(ctx, func(w *projectsWorld, x *itemsWorld) error { return x.call(ctx, w, tool, args) })
	})
	step(sc, `^the model calls "([^"]+)" on the (note|task) "([^"]+)" in that conversation$`, func(ctx context.Context, tool, _, text string) error {
		return withItems(ctx, func(w *projectsWorld, x *itemsWorld) error {
			id, err := x.id(text)
			if err != nil {
				return err
			}
			args := map[string]any{"id": id}
			switch tool {
			case notes.UpdateName:
				args["append"] = "Changed by the model."
			case todo.UpdateName:
				args["title"] = "Changed by the model"
			}
			return x.call(ctx, w, tool, args)
		})
	})
	step(sc, `^the model searches the knowledge for "([^"]+)" in that conversation$`, func(ctx context.Context, query string) error {
		return withItems(ctx, func(w *projectsWorld, x *itemsWorld) error {
			if err := x.call(ctx, w, knowledge.SearchName, map[string]any{"query": query, "limit": 20}); err != nil {
				return err
			}
			if x.last.Status != command.StatusSuccess {
				return fmt.Errorf("knowledge.search: %s %s (%w)", x.last.Status, x.last.Note, x.lastErr)
			}
			var data knowledge.Results
			if err := json.Unmarshal(x.last.Output.Data, &data); err != nil {
				return fmt.Errorf("knowledge.search data %s: %w", x.last.Output.Data, err)
			}
			x.passages = data.Results
			return nil
		})
	})
}

func initProjectItemsThen(sc *godog.ScenarioContext) {
	step(sc, `^the (note|task|memory) "([^"]+)" is attached to (no project|the project "([^"]+)")$`, func(ctx context.Context, kind, text, _, name string) error {
		return withItems(ctx, func(w *projectsWorld, x *itemsWorld) error {
			want, err := w.projectOf(name)
			if err != nil {
				return err
			}
			id, err := x.learn(ctx, kind, text)
			if err != nil {
				return err
			}
			got, err := itemProject(ctx, x.kit, kind, id)
			if err != nil {
				return err
			}
			if string(got) != want {
				return fmt.Errorf("the %s %q is attached to %q, want %q", kind, text, got, want)
			}
			return nil
		})
	})
	step(sc, `^no tool result of the conversation tells the project "([^"]+)"$`, func(ctx context.Context, name string) error {
		return withItems(ctx, func(w *projectsWorld, x *itemsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			for _, r := range x.calls {
				for _, shown := range []string{r.Text(), string(r.Output.Data)} {
					if strings.Contains(shown, id) || strings.Contains(shown, name) {
						return fmt.Errorf("a tool result tells the project: %s", shown)
					}
				}
			}
			if len(x.calls) == 0 {
				return errors.New("no tool was called")
			}
			return nil
		})
	})
	step(sc, `^the tool result shows "([^"]+)"$`, func(ctx context.Context, text string) error {
		return withItems(ctx, func(_ *projectsWorld, x *itemsWorld) error {
			if x.last.Status != command.StatusSuccess || !strings.Contains(x.last.Output.Text, text) {
				return fmt.Errorf("the result does not show %q: %s", text, x.last.Text())
			}
			return nil
		})
	})
	step(sc, `^the tool result shows neither "([^"]+)" nor "([^"]+)"$`, func(ctx context.Context, a, b string) error {
		return withItems(ctx, func(_ *projectsWorld, x *itemsWorld) error {
			for _, text := range []string{a, b} {
				if strings.Contains(x.last.Text(), text) {
					return fmt.Errorf("the result shows %q: %s", text, x.last.Text())
				}
			}
			return nil
		})
	})
	step(sc, `^the call fails because no (note|task) has the id$`, func(ctx context.Context, kind string) error {
		return withItems(ctx, func(_ *projectsWorld, x *itemsWorld) error {
			if x.last.Status == command.StatusSuccess || !strings.Contains(x.last.Text(), "no "+kind+" has the id") {
				return fmt.Errorf("the call did not fail as not found: %s", x.last.Text())
			}
			return nil
		})
	})
	step(sc, `^the (note|task) "([^"]+)" is unchanged$`, func(ctx context.Context, kind, text string) error {
		return withItems(ctx, func(_ *projectsWorld, x *itemsWorld) error {
			id, err := x.id(text)
			if err != nil {
				return err
			}
			if kind == "note" {
				n, err := x.kit.notes.Get(ctx, id)
				if err != nil {
					return err
				}
				if n.Title != text || n.Body != text {
					return fmt.Errorf("the note changed: %+v", n)
				}
				return nil
			}
			t, err := taskOf(x.kit, id)
			if err != nil {
				return err
			}
			if t.Title != text || t.Done {
				return fmt.Errorf("the task %s changed: %+v", id, t)
			}
			return nil
		})
	})
	step(sc, `^the call is refused with the code "([^"]+)"$`, func(ctx context.Context, code string) error {
		return withItems(ctx, func(_ *projectsWorld, x *itemsWorld) error {
			if x.last.Status == command.StatusSuccess || x.last.Error == nil || string(x.last.Error.Code) != code {
				return fmt.Errorf("the call was not refused with %s: %s", code, x.last.Text())
			}
			return nil
		})
	})
	step(sc, `^the passages found are of the items (.+?)(?: only)?$`, func(ctx context.Context, list string) error {
		return withItems(ctx, func(_ *projectsWorld, x *itemsWorld) error {
			var want []string
			for _, m := range quoted.FindAllStringSubmatch(list, -1) {
				want = append(want, m[1])
			}
			var got []string
			for _, r := range x.passages {
				if ref := x.refOf(r); !slices.Contains(got, ref) {
					got = append(got, ref)
				}
			}
			slices.Sort(want)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				return fmt.Errorf("passages of %q, want %q", got, want)
			}
			return nil
		})
	})
}
