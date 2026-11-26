package wails_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

func newKnowledgeService(t *testing.T, indexed []ports.KnowledgeSource, pick func() ([]string, error)) (*wails.KnowledgeService, *yamlconfig.Store, *int) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := store.Current()
	s.Providers = []ports.ProviderConfig{
		{ID: "anthropic", Kind: "anthropic"},
		{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/openai"},
		{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1"},
	}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	applied := 0
	return wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store:    store,
		Applied:  func(ports.Settings) { applied++ },
		Indexed:  func(context.Context) ([]ports.KnowledgeSource, error) { return indexed, nil },
		Progress: func() knowledge.Progress { return knowledge.Progress{State: knowledge.Indexing, Files: 3, Done: 1} },
		Pick:     pick,
	}), store, &applied
}

func TestKnowledgeScopes(t *testing.T) {
	root := t.TempDir()
	notes := filepath.Join(root, "Notes")
	_ = os.MkdirAll(notes, 0o700)
	indexed := []ports.KnowledgeSource{
		{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: filepath.Join(notes, "a.md")}, Chunks: 2},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: filepath.Join(notes, "private", "b.md")}, Chunks: 3},
	}
	svc, store, applied := newKnowledgeService(t, indexed, nil)
	code := func(err error) errcode.Code {
		c, _ := errcode.As(err)
		if c == nil {
			return ""
		}
		return c.Code
	}

	work, err := svc.CreateScope("  Work ")
	if err != nil || work.Name != "Work" || work.ID == "" || work.Default {
		t.Fatalf("created %+v, %v", work, err)
	}
	if err := svc.AddScopeSources(work.ID, []string{notes}); err != nil {
		t.Fatal(err)
	}
	// An exclusion leaves its files out of the count.
	if err := svc.ExcludePaths(work.ID, notes, []string{filepath.Join(notes, "private"), filepath.Join(notes, "private")}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RenameScope(work.ID, "Office"); err != nil {
		t.Fatal(err)
	}
	v, err := svc.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Scopes) != 2 || !v.Scopes[0].Default || v.Scopes[0].Name != "Default" || v.Scopes[1].Name != "Office" ||
		len(v.Scopes[1].Sources) != 1 || v.Scopes[1].Sources[0].Files != 1 || v.Scopes[1].Sources[0].Chunks != 2 ||
		!reflect.DeepEqual(v.Scopes[1].Sources[0].Excluded, []string{filepath.Join(notes, "private")}) {
		t.Fatalf("view %+v", v)
	}

	for name, err := range map[string]error{
		"empty name":        func() error { _, err := svc.CreateScope(" "); return err }(),
		"rename to nothing": svc.RenameScope(work.ID, ""),
		"rename unknown":    svc.RenameScope("gone", "X"),
		"add to unknown":    svc.AddScopeSources("gone", []string{notes}),
		"relative source":   svc.AddScopeSources(work.ID, []string{"Notes"}),
		"delete default":    svc.DeleteScope(v.Scopes[0].ID),
		"delete unknown":    svc.DeleteScope("gone"),
		"exclude outside":   svc.ExcludePaths(work.ID, notes, []string{filepath.Join(root, "elsewhere")}),
		"exclude no source": svc.ExcludePaths(work.ID, filepath.Join(root, "gone"), []string{filepath.Join(root, "gone", "x")}),
	} {
		want := map[string]errcode.Code{
			"empty name": errcode.KnowledgeInvalidScopeName, "rename to nothing": errcode.KnowledgeInvalidScopeName,
			"rename unknown": errcode.KnowledgeScopeNotFound, "add to unknown": errcode.KnowledgeScopeNotFound,
			"relative source": errcode.KnowledgeInvalidSource, "delete default": errcode.KnowledgeDefaultScopeLocked,
			"delete unknown": errcode.KnowledgeScopeNotFound, "exclude outside": errcode.KnowledgeInvalidRuleValue,
			"exclude no source": errcode.KnowledgeInvalidSource,
		}[name]
		if code(err) != want {
			t.Errorf("%s: %v, want %s", name, err, want)
		}
	}

	if err := svc.IncludePath(work.ID, notes, filepath.Join(notes, "private")); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[1].Sources[0].Exclude; len(got) != 0 {
		t.Fatalf("exclusion kept: %+v", got)
	}
	before := *applied
	if err := svc.RemoveScopeSource(work.ID, notes); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteScope(work.ID); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes; len(got) != 1 || got[0].ID != "default" || *applied != before+2 {
		t.Fatalf("after delete: %+v, %d passes", got, *applied-before)
	}
}

func TestKnowledgeSourcesAddListRemove(t *testing.T) {
	root := t.TempDir()
	notes := filepath.Join(root, "Notes")
	_ = os.MkdirAll(notes, 0o700)
	plan := filepath.Join(root, "plan.md")
	_ = os.WriteFile(plan, []byte("x"), 0o600)
	gone := filepath.Join(root, "gone")
	indexed := []ports.KnowledgeSource{
		{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: filepath.Join(notes, "a.md")}, Chunks: 2},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: filepath.Join(notes, "sub", "b.md")}, Chunks: 3},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: plan}, Chunks: 1},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: filepath.Join(root, "Notes2", "c.md")}, Chunks: 9},
	}
	svc, store, applied := newKnowledgeService(t, indexed, nil)
	if err := svc.AddScopeSources("default", []string{notes, plan, gone, notes}); err != nil {
		t.Fatal(err)
	}
	if *applied != 1 || len(store.Current().Knowledge.Scopes[0].Sources) != 3 {
		t.Fatalf("applied %d, scopes %+v", *applied, store.Current().Knowledge.Scopes)
	}
	v, err := svc.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []wails.KnowledgeSourceView{
		{Path: notes, Kind: "folder", Files: 2, Chunks: 5, Excluded: []string{}},
		{Path: plan, Kind: "file", Files: 1, Chunks: 1, Excluded: []string{}},
		{Path: gone, Kind: "missing", Excluded: []string{}},
	}
	for i, w := range want {
		if got := v.Scopes[0].Sources[i]; !reflect.DeepEqual(got, w) {
			t.Errorf("source %d: %+v, want %+v", i, got, w)
		}
	}
	if len(v.Providers) != 2 || v.Providers[0] != (wails.KnowledgeProviderView{ID: "openai", Remote: true}) || v.Providers[1].Remote {
		t.Errorf("providers %+v", v.Providers)
	}
	if v.Progress.Files != 3 || v.Embedder.Provider != "" {
		t.Errorf("view %+v", v)
	}
	if err := svc.RemoveScopeSource("default", gone); err != nil {
		t.Fatal(err)
	}
	if len(store.Current().Knowledge.Scopes[0].Sources) != 2 || *applied != 2 {
		t.Fatalf("after remove: %+v", store.Current().Knowledge.Scopes)
	}
	err = svc.AddScopeSources("default", []string{"relative/path"})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeInvalidSource || c.Params["path"] != "relative/path" {
		t.Fatalf("relative path: %v", err)
	}
}

func TestKnowledgeEmbedderChoice(t *testing.T) {
	svc, store, applied := newKnowledgeService(t, nil, nil)
	if err := svc.SetEmbedder(wails.KnowledgeEmbedderView{Provider: "openai", Model: " text-embedding-3-small ", Dimensions: 1536}); err != nil {
		t.Fatal(err)
	}
	if e := store.Current().Knowledge.Embedder; e.CapabilityChoice != (ports.CapabilityChoice{Provider: "openai", Model: "text-embedding-3-small"}) ||
		e.Dimensions != 1536 || e.ConsentedAt.IsZero() || *applied != 1 {
		t.Fatalf("embedder %+v", e)
	}
	if err := svc.SetEmbedder(wails.KnowledgeEmbedderView{Provider: "openai", Model: "ignored"}); err == nil {
		t.Fatal("no dimensions accepted")
	} else if c, _ := errcode.As(err); c.Code != errcode.KnowledgeInvalidEmbedder || len(c.Fields) != 1 || c.Fields[0].InstancePath != "/dimensions" {
		t.Fatalf("no dimensions: %+v", c)
	}
	for _, id := range []string{"anthropic", "gone"} {
		err := svc.SetEmbedder(wails.KnowledgeEmbedderView{Provider: id, Model: "m", Dimensions: 4})
		if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsUnknownProvider {
			t.Errorf("%s: %v", id, err)
		}
	}
	if err := svc.SetEmbedder(wails.KnowledgeEmbedderView{Model: "anything"}); err != nil || store.Current().Knowledge.Embedder.Chosen() {
		t.Fatalf("back to none: %v %+v", err, store.Current().Knowledge.Embedder)
	}
}

// The consent is dated for a remote provider only, kept while the same
// model of the same provider is saved again, and dated again for another.
func TestKnowledgeEmbedderConsent(t *testing.T) {
	_, store, _ := newKnowledgeService(t, nil, nil)
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	svc := wails.NewKnowledgeService(wails.KnowledgeDeps{Store: store, Now: func() time.Time { return now }})
	first := store.Current().Knowledge.Embedder.ConsentedAt
	if !first.IsZero() {
		t.Fatalf("consent before any choice: %v", first)
	}
	if err := svc.SetEmbedder(wails.KnowledgeEmbedderView{Provider: "lmstudio", Model: "nomic", Dimensions: 768}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Knowledge.Embedder.ConsentedAt; !at.IsZero() {
		t.Errorf("a local provider needs no consent: %v", at)
	}
	save := func(model string) time.Time {
		t.Helper()
		if err := svc.SetEmbedder(wails.KnowledgeEmbedderView{Provider: "openai", Model: model, Dimensions: 1536}); err != nil {
			t.Fatal(err)
		}
		return store.Current().Knowledge.Embedder.ConsentedAt
	}
	small := save("text-embedding-3-small")
	now = now.Add(time.Hour)
	if !small.Equal(time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)) || !save("text-embedding-3-small").Equal(small) {
		t.Fatalf("consent %v not kept", small)
	}
	if large := save("text-embedding-3-large"); !large.Equal(now) {
		t.Errorf("another model kept the consent %v, want %v", large, now)
	}
}

// A change of provider writes one line to the application log; another
// model of the same provider, or the same choice again, writes none.
func TestKnowledgeEmbedderSwitchIsLogged(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	svc, _, _ := newKnowledgeService(t, nil, nil)
	for _, e := range []wails.KnowledgeEmbedderView{
		{Provider: "lmstudio", Model: "nomic", Dimensions: 768},
		{Provider: "lmstudio", Model: "nomic-v2", Dimensions: 768},
		{Provider: "openai", Model: "text-embedding-3-small", Dimensions: 1536},
		{Provider: "openai", Model: "text-embedding-3-small", Dimensions: 1536},
		{},
	} {
		if err := svc.SetEmbedder(e); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		var r map[string]any
		if json.Unmarshal([]byte(line), &r) == nil && r["msg"] == "provider choice changed" {
			got = append(got, fmt.Sprintf("%v:%v>%v", r["capability"], r["from"], r["to"]))
		}
	}
	want := []string{"embedding:none>lmstudio", "embedding:lmstudio>openai", "embedding:openai>none"}
	if !slices.Equal(got, want) {
		t.Errorf("logged %v, want %v", got, want)
	}
}

func newProbedService(t *testing.T, dims int, err error) (*wails.KnowledgeService, *[]string) {
	t.Helper()
	_, store, _ := newKnowledgeService(t, nil, nil)
	var probed []string
	return wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store: store,
		Probe: func(_ context.Context, p ports.ProviderConfig, model string) (int, error) {
			probed = append(probed, p.ID+"/"+model)
			return dims, err
		},
	}), &probed
}

func TestKnowledgeTestEmbedder(t *testing.T) {
	svc, probed := newProbedService(t, 1536, nil)
	ctx := context.Background()
	v, err := svc.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: "openai", Model: " text-embedding-3-small "})
	if err != nil || v.Dimensions != 1536 || len(*probed) != 1 || (*probed)[0] != "openai/text-embedding-3-small" {
		t.Fatalf("test %+v %v %v", v, err, *probed)
	}
	if v, err := svc.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: "openai", Model: "m", Dimensions: 1536}); err != nil || v.Dimensions != 1536 {
		t.Errorf("the same size: %+v %v", v, err)
	}
	for _, id := range []string{"", "anthropic", "gone"} {
		_, err := svc.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: id, Model: "m"})
		if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsUnknownProvider {
			t.Errorf("%q: %v", id, err)
		}
	}
	_, err = svc.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: "openai", Model: " "})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeInvalidEmbedder || len(c.Fields) != 1 || c.Fields[0].InstancePath != "/model" {
		t.Errorf("no model: %v", err)
	}
	if len(*probed) != 2 {
		t.Errorf("a refused test probed: %v", *probed)
	}

	failing, _ := newProbedService(t, 0, errcode.New(errcode.KnowledgeEmbedderNoVector))
	_, err = failing.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: "openai", Model: "m"})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeEmbedderNoVector {
		t.Errorf("no vector: %v", err)
	}
	noProbe, _, _ := newKnowledgeService(t, nil, nil)
	_, err = noProbe.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: "openai", Model: "m"})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeEmbedderUnavailable {
		t.Errorf("no probe: %v", err)
	}
}

func TestKnowledgeChoose(t *testing.T) {
	svc, _, _ := newKnowledgeService(t, nil, nil)
	if paths, err := svc.Choose(); err != nil || len(paths) != 0 {
		t.Fatalf("no window: %v %v", paths, err)
	}
	svc, _, _ = newKnowledgeService(t, nil, func() ([]string, error) { return nil, nil })
	if paths, err := svc.Choose(); err != nil || paths == nil {
		t.Fatalf("cancelled: %v %v", paths, err)
	}
	svc, _, _ = newKnowledgeService(t, nil, func() ([]string, error) { return []string{"/a"}, nil })
	if paths, _ := svc.Choose(); len(paths) != 1 {
		t.Fatalf("picked %v", paths)
	}
	svc, _, _ = newKnowledgeService(t, nil, func() ([]string, error) { return nil, errors.New("no display") })
	if _, err := svc.Choose(); err == nil {
		t.Fatal("picker failure hidden")
	}
}

func TestKnowledgeIndexFailure(t *testing.T) {
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	_, _ = store.Load(context.Background())
	svc := wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store:   store,
		Indexed: func(context.Context) ([]ports.KnowledgeSource, error) { return nil, errors.New("closed") },
	})
	if _, err := svc.Get(context.Background()); err == nil {
		t.Fatal("index failure hidden")
	}
	if err := svc.RemoveScopeSource("default", "/x"); err != nil {
		t.Fatal(err)
	}
}

func TestKnowledgeScopeKinds(t *testing.T) {
	indexed := []ports.KnowledgeSource{
		{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeNote, Ref: "n1"}, Chunks: 2},
		{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeNote, Ref: "n2"}, Chunks: 1},
	}
	svc, store, applied := newKnowledgeService(t, indexed, nil)
	for range 2 { // added once
		if err := svc.AddScopeKind("default", ports.KnowledgeNote); err != nil {
			t.Fatal(err)
		}
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 1 || got[0].Kind != ports.KnowledgeNote || got[0].Ref != "" || *applied != 2 {
		t.Fatalf("sources %+v, %d passes", got, *applied)
	}
	v, err := svc.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []wails.KnowledgeSourceView{{Kind: ports.KnowledgeNote, Files: 2, Chunks: 3, Excluded: []string{}}}
	if !reflect.DeepEqual(v.Scopes[0].Sources, want) {
		t.Fatalf("view %+v", v.Scopes[0].Sources)
	}
	for kind, want := range map[string]errcode.Code{
		ports.KnowledgeEmail: errcode.KnowledgeUnknownKind, ports.KnowledgeFile: errcode.KnowledgeUnknownKind, "fax": errcode.KnowledgeUnknownKind,
	} {
		if c, _ := errcode.As(svc.AddScopeKind("default", kind)); c == nil || c.Code != want {
			t.Errorf("%s: %v, want %s", kind, c, want)
		}
	}
	if c, _ := errcode.As(svc.AddScopeKind("gone", ports.KnowledgeNote)); c == nil || c.Code != errcode.KnowledgeScopeNotFound {
		t.Errorf("unknown scope: %v", c)
	}
	if err := svc.AddScopeKind("default", ports.KnowledgeConversation); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 2 || got[1].Kind != ports.KnowledgeConversation {
		t.Fatalf("sources %+v", got)
	}
	for _, kind := range []string{ports.KnowledgeNote, ports.KnowledgeConversation} {
		if err := svc.RemoveScopeKind("default", kind); err != nil {
			t.Fatal(err)
		}
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 0 {
		t.Fatalf("sources after removal %+v", got)
	}
	// The memory is offered too (E25-5).
	if err := svc.AddScopeKind("default", ports.KnowledgeMemory); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 1 || got[0].Kind != ports.KnowledgeMemory || got[0].Ref != "" {
		t.Fatalf("sources %+v", got)
	}
}

func TestKnowledgeAddEmailSource(t *testing.T) {
	svc, store, applied := newKnowledgeService(t, nil, nil)
	s := store.Current()
	s.Modules = map[string]ports.ModuleConfig{"email": {Enabled: true, Accounts: map[string]ports.AccountConfig{
		"work": {Kind: "imap_smtp", Config: json.RawMessage(`{"username":"a@work.test","imap":{"host":"imap.work.test"},"smtp":{"host":"smtp.work.test"}}`)},
	}}}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	code := func(err error) errcode.Code {
		c, _ := errcode.As(err)
		if c == nil {
			return ""
		}
		return c.Code
	}
	src := ports.KnowledgeScopeSource{Kind: "email", Ref: "work", Include: []ports.KnowledgeRule{{Dimension: "sender", Value: "@example.test"}}}
	for range 2 {
		if err := svc.AddEmailSource("default", src); err != nil {
			t.Fatal(err)
		}
	}
	// No rules and an empty list of rules are the same source.
	same := src
	same.Exclude = []ports.KnowledgeRule{}
	if err := svc.AddEmailSource("default", same); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 1 || !reflect.DeepEqual(got[0], src) || *applied != 3 {
		t.Errorf("sources %+v, passes %d", got, *applied)
	}
	cases := []struct {
		src  ports.KnowledgeScopeSource
		want errcode.Code
	}{
		{ports.KnowledgeScopeSource{Kind: "email", Ref: "gone"}, errcode.KnowledgeUnknownAccount},
		{ports.KnowledgeScopeSource{Kind: "file", Ref: "/notes"}, errcode.KnowledgeInvalidSourceRef},
		{ports.KnowledgeScopeSource{Kind: "email", Ref: "work", Exclude: []ports.KnowledgeRule{{Dimension: "sender", Value: "bob@"}}}, errcode.KnowledgeInvalidRuleValue},
	}
	for _, c := range cases {
		if got := code(svc.AddEmailSource("default", c.src)); got != c.want {
			t.Errorf("%+v: %q, want %q", c.src, got, c.want)
		}
	}
	if got := code(svc.AddEmailSource("nope", src)); got != errcode.KnowledgeScopeNotFound {
		t.Errorf("unknown scope: %q", got)
	}
	if len(store.Current().Knowledge.Scopes[0].Sources) != 1 || *applied != 3 {
		t.Errorf("a refusal saved: %+v", store.Current().Knowledge)
	}
}
