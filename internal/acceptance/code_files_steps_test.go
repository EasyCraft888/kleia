package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/modules/coderun"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/codetest"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of the files in and out of the code tool (F11-4, ADR 0087, "The
// tool: code.run"), in the world of the web page artifact: a scripted model
// calls code.run, files.create, artifact.create and artifact.update through
// one real security core, file system and store; the engine is the codetest
// double, which writes under /out what the scenario says. What F11-4 adds is
// reached through code_files_seam_test.go only.

// codeFilesMiB is a mebibyte, for the files over a cap.
const codeFilesMiB = 1 << 20

// codeFiles is the state of a scenario of code-files.feature.
type codeFiles struct {
	engine *codetest.Engine
	staged ports.StagedFiles
	// written are the files the code writes under /out, by name.
	written map[string][]byte
	// handles are the handles the model was told, by output name, the last
	// run's last.
	handles map[string]string
	// conversations are the conversations after the model's calls, by id.
	conversations map[ports.ConversationID]ports.Conversation
}

// codeRunBlock is what the code-run block reads of a run's structured
// result (coderun.View, F11-5): the files it read and produced.
type codeRunBlock struct {
	Inputs  []string           `json:"inputs"`
	Outputs []codeRunBlockFile `json:"outputs"`
}

// codeRunBlockFile is a produced file as the block shows it.
type codeRunBlockFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// readCodeRunBlock decodes the structured result of the last successful run.
func readCodeRunBlock(world *artifactWorld) (codeRunBlock, error) {
	var block codeRunBlock
	finished, err := world.succeeded()
	if err != nil {
		return block, err
	}
	if err := json.Unmarshal(finished.Data, &block); err != nil {
		return block, fmt.Errorf("the block of the run reads %s: %w", finished.Data, err)
	}
	return block, nil
}

// call has the model call one tool once in the world's conversation, then
// answer, with code.run, the files tools and the artifact tools behind one
// core sharing the staged outputs.
func (code *codeFiles) call(ctx context.Context, world *artifactWorld, tool string, args map[string]any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	world.tool = tool
	world.llm = llmtest.New(llmtest.Calls("", llmtest.Call("f1", tool, string(raw))), llmtest.Text("Done."))
	rules, err := policy.WithDefaults(nil, slices.Concat(coderun.Defaults(), files.Defaults(), artifact.Defaults())...)
	if err != nil {
		return err
	}
	core, err := command.NewCore(command.Deps{
		Policy: rules.WithGrants(world.defaultGrants), Approver: world.approver, Journal: world.journal,
		Permissions: world.permissions, Grants: world.grants,
	})
	if err != nil {
		return err
	}
	filesDeps := files.Deps{
		Settings:   func() ports.Settings { return world.settings },
		Protected:  world.app.Protected(),
		Downloaded: files.DownloadDetector(filepath.Join(world.projects, "Downloads")),
	}
	withArtifactOrigins(&filesDeps, world.store)
	artifactDeps := world.deps()
	withStagedFiles(&filesDeps, &artifactDeps, code.staged)
	handlers := []command.Handler{newCodeRunWithFiles(code.engine, filesDeps, code.staged)}
	handlers = append(handlers, files.Handlers(filesDeps)...)
	handlers = append(handlers, artifact.Handlers(artifactDeps)...)
	tools := registry.New()
	for _, handler := range handlers {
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
	conversation := ports.Conversation{ID: world.conversation, Contaminated: world.contaminated}
	if err := world.store.Save(ctx, conversation); err != nil {
		return err
	}
	if err := assistant.Send(ctx, &conversation, "Work on my files."); err != nil {
		return err
	}
	code.conversations[conversation.ID] = conversation
	world.contaminated = conversation.Contaminated
	return nil
}

// run has the model run the code on the inputs, asking for the outputs.
func (code *codeFiles) run(ctx context.Context, world *artifactWorld, source, input, output string) error {
	args := map[string]any{"code": source}
	if input != "" {
		args["inputs"] = []string{filepath.Join(world.root, input)}
	}
	if output != "" {
		args["outputs"] = []string{output}
	}
	if err := code.call(ctx, world, coderun.Name, args); err != nil {
		return err
	}
	finished, err := world.last()
	if err != nil {
		return err
	}
	// A failed run is the Then steps' to check.
	if finished.Status != command.StatusSuccess || output == "" {
		return nil
	}
	handle := regexp.MustCompile(`run:[A-Za-z0-9_-]+/` + regexp.QuoteMeta(output)).FindString(finished.Result)
	if handle != "" {
		code.handles[output] = handle
	}
	return nil
}

// ran is a run that must have succeeded and staged its output.
func (code *codeFiles) ran(ctx context.Context, world *artifactWorld, source, input, output string) error {
	if err := code.run(ctx, world, source, input, output); err != nil {
		return err
	}
	if _, err := world.succeeded(); err != nil {
		return err
	}
	if _, err := code.handle(output); err != nil {
		return err
	}
	return nil
}

func (code *codeFiles) handle(output string) (string, error) {
	handle, ok := code.handles[output]
	if !ok {
		return "", fmt.Errorf("the model was told no handle of %s", output)
	}
	return handle, nil
}

// createArtifact has the model write the staged output as a new artifact.
func (code *codeFiles) createArtifact(ctx context.Context, world *artifactWorld, name, output string) error {
	handle, err := code.handle(output)
	if err != nil {
		return err
	}
	return code.call(ctx, world, artifact.CreateName, map[string]any{"name": name, "from": handle})
}

func initCodeFiles(sc *godog.ScenarioContext, current func() *artifactWorld) {
	var code *codeFiles
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		code = &codeFiles{
			engine:        &codetest.Engine{},
			staged:        newStagedFiles(),
			written:       map[string][]byte{},
			handles:       map[string]string{},
			conversations: map[ports.ConversationID]ports.Conversation{},
		}
		code.engine.Answer = func(run ports.CodeRun) (ports.CodeResult, error) {
			return codeResultWriting(run, code.written), nil
		}
		return ctx, nil
	})
	initSpreadsheet(sc, current, func() *codeFiles { return code })
	initDocumentArtifact(sc, current, func() *codeFiles { return code })
	initPresentation(sc, current, func() *codeFiles { return code })
	initPresentationTemplate(sc, current, func() *codeFiles { return code })
	initStagedBudget(sc, current, func() *codeFiles { return code })

	// The user's files.
	step(sc, `^the user keeps "([^"]+)" with "([^"]*)" in the folder "Projects"$`, func(name, content string) error {
		return writeFile(filepath.Join(current().projects, name), content)
	})
	step(sc, `^the user keeps the downloaded file "(Downloads/[^"]+)" with "([^"]*)" in the folder "Projects"$`, func(name, content string) error {
		return writeFile(filepath.Join(current().projects, name), content)
	})
	step(sc, `^the user keeps "([^"]+)" of (\d+) MiB in the folder "Projects"$`, func(name string, mib int) error {
		return os.WriteFile(filepath.Join(current().projects, name), bytes.Repeat([]byte("a"), mib*codeFilesMiB), 0o600)
	})
	step(sc, `^the user keeps "([^"]+)" with "([^"]*)" outside the allowed folders$`, func(name, content string) error {
		return writeFile(filepath.Join(current().outside, name), content)
	})
	step(sc, `^the model works next in the clean conversation "([^"]+)"$`, func(id string) {
		world := current()
		world.conversation, world.contaminated = ports.ConversationID(id), false
	})

	// What the code writes.
	step(sc, `^the code writes "([^"]+)" with "([^"]*)" under /out$`, func(name, content string) {
		code.written[name] = []byte(content)
	})
	step(sc, `^the code writes "([^"]+)" of (\d+) MiB under /out$`, func(name string, mib int) {
		code.written[name] = bytes.Repeat([]byte("b"), mib*codeFilesMiB)
	})

	// The runs.
	step(sc, `^the model runs the code "([^"]+)" on "([^"]+)" with the output "([^"]+)"$`, func(ctx context.Context, source, input, output string) error {
		return code.run(ctx, current(), source, input, output)
	})
	step(sc, `^the model runs the code "([^"]+)" on "([^"]+)"$`, func(ctx context.Context, source, input string) error {
		return code.run(ctx, current(), source, input, "")
	})
	step(sc, `^the model runs the code "([^"]+)" with the output "([^"]+)"$`, func(ctx context.Context, source, output string) error {
		return code.run(ctx, current(), source, "", output)
	})
	step(sc, `^the model ran the code "([^"]+)" on "([^"]+)" with the output "([^"]+)"$`, func(ctx context.Context, source, input, output string) error {
		return code.ran(ctx, current(), source, input, output)
	})
	step(sc, `^the model ran the code "([^"]+)" with the output "([^"]+)"$`, func(ctx context.Context, source, output string) error {
		return code.ran(ctx, current(), source, "", output)
	})

	// The writes from a handle.
	step(sc, `^the model creates the file "([^"]+)" from the output "([^"]+)"$`, func(ctx context.Context, path, output string) error {
		handle, err := code.handle(output)
		if err != nil {
			return err
		}
		world := current()
		return code.call(ctx, world, files.CreateName, map[string]any{"path": filepath.Join(world.root, path), "from": handle})
	})
	step(sc, `^the model creates the file "([^"]+)" from the handle "([^"]+)"$`, func(ctx context.Context, path, handle string) error {
		world := current()
		return code.call(ctx, world, files.CreateName, map[string]any{"path": filepath.Join(world.root, path), "from": handle})
	})
	step(sc, `^the model creates the artifact "([^"]+)" from the output "([^"]+)"$`, func(ctx context.Context, name, output string) error {
		return code.createArtifact(ctx, current(), name, output)
	})
	step(sc, `^the model created the artifact "([^"]+)" from the output "([^"]+)"$`, func(ctx context.Context, name, output string) error {
		world := current()
		if err := code.createArtifact(ctx, world, name, output); err != nil {
			return err
		}
		_, err := world.succeeded()
		return err
	})
	step(sc, `^the model replaces the artifact "([^"]+)" with the output "([^"]+)"$`, func(ctx context.Context, name, output string) error {
		handle, err := code.handle(output)
		if err != nil {
			return err
		}
		world := current()
		record, err := world.recordOf(ctx, name)
		if err != nil {
			return fmt.Errorf("the record of %s: %w", name, err)
		}
		return code.call(ctx, world, artifactUpdateTool, map[string]any{"artifact": record.ID, "from": handle})
	})

	// The outcome.
	step(sc, `^the code was given "([^"]+)" under /in with "([^"]*)"$`, func(name, content string) error {
		runs := code.engine.Runs()
		if len(runs) != 1 {
			return fmt.Errorf("the code engine was given %d runs", len(runs))
		}
		inputs := codeInputs(runs[0])
		data, ok := inputs[name]
		if !ok || string(data) != content {
			return fmt.Errorf("the code was given %d files under /in, %s reading %q, want %q", len(inputs), name, data, content)
		}
		return nil
	})
	step(sc, `^the code engine was given no run$`, func() error {
		if runs := code.engine.Runs(); len(runs) > 0 {
			return fmt.Errorf("the code engine was given %d runs", len(runs))
		}
		return nil
	})
	step(sc, `^the model is told the handle of "([^"]+)" and its size of (\d+) bytes$`, func(output string, size int) error {
		finished, err := current().succeeded()
		if err != nil {
			return err
		}
		handle, err := code.handle(output)
		if err != nil {
			return fmt.Errorf("%w: the model read %q", err, finished.Result)
		}
		if !strings.Contains(finished.Result, strconv.Itoa(size)) {
			return fmt.Errorf("the model read %q, with the handle %s but without the size %d", finished.Result, handle, size)
		}
		return nil
	})
	step(sc, `^the journal of the run keeps the input "([^"]+)" and the output "([^"]+)" of (\d+) bytes$`, func(input, output string, size int) error {
		world := current()
		var facts []string
		for _, entry := range world.journal.Entries() {
			if entry.Tool != coderun.Name {
				continue
			}
			for key, value := range entry.Facts {
				facts = append(facts, key+"="+value)
			}
		}
		joined := strings.Join(facts, "\n")
		for _, want := range []string{filepath.Join(world.root, input), output, strconv.Itoa(size)} {
			if !strings.Contains(joined, want) {
				return fmt.Errorf("the journal of the run keeps %q, without %q", facts, want)
			}
		}
		return nil
	})
	step(sc, `^the block of the run lists the input "([^"]+)"$`, func(input string) error {
		world := current()
		block, err := readCodeRunBlock(world)
		if err != nil {
			return err
		}
		if want := filepath.Join(world.root, input); !slices.Equal(block.Inputs, []string{want}) {
			return fmt.Errorf("the block of the run lists the inputs %q, want [%q]", block.Inputs, want)
		}
		return nil
	})
	step(sc, `^the block of the run lists the output "([^"]+)" of (\d+) bytes$`, func(output string, size int64) error {
		block, err := readCodeRunBlock(current())
		if err != nil {
			return err
		}
		want := []codeRunBlockFile{{Name: output, Size: size}}
		if !slices.Equal(block.Outputs, want) {
			return fmt.Errorf("the block of the run lists the outputs %+v, want %+v", block.Outputs, want)
		}
		return nil
	})
	step(sc, `^the block of the run holds no "([^"]+)", no "([^"]+)" and no handle$`, func(input, output string) error {
		finished, err := current().succeeded()
		if err != nil {
			return err
		}
		for _, unwanted := range []string{input, output, "run:"} {
			if strings.Contains(string(finished.Data), unwanted) {
				return fmt.Errorf("the block of the run holds %q: %s", unwanted, finished.Data)
			}
		}
		return nil
	})
	step(sc, `^the run is refused because "([^"]+)"$`, func(reason string) error {
		finished, err := current().last()
		if err != nil {
			return err
		}
		if finished.Status != command.StatusFailed || !strings.Contains(finished.Result, reason) {
			return fmt.Errorf("status %s, result %q, want the reason %q", finished.Status, finished.Result, reason)
		}
		return nil
	})
	step(sc, `^the model's call fails with the code "([^"]+)"$`, func(errorCode string) error {
		finished, err := current().last()
		if err != nil {
			return err
		}
		if finished.Error == nil || string(finished.Error.Code) != errorCode {
			return fmt.Errorf("status %s, error %s: %s", finished.Status, artifactErrorText(finished), finished.Result)
		}
		return nil
	})
	step(sc, `^the conversation "([^"]+)" is treated as having read external content after the run$`, func(id string) error {
		if _, err := current().succeeded(); err != nil {
			return err
		}
		conversation, ok := code.conversations[ports.ConversationID(id)]
		if !ok {
			return fmt.Errorf("the model made no call in the conversation %s", id)
		}
		if !conversation.Contaminated {
			return fmt.Errorf("the conversation %s is not marked as having read external content", id)
		}
		return nil
	})
	step(sc, `^the folder "Projects" does not hold "([^"]+)"$`, func(name string) error {
		return artifactAbsent(current().projects, name)
	})
}
