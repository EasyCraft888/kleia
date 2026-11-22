package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// filesView is what the interface received in the scenarios of the files
// view (E8-3): the reopened conversation, the preview and its error.
type filesView struct {
	reopened   wails.ChatState
	preview    wails.FilePreview
	previewErr error
}

// roundTrip serializes a value as it crosses the Wails boundary and reads it
// back, as the interface does.
func roundTrip[T any](v any) (T, error) {
	var out T
	b, err := json.Marshal(v)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(b, &out)
	return out, err
}

// initFilesView holds the steps of the files view (E8-3); the world is the
// one of initFiles.
func initFilesView(sc *godog.ScenarioContext, world func() *filesWorld) {
	var view *filesView
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		view = &filesView{}
		return ctx, nil
	})

	sc.Step(`^the model has read "([^"]+)"$`, func(path string) error {
		return world().call(files.ReadName, map[string]any{"path": path})
	})
	sc.Step(`^"Documents" contains the binary file "([^"]+)"$`, func(rel string) error {
		return writeFile(filepath.Join(world().docs, rel), "\x89PNG\x00\x01")
	})

	sc.Step(`^the tool block of "([^"]+)" receives the match "([^"]+)" at line (\d+) with "([^"]+)"$`,
		func(name, rel string, line int, snippet string) error {
			w := world()
			f, err := w.finishedCall(name)
			if err != nil {
				return err
			}
			ev, err := roundTrip[wails.AgentEvent](wails.NewAgentEvent(w.conv.ID, f))
			if err != nil {
				return err
			}
			if ev.ToolCall == nil {
				return errors.New("no tool call in the event")
			}
			var matches []files.Match
			if err := json.Unmarshal(ev.ToolCall.Data, &matches); err != nil {
				return fmt.Errorf("data %s: %w", ev.ToolCall.Data, err)
			}
			want := filepath.Join(w.docs, rel)
			for _, m := range matches {
				if m.Path == want && m.Name == filepath.Base(rel) && m.Line == line && m.Snippet == snippet {
					return nil
				}
			}
			return fmt.Errorf("no match %s:%d %q in %s", want, line, snippet, ev.ToolCall.Data)
		})

	sc.Step(`^the user opens the conversation again$`, func() error {
		w := world()
		ctx := context.Background()
		store, err := sqlite.Open(ctx, ":memory:")
		if err != nil {
			return err
		}
		defer func() { _ = store.Close() }()
		now := time.Now()
		w.conv.CreatedAt, w.conv.UpdatedAt = now, now
		if err := store.Save(ctx, w.conv); err != nil {
			return err
		}
		m, err := session.New(session.Deps{Store: store, Models: fixedModels{llm: llmtest.New()}})
		if err != nil {
			return err
		}
		opened, err := wails.NewChatService(m, store, nil, nil, nil).Open(ctx, string(w.conv.ID))
		if err != nil {
			return err
		}
		view.reopened, err = roundTrip[wails.ChatState](opened)
		return err
	})
	sc.Step(`^the reopened tool block of "([^"]+)" carries the content "([^"]*)"$`, func(name, want string) error {
		for _, msg := range view.reopened.Messages {
			for _, call := range msg.ToolCalls {
				if call.Name != name {
					continue
				}
				var res files.ReadResult
				if err := json.Unmarshal(call.Data, &res); err != nil {
					return fmt.Errorf("data %s: %w", call.Data, err)
				}
				if res.Content != want {
					return fmt.Errorf("content %q, want %q", res.Content, want)
				}
				return nil
			}
		}
		return fmt.Errorf("no tool block %s in %+v", name, view.reopened.Messages)
	})

	sc.Step(`^the user previews "([^"]+)"$`, func(path string) {
		w := world()
		path = strings.ReplaceAll(path, "{outside}", w.outside)
		// A refusal is kept for its own step.
		view.preview, view.previewErr = wails.NewFilesService(w.deps()).Preview(path)
	})
	sc.Step(`^the preview shows "([^"]*)"$`, func(want string) error {
		if view.previewErr != nil || view.preview.Content != want || view.preview.Truncated {
			return fmt.Errorf("preview %+v (%w), want %q", view.preview, view.previewErr, want)
		}
		return nil
	})
	sc.Step(`^the preview is marked as downloaded$`, func() error {
		if !view.preview.Downloaded {
			return fmt.Errorf("preview %+v", view.preview)
		}
		return nil
	})
	sc.Step(`^the model is not called$`, func() error {
		if llm := world().llm; llm != nil && len(llm.Requests()) > 0 {
			return fmt.Errorf("the model was called %d times", len(llm.Requests()))
		}
		return nil
	})
	sc.Step(`^the preview is refused with the error code "([^"]+)"$`, func(code string) error {
		if view.previewErr == nil {
			return fmt.Errorf("the preview was not refused: %+v", view.preview)
		}
		var sent wails.ErrorPayload
		if err := json.Unmarshal(wails.MarshalError(view.previewErr), &sent); err != nil {
			return err
		}
		if string(sent.Code) != code {
			return fmt.Errorf("code %q, want %q", sent.Code, code)
		}
		return nil
	})

	sc.Step(`^the interface asks to confirm with the files view listing ("[^"]+"(?: and "[^"]+")*)$`, func(list string) error {
		w := world()
		reqs := w.approver.Requests()
		if len(reqs) != 1 {
			return fmt.Errorf("%d validations asked, want 1", len(reqs))
		}
		ev, err := roundTrip[wails.AgentEvent](wails.NewAgentEvent(w.conv.ID, agent.ApprovalRequested{Request: reqs[0]}))
		if err != nil {
			return err
		}
		a := ev.Approval
		if a == nil || a.Tool != files.DeleteName || a.View != string(files.DeleteView) {
			return fmt.Errorf("approval %+v", a)
		}
		var args struct {
			Paths []string `json:"paths"`
		}
		if err := json.Unmarshal(a.Args, &args); err != nil {
			return err
		}
		if want := quotedList(list); strings.Join(args.Paths, "|") != strings.Join(want, "|") {
			return fmt.Errorf("the interface lists %v, want %v", args.Paths, want)
		}
		return nil
	})
}
