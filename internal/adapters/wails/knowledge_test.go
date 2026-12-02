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
	settings := store.Current()
	settings.Providers = []ports.ProviderConfig{
		{ID: "anthropic", Kind: "anthropic"},
		{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/openai"},
		{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1"},
	}
	if err := store.Save(settings); err != nil {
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
	service, store, applied := newKnowledgeService(t, indexed, nil)
	code := func(err error) errcode.Code {
		coded, _ := errcode.As(err)
		if coded == nil {
			return ""
		}
		return coded.Code
	}

	work, err := service.CreateScope("  Work ")
	if err != nil || work.Name != "Work" || work.ID == "" || work.Default {
		t.Fatalf("created %+v, %v", work, err)
	}
	if err := service.AddScopeSources(work.ID, []string{notes}); err != nil {
		t.Fatal(err)
	}
	// An exclusion leaves its files out of the count.
	if err := service.ExcludePaths(work.ID, notes, []string{filepath.Join(notes, "private"), filepath.Join(notes, "private")}); err != nil {
		t.Fatal(err)
	}
	if err := service.RenameScope(work.ID, "Office"); err != nil {
		t.Fatal(err)
	}
	view, err := service.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Scopes) != 2 || !view.Scopes[0].Default || view.Scopes[0].Name != "Default" || view.Scopes[1].Name != "Office" ||
		len(view.Scopes[1].Sources) != 1 || view.Scopes[1].Sources[0].Files != 1 || view.Scopes[1].Sources[0].Chunks != 2 ||
		!reflect.DeepEqual(view.Scopes[1].Sources[0].Excluded, []string{filepath.Join(notes, "private")}) {
		t.Fatalf("view %+v", view)
	}

	for name, err := range map[string]error{
		"empty name":        func() error { _, err := service.CreateScope(" "); return err }(),
		"rename to nothing": service.RenameScope(work.ID, ""),
		"rename unknown":    service.RenameScope("gone", "X"),
		"add to unknown":    service.AddScopeSources("gone", []string{notes}),
		"relative source":   service.AddScopeSources(work.ID, []string{"Notes"}),
		"delete default":    service.DeleteScope(view.Scopes[0].ID),
		"delete unknown":    service.DeleteScope("gone"),
		"exclude outside":   service.ExcludePaths(work.ID, notes, []string{filepath.Join(root, "elsewhere")}),
		"exclude no source": service.ExcludePaths(work.ID, filepath.Join(root, "gone"), []string{filepath.Join(root, "gone", "x")}),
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

	if err := service.IncludePath(work.ID, notes, filepath.Join(notes, "private")); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[1].Sources[0].Exclude; len(got) != 0 {
		t.Fatalf("exclusion kept: %+v", got)
	}
	before := *applied
	if err := service.RemoveScopeSource(work.ID, notes); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteScope(work.ID); err != nil {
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
	service, store, applied := newKnowledgeService(t, indexed, nil)
	if err := service.AddScopeSources("default", []string{notes, plan, gone, notes}); err != nil {
		t.Fatal(err)
	}
	if *applied != 1 || len(store.Current().Knowledge.Scopes[0].Sources) != 3 {
		t.Fatalf("applied %d, scopes %+v", *applied, store.Current().Knowledge.Scopes)
	}
	view, err := service.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []wails.KnowledgeSourceView{
		{Path: notes, Kind: "folder", Files: 2, Chunks: 5, Excluded: []string{}},
		{Path: plan, Kind: "file", Files: 1, Chunks: 1, Excluded: []string{}},
		{Path: gone, Kind: "missing", Excluded: []string{}},
	}
	for i, expected := range want {
		if got := view.Scopes[0].Sources[i]; !reflect.DeepEqual(got, expected) {
			t.Errorf("source %d: %+v, want %+v", i, got, expected)
		}
	}
	if len(view.Providers) != 2 || view.Providers[0] != (wails.KnowledgeProviderView{ID: "openai", Remote: true}) || view.Providers[1].Remote {
		t.Errorf("providers %+v", view.Providers)
	}
	if view.Progress.Files != 3 || view.Embedder.Provider != "" {
		t.Errorf("view %+v", view)
	}
	if err := service.RemoveScopeSource("default", gone); err != nil {
		t.Fatal(err)
	}
	if len(store.Current().Knowledge.Scopes[0].Sources) != 2 || *applied != 2 {
		t.Fatalf("after remove: %+v", store.Current().Knowledge.Scopes)
	}
	err = service.AddScopeSources("default", []string{"relative/path"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.KnowledgeInvalidSource || coded.Params["path"] != "relative/path" {
		t.Fatalf("relative path: %v", err)
	}
}

func TestKnowledgeEmbedderChoice(t *testing.T) {
	service, store, applied := newKnowledgeService(t, nil, nil)
	if err := service.SetEmbedder(wails.KnowledgeEmbedderView{Provider: "openai", Model: " text-embedding-3-small ", Dimensions: 1536}); err != nil {
		t.Fatal(err)
	}
	if embedder := store.Current().Knowledge.Embedder; embedder.CapabilityChoice != (ports.CapabilityChoice{Provider: "openai", Model: "text-embedding-3-small"}) ||
		embedder.Dimensions != 1536 || embedder.ConsentedAt.IsZero() || *applied != 1 {
		t.Fatalf("embedder %+v", embedder)
	}
	if err := service.SetEmbedder(wails.KnowledgeEmbedderView{Provider: "openai", Model: "ignored"}); err == nil {
		t.Fatal("no dimensions accepted")
	} else if coded, _ := errcode.As(err); coded.Code != errcode.KnowledgeInvalidEmbedder || len(coded.Fields) != 1 || coded.Fields[0].InstancePath != "/dimensions" {
		t.Fatalf("no dimensions: %+v", coded)
	}
	for _, id := range []string{"anthropic", "gone"} {
		err := service.SetEmbedder(wails.KnowledgeEmbedderView{Provider: id, Model: "m", Dimensions: 4})
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsUnknownProvider {
			t.Errorf("%s: %v", id, err)
		}
	}
	if err := service.SetEmbedder(wails.KnowledgeEmbedderView{Model: "anything"}); err != nil || store.Current().Knowledge.Embedder.Chosen() {
		t.Fatalf("back to none: %v %+v", err, store.Current().Knowledge.Embedder)
	}
}

// The consent is dated for a remote provider only, kept while the same
// model of the same provider is saved again, and dated again for another.
func TestKnowledgeEmbedderConsent(t *testing.T) {
	_, store, _ := newKnowledgeService(t, nil, nil)
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	service := wails.NewKnowledgeService(wails.KnowledgeDeps{Store: store, Now: func() time.Time { return now }})
	first := store.Current().Knowledge.Embedder.ConsentedAt
	if !first.IsZero() {
		t.Fatalf("consent before any choice: %v", first)
	}
	if err := service.SetEmbedder(wails.KnowledgeEmbedderView{Provider: "lmstudio", Model: "nomic", Dimensions: 768}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Knowledge.Embedder.ConsentedAt; !at.IsZero() {
		t.Errorf("a local provider needs no consent: %v", at)
	}
	save := func(model string) time.Time {
		t.Helper()
		if err := service.SetEmbedder(wails.KnowledgeEmbedderView{Provider: "openai", Model: model, Dimensions: 1536}); err != nil {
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
	var buffer bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buffer, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	service, _, _ := newKnowledgeService(t, nil, nil)
	for _, embedder := range []wails.KnowledgeEmbedderView{
		{Provider: "lmstudio", Model: "nomic", Dimensions: 768},
		{Provider: "lmstudio", Model: "nomic-v2", Dimensions: 768},
		{Provider: "openai", Model: "text-embedding-3-small", Dimensions: 1536},
		{Provider: "openai", Model: "text-embedding-3-small", Dimensions: 1536},
		{},
	} {
		if err := service.SetEmbedder(embedder); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for line := range strings.SplitSeq(strings.TrimSpace(buffer.String()), "\n") {
		var fields map[string]any
		if json.Unmarshal([]byte(line), &fields) == nil && fields["msg"] == "provider choice changed" {
			got = append(got, fmt.Sprintf("%v:%v>%v", fields["capability"], fields["from"], fields["to"]))
		}
	}
	want := []string{"embedding:none>lmstudio", "embedding:lmstudio>openai", "embedding:openai>none"}
	if !slices.Equal(got, want) {
		t.Errorf("logged %v, want %v", got, want)
	}
}

func newProbedService(t *testing.T, dimensions int, err error) (*wails.KnowledgeService, *[]string) {
	t.Helper()
	_, store, _ := newKnowledgeService(t, nil, nil)
	var probed []string
	return wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store: store,
		Probe: func(_ context.Context, provider ports.ProviderConfig, model string) (int, error) {
			probed = append(probed, provider.ID+"/"+model)
			return dimensions, err
		},
	}), &probed
}

func TestKnowledgeTestEmbedder(t *testing.T) {
	service, probed := newProbedService(t, 1536, nil)
	ctx := context.Background()
	view, err := service.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: "openai", Model: " text-embedding-3-small "})
	if err != nil || view.Dimensions != 1536 || len(*probed) != 1 || (*probed)[0] != "openai/text-embedding-3-small" {
		t.Fatalf("test %+v %v %v", view, err, *probed)
	}
	if view, err := service.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: "openai", Model: "m", Dimensions: 1536}); err != nil || view.Dimensions != 1536 {
		t.Errorf("the same size: %+v %v", view, err)
	}
	for _, id := range []string{"", "anthropic", "gone"} {
		_, err := service.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: id, Model: "m"})
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsUnknownProvider {
			t.Errorf("%q: %v", id, err)
		}
	}
	_, err = service.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: "openai", Model: " "})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.KnowledgeInvalidEmbedder || len(coded.Fields) != 1 || coded.Fields[0].InstancePath != "/model" {
		t.Errorf("no model: %v", err)
	}
	if len(*probed) != 2 {
		t.Errorf("a refused test probed: %v", *probed)
	}

	failing, _ := newProbedService(t, 0, errcode.New(errcode.KnowledgeEmbedderNoVector))
	_, err = failing.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: "openai", Model: "m"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.KnowledgeEmbedderNoVector {
		t.Errorf("no vector: %v", err)
	}
	noProbe, _, _ := newKnowledgeService(t, nil, nil)
	_, err = noProbe.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: "openai", Model: "m"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.KnowledgeEmbedderUnavailable {
		t.Errorf("no probe: %v", err)
	}
}

func TestKnowledgeChoose(t *testing.T) {
	service, _, _ := newKnowledgeService(t, nil, nil)
	if paths, err := service.Choose(); err != nil || len(paths) != 0 {
		t.Fatalf("no window: %v %v", paths, err)
	}
	service, _, _ = newKnowledgeService(t, nil, func() ([]string, error) { return nil, nil })
	if paths, err := service.Choose(); err != nil || paths == nil {
		t.Fatalf("cancelled: %v %v", paths, err)
	}
	service, _, _ = newKnowledgeService(t, nil, func() ([]string, error) { return []string{"/a"}, nil })
	if paths, _ := service.Choose(); len(paths) != 1 {
		t.Fatalf("picked %v", paths)
	}
	service, _, _ = newKnowledgeService(t, nil, func() ([]string, error) { return nil, errors.New("no display") })
	if _, err := service.Choose(); err == nil {
		t.Fatal("picker failure hidden")
	}
}

func TestKnowledgeIndexFailure(t *testing.T) {
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	_, _ = store.Load(context.Background())
	service := wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store:   store,
		Indexed: func(context.Context) ([]ports.KnowledgeSource, error) { return nil, errors.New("closed") },
	})
	if _, err := service.Get(context.Background()); err == nil {
		t.Fatal("index failure hidden")
	}
	if err := service.RemoveScopeSource("default", "/x"); err != nil {
		t.Fatal(err)
	}
}

func TestKnowledgeScopeKinds(t *testing.T) {
	indexed := []ports.KnowledgeSource{
		{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeNote, Ref: "n1"}, Chunks: 2},
		{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeNote, Ref: "n2"}, Chunks: 1},
	}
	service, store, applied := newKnowledgeService(t, indexed, nil)
	for range 2 { // added once
		if err := service.AddScopeKind("default", ports.KnowledgeNote); err != nil {
			t.Fatal(err)
		}
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 1 || got[0].Kind != ports.KnowledgeNote || got[0].Ref != "" || *applied != 2 {
		t.Fatalf("sources %+v, %d passes", got, *applied)
	}
	view, err := service.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []wails.KnowledgeSourceView{{Kind: ports.KnowledgeNote, Files: 2, Chunks: 3, Excluded: []string{}}}
	if !reflect.DeepEqual(view.Scopes[0].Sources, want) {
		t.Fatalf("view %+v", view.Scopes[0].Sources)
	}
	for kind, want := range map[string]errcode.Code{
		ports.KnowledgeEmail: errcode.KnowledgeUnknownKind, ports.KnowledgeFile: errcode.KnowledgeUnknownKind, "fax": errcode.KnowledgeUnknownKind,
	} {
		if coded, _ := errcode.As(service.AddScopeKind("default", kind)); coded == nil || coded.Code != want {
			t.Errorf("%s: %v, want %s", kind, coded, want)
		}
	}
	if coded, _ := errcode.As(service.AddScopeKind("gone", ports.KnowledgeNote)); coded == nil || coded.Code != errcode.KnowledgeScopeNotFound {
		t.Errorf("unknown scope: %v", coded)
	}
	if err := service.AddScopeKind("default", ports.KnowledgeConversation); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 2 || got[1].Kind != ports.KnowledgeConversation {
		t.Fatalf("sources %+v", got)
	}
	for _, kind := range []string{ports.KnowledgeNote, ports.KnowledgeConversation} {
		if err := service.RemoveScopeKind("default", kind); err != nil {
			t.Fatal(err)
		}
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 0 {
		t.Fatalf("sources after removal %+v", got)
	}
	// The memory is offered too (E25-5).
	if err := service.AddScopeKind("default", ports.KnowledgeMemory); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 1 || got[0].Kind != ports.KnowledgeMemory || got[0].Ref != "" {
		t.Fatalf("sources %+v", got)
	}
}

func TestKnowledgeAddEmailSource(t *testing.T) {
	service, store, applied := newKnowledgeService(t, nil, nil)
	settings := store.Current()
	settings.Modules = map[string]ports.ModuleConfig{"email": {Enabled: true, Accounts: map[string]ports.AccountConfig{
		"work": {Kind: "imap_smtp", Config: json.RawMessage(`{"username":"a@work.test","imap":{"host":"imap.work.test"},"smtp":{"host":"smtp.work.test"}}`)},
	}}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	code := func(err error) errcode.Code {
		coded, _ := errcode.As(err)
		if coded == nil {
			return ""
		}
		return coded.Code
	}
	source := ports.KnowledgeScopeSource{Kind: "email", Ref: "work", Include: []ports.KnowledgeRule{{Dimension: "sender", Value: "@example.test"}}}
	for range 2 {
		if err := service.AddEmailSource("default", source); err != nil {
			t.Fatal(err)
		}
	}
	// No rules and an empty list of rules are the same source.
	same := source
	same.Exclude = []ports.KnowledgeRule{}
	if err := service.AddEmailSource("default", same); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Scopes[0].Sources; len(got) != 1 || !reflect.DeepEqual(got[0], source) || *applied != 3 {
		t.Errorf("sources %+v, passes %d", got, *applied)
	}
	cases := []struct {
		source ports.KnowledgeScopeSource
		want   errcode.Code
	}{
		{ports.KnowledgeScopeSource{Kind: "email", Ref: "gone"}, errcode.KnowledgeUnknownAccount},
		{ports.KnowledgeScopeSource{Kind: "file", Ref: "/notes"}, errcode.KnowledgeInvalidSourceRef},
		{ports.KnowledgeScopeSource{Kind: "email", Ref: "work", Exclude: []ports.KnowledgeRule{{Dimension: "sender", Value: "bob@"}}}, errcode.KnowledgeInvalidRuleValue},
	}
	for _, testCase := range cases {
		if got := code(service.AddEmailSource("default", testCase.source)); got != testCase.want {
			t.Errorf("%+v: %q, want %q", testCase.source, got, testCase.want)
		}
	}
	if got := code(service.AddEmailSource("nope", source)); got != errcode.KnowledgeScopeNotFound {
		t.Errorf("unknown scope: %q", got)
	}
	if len(store.Current().Knowledge.Scopes[0].Sources) != 1 || *applied != 3 {
		t.Errorf("a refusal saved: %+v", store.Current().Knowledge)
	}
}
