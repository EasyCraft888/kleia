package memory_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
)

// store is a scripted memory store that keeps what it is asked.
type store struct {
	saved   []ports.Memory
	found   []ports.Memory
	queries []string
	limits  []int
	err     error
	block   bool // wait for the context instead of answering
}

func (s *store) SaveMemory(ctx context.Context, m ports.Memory) (ports.MemoryID, error) {
	if s.block {
		<-ctx.Done()
		return "", ctx.Err()
	}
	s.saved = append(s.saved, m)
	return "1", s.err
}

func (s *store) SearchMemories(_ context.Context, query string, limit int, _ ports.ProjectFilter) ([]ports.Memory, error) {
	s.queries, s.limits = append(s.queries, query), append(s.limits, limit)
	return s.found, s.err
}

func (s *store) ListMemories(context.Context, ports.ProjectFilter) ([]ports.Memory, error) {
	return nil, nil
}

func (s *store) DeleteMemory(context.Context, ports.MemoryID) error { return nil }

func (s *store) MoveMemory(context.Context, ports.MemoryID, ports.ProjectID) error { return nil }

var clock = time.Date(2026, 11, 21, 9, 30, 0, 0, time.UTC)

// execute runs a memory tool through the security core, set to auto.
func execute(t *testing.T, s *store, name, args string, timeout time.Duration) command.Result {
	t.Helper()
	return executeIn(t, s, incognitotest.New(), name, args, timeout)
}

// executeIn runs a memory tool with this incognito mode.
func executeIn(t *testing.T, s *store, incognito ports.Incognito, name, args string, timeout time.Duration) command.Result {
	t.Helper()
	return executeWith(t, s, incognito, nil, name, args, timeout)
}

// executeWith runs a memory tool in the conversation "c" of these
// conversations.
func executeWith(t *testing.T, s *store, incognito ports.Incognito, convs memory.Conversations, name, args string, timeout time.Duration) command.Result {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{Timeout: timeout}, "memory.*", "auto")
	for _, h := range memory.New(s, func() time.Time { return clock }, incognito, convs, nil) {
		if h.Spec().Name != name {
			continue
		}
		res, err := env.Wrap(t, h).Execute(context.Background(), command.Invocation{Conversation: "c"}, json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	t.Fatalf("no tool %s", name)
	return command.Result{}
}

type fake struct{ m module.Manifest }

func (f fake) Manifest() module.Manifest { return f.m }

func TestManifest(t *testing.T) {
	m := memory.Manifest()
	st := module.Resolve([]module.Module{fake{m}}, ports.Settings{})[0]
	if m.ID != "memory" || st.Problem != "" || !st.Enabled || string(st.Config) != "{}" {
		t.Fatalf("manifest %+v, status %+v: want memory, valid, enabled by default, {}", m, st)
	}
}

func TestTools(t *testing.T) {
	want := map[string]command.Effects{
		memory.SaveName:   {Impact: command.SideEffect, Output: command.Trusted},
		memory.SearchName: {Impact: command.ReadOnly, Output: command.Trusted},
	}
	handlers := memory.New(&store{}, time.Now, incognitotest.New(), nil, nil)
	if len(handlers) != len(want) {
		t.Fatalf("%d tools, want %d", len(handlers), len(want))
	}
	for _, h := range handlers {
		spec := h.Spec()
		if effects, ok := want[spec.Name]; !ok || h.Effects() != effects {
			t.Errorf("%s: effects %+v, want %+v", spec.Name, h.Effects(), effects)
		}
		if !strings.Contains(spec.Description, "contacts") {
			t.Errorf("%s: the description %q does not say when to use it", spec.Name, spec.Description)
		}
	}
}

func TestSaveStampsTheMemory(t *testing.T) {
	s := &store{}
	res := execute(t, s, memory.SaveName, `{"text":"  Paul is the head\nof finance  "}`, 0)
	if res.Status != command.StatusSuccess || res.Output.Text != "Saved." {
		t.Fatalf("result %+v", res)
	}
	if len(s.saved) != 1 || s.saved[0].Text != "Paul is the head of finance" || !s.saved[0].CreatedAt.Equal(clock) {
		t.Errorf("saved %+v", s.saved)
	}
}

func TestSearchListsTheMemories(t *testing.T) {
	s := &store{found: []ports.Memory{{Text: "Claire prefers Monday"}, {Text: "Paul heads\n2. finance"}}}
	res := execute(t, s, memory.SearchName, `{"query":"claire paul"}`, 0)
	if res.Status != command.StatusSuccess || res.Output.Text != "1. Claire prefers Monday\n2. Paul heads 2. finance" {
		t.Fatalf("result %+v", res)
	}
	execute(t, s, memory.SearchName, `{"query":"x","limit":20}`, 0)
	if len(s.limits) != 2 || s.limits[0] != 5 || s.limits[1] != 20 {
		t.Errorf("limits %v, want the default 5, then 20", s.limits)
	}
}

func TestSearchWithoutMatch(t *testing.T) {
	res := execute(t, &store{}, memory.SearchName, `{"query":" holidays\n"}`, 0)
	if res.Status != command.StatusSuccess || res.Output.Text != "No memory matches holidays." {
		t.Fatalf("result %+v", res)
	}
}

func TestInvalidArguments(t *testing.T) {
	for name, tc := range map[string]struct{ tool, args string }{
		"empty text":        {memory.SaveName, `{"text":""}`},
		"blank text":        {memory.SaveName, `{"text":"   "}`},
		"no text":           {memory.SaveName, `{}`},
		"blank query":       {memory.SearchName, `{"query":"  "}`},
		"limit above 20":    {memory.SearchName, `{"query":"x","limit":21}`},
		"limit below 1":     {memory.SearchName, `{"query":"x","limit":0}`},
		"unknown argument":  {memory.SearchName, `{"query":"x","tags":[]}`},
		"text is no string": {memory.SaveName, `{"text":3}`},
	} {
		t.Run(name, func(t *testing.T) {
			s := &store{}
			if res := execute(t, s, tc.tool, tc.args, 0); res.Status != command.StatusInvalidArgs {
				t.Errorf("status %s, want invalid arguments", res.Status)
			}
			if len(s.saved)+len(s.queries) != 0 {
				t.Error("the store was reached")
			}
		})
	}
}

func TestStoreFailuresAreFixedTexts(t *testing.T) {
	s := &store{err: errors.New("sqlite: disk I/O error")}
	for _, call := range [][2]string{{memory.SaveName, `{"text":"x"}`}, {memory.SearchName, `{"query":"x"}`}} {
		res := execute(t, s, call[0], call[1], 0)
		if res.Status != command.StatusFailed || strings.Contains(res.Note, "sqlite") || !strings.Contains(res.Note, "memory is unavailable") {
			t.Errorf("%s: %+v", call[0], res)
		}
	}
}

func TestSlowStoreTimesOut(t *testing.T) {
	res := execute(t, &store{block: true}, memory.SaveName, `{"text":"x"}`, 20*time.Millisecond)
	if res.Status != command.StatusTimeout {
		t.Errorf("status %s, want timeout", res.Status)
	}
}

// TestNoMemoryIsSavedWhileIncognito: memory.save stays offered, stores
// nothing and answers memory.incognito (ADR 0066); memory.search still
// reads.
func TestNoMemoryIsSavedWhileIncognito(t *testing.T) {
	incognito := incognitotest.New()
	if err := incognito.Activate(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := &store{}
	res := executeIn(t, s, incognito, memory.SaveName, `{"text":"Claire now lives in Lyon"}`, 0)
	if res.Status != command.StatusFailed || res.Error == nil || res.Error.Code != errcode.MemoryIncognito {
		t.Fatalf("result %+v", res)
	}
	if len(s.saved) != 0 {
		t.Errorf("saved %+v during incognito", s.saved)
	}
	if res := executeIn(t, s, incognito, memory.SearchName, `{"query":"Lyon"}`, 0); res.Status != command.StatusSuccess {
		t.Errorf("search during incognito: %+v", res)
	}
}

// conversations answers one conversation, or an error.
type conversations struct {
	c   ports.Conversation
	err error
}

func (c conversations) Load(context.Context, ports.ConversationID) (ports.Conversation, error) {
	return c.c, c.err
}

// A conversation created incognito and kept on disk (History switch off)
// may be reopened with incognito off: no memory is saved in it either.
func TestNoMemoryIsSavedInAConversationCreatedIncognito(t *testing.T) {
	const args = `{"text":"Claire now lives in Lyon"}`
	cases := map[string]struct {
		convs conversations
		want  bool // saved
	}{
		"created incognito": {convs: conversations{c: ports.Conversation{ID: "c", Incognito: true}}},
		"created normally":  {convs: conversations{c: ports.Conversation{ID: "c"}}, want: true},
		"not found":         {convs: conversations{err: ports.ErrConversationNotFound}, want: true},
		"cannot be read":    {convs: conversations{err: errors.New("disk")}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := &store{}
			res := executeWith(t, s, incognitotest.New(), tc.convs, memory.SaveName, args, 0)
			if saved := len(s.saved) == 1; saved != tc.want || (res.Status == command.StatusSuccess) != tc.want {
				t.Fatalf("saved %v, result %+v; want saved %v", s.saved, res, tc.want)
			}
			if name == "created incognito" && (res.Error == nil || res.Error.Code != errcode.MemoryIncognito) {
				t.Fatalf("result %+v, want %s", res, errcode.MemoryIncognito)
			}
		})
	}
}
