package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Scope steps (E23-3, ADR 0064): the scopes of the configuration, as the
// indexer reads them (on the indexer's world) and as the settings service
// edits them (on the settings' world).

func initKnowledgeScopes(sc *godog.ScenarioContext) {
	initIndexerScopes(sc)
	initSettingsScopes(sc)
}

func initIndexerScopes(sc *godog.ScenarioContext) {
	world := func() (*indexerWorld, error) {
		if ixw == nil {
			return nil, errors.New("no files: the Background writes them")
		}
		return ixw, nil
	}
	step(sc, `^the scope "([^"]+)" holds "([^"]+)"(?: without "([^"]+)")?$`, func(name, source, without string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.knowledge == nil {
			k := w.settings()
			w.knowledge = &k
		}
		k := w.knowledge
		i := slices.IndexFunc(k.Scopes, func(s ports.KnowledgeScope) bool { return s.Name == name })
		if i < 0 {
			k.Scopes = append(k.Scopes, ports.KnowledgeScope{ID: strings.ToLower(name), Name: name})
			i = len(k.Scopes) - 1
		}
		src := ports.KnowledgeScopeSource{Kind: ports.KnowledgeFile, Ref: w.path(source)}
		if without != "" {
			src.Exclude = []ports.KnowledgeRule{{Dimension: ports.RulePath, Value: w.path(without)}}
		}
		k.Scopes[i].Sources = append(k.Scopes[i].Sources, src)
		return scope.Validate(*k)
	})
	step(sc, `^the user deletes the scope "([^"]+)"$`, func(name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.knowledge == nil {
			return errors.New("no scope was made")
		}
		w.knowledge.Scopes = slices.DeleteFunc(w.knowledge.Scopes, func(s ports.KnowledgeScope) bool { return s.Name == name })
		return scope.Validate(*w.knowledge)
	})
	step(sc, `^Kleia reads a configuration file written before scopes, listing the sources "([^"]+)" and "([^"]+)"$`, func(a, b string) error {
		w, err := world()
		if err != nil {
			return err
		}
		yaml := fmt.Sprintf("version: 1\nknowledge:\n  sources: [%q, %q]\n", w.path(a), w.path(b))
		s, problems := yamlconfig.Parse([]byte(yaml))
		if len(problems) > 0 {
			return fmt.Errorf("the file is refused: %v", problems)
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		w.knowledge = &s.Knowledge
		return nil
	})
	step(sc, `^the configuration has the default scope "([^"]+)" holding the sources "([^"]+)" and "([^"]+)"$`, func(name, a, b string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.knowledge == nil {
			return errors.New("no configuration was read")
		}
		def := scope.Active(*w.knowledge)
		want := []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeFile, Ref: w.path(a)}, {Kind: ports.KnowledgeFile, Ref: w.path(b)}}
		if len(w.knowledge.Scopes) != 1 || def.Name != name || !equalSources(def.Sources, want) {
			return fmt.Errorf("scopes %+v, default %q", w.knowledge.Scopes, w.knowledge.DefaultScope)
		}
		return nil
	})
	step(sc, `^the index holds (\d+) chunks? of "([^"]+)"$`, func(ctx context.Context, n int, file string) error {
		w, err := world()
		if err != nil {
			return err
		}
		sources, err := w.index.Sources(ctx)
		if err != nil {
			return err
		}
		var found []int
		for _, s := range sources {
			if s.Ref == w.path(file) {
				found = append(found, s.Chunks)
			}
		}
		if len(found) != 1 || found[0] != n {
			return fmt.Errorf("%s is indexed %d times, with %v chunks", file, len(found), found)
		}
		return nil
	})
}

func equalSources(a, b []ports.KnowledgeScopeSource) bool {
	return slices.EqualFunc(a, b, func(x, y ports.KnowledgeScopeSource) bool {
		return x.Kind == y.Kind && x.Ref == y.Ref && len(x.Include) == 0 && len(x.Exclude) == 0 && len(y.Include) == 0 && len(y.Exclude) == 0
	})
}

func initSettingsScopes(sc *godog.ScenarioContext) {
	world := func() (*knowledgeSettingsWorld, error) {
		if ksv == nil {
			return nil, errors.New("no settings: the Background declares them")
		}
		return ksv, nil
	}
	reload := func(ctx context.Context, w *knowledgeSettingsWorld) (ports.KnowledgeSettings, error) {
		got, err := yamlconfig.New(filepath.Join(w.dir, "config.yaml")).Load(ctx)
		if err != nil {
			return ports.KnowledgeSettings{}, fmt.Errorf("loading the file: %w", err)
		}
		return got.Knowledge, nil
	}
	id := func(w *knowledgeSettingsWorld, name string) string {
		for _, s := range w.store.Current().Knowledge.Scopes {
			if s.Name == name {
				return s.ID
			}
		}
		return "no-such-scope"
	}
	step(sc, `^the user creates the scope "([^"]+)"$`, func(name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		_, err = w.service.CreateScope(name)
		return err
	})
	step(sc, `^the user adds the folder "([^"]+)" to the scope "([^"]+)"$`, func(folder, name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.service.AddScopeSources(id(w, name), []string{filepath.Join(w.dir, folder)})
	})
	step(sc, `^the user renames the scope "([^"]+)" to "([^"]+)"$`, func(from, to string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.service.RenameScope(id(w, from), to)
	})
	step(sc, `^the user deletes the scope "([^"]+)" in the settings$`, func(name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.err = w.service.DeleteScope(id(w, name))
		return nil
	})
	step(sc, `^the user makes the wrong scope change (.+)$`, func(change string) error {
		w, err := world()
		if err != nil {
			return err
		}
		switch change {
		case "a scope with no name":
			_, w.err = w.service.CreateScope("  ")
		case "a source in an unknown scope":
			w.err = w.service.AddScopeSources("no-such-scope", []string{filepath.Join(w.dir, "Notes")})
		case "a relative path in a scope":
			w.err = w.service.AddScopeSources(id(w, "Default"), []string{"Notes"})
		default:
			return fmt.Errorf("unknown change %q", change)
		}
		return nil
	})
	step(sc, `^the configuration file has the scopes "([^"]+)" \(default\) and "([^"]+)", "([^"]+)" holding "([^"]+)"$`,
		func(ctx context.Context, def, other, holder, folder string) error {
			w, err := world()
			if err != nil {
				return err
			}
			k, err := reload(ctx, w)
			if err != nil {
				return err
			}
			if len(k.Scopes) != 2 || k.Scopes[0].Name != def || k.Scopes[0].ID != k.DefaultScope || k.Scopes[1].Name != other {
				return fmt.Errorf("scopes %+v, default %q", k.Scopes, k.DefaultScope)
			}
			held, _ := scope.Find(k, id(w, holder))
			want := []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeFile, Ref: filepath.Join(w.dir, folder)}}
			if !equalSources(held.Sources, want) {
				return fmt.Errorf("%s holds %+v", holder, held.Sources)
			}
			return nil
		})
	step(sc, `^the configuration file has only the scope "([^"]+)" \(default\)$`, func(ctx context.Context, name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		k, err := reload(ctx, w)
		if err != nil {
			return err
		}
		if len(k.Scopes) != 1 || k.Scopes[0].Name != name || k.Scopes[0].ID != k.DefaultScope {
			return fmt.Errorf("scopes %+v, default %q", k.Scopes, k.DefaultScope)
		}
		return nil
	})
	step(sc, `^Kleia reads a configuration file whose knowledge section is (.+)$`, func(yaml string) error {
		w, err := world()
		if err != nil {
			return err
		}
		_, w.problems = yamlconfig.Parse([]byte("version: 1\nknowledge: " + yaml + "\n"))
		return nil
	})
	step(sc, `^the configuration file holds, in the scope "([^"]+)", the mail of the account "([^"]+)", which the settings no longer declare$`, func(name, account string) error {
		w, err := world()
		if err != nil {
			return err
		}
		// Written before the account was removed: the file is still read,
		// the source is skipped by the pass (E24-3, ADR 0068).
		s := w.store.Current()
		if _, declared := s.Modules["email"].Accounts[account]; declared {
			return fmt.Errorf("the settings declare the account %q", account)
		}
		s.Knowledge.Scopes = slices.Clone(s.Knowledge.Scopes)
		i := slices.IndexFunc(s.Knowledge.Scopes, func(sc ports.KnowledgeScope) bool { return sc.Name == name })
		if i < 0 {
			return fmt.Errorf("no scope %q", name)
		}
		s.Knowledge.Scopes[i].Sources = append(slices.Clone(s.Knowledge.Scopes[i].Sources),
			ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: account})
		if err := w.store.Save(s); err != nil {
			return fmt.Errorf("the file with an email source of a removed account: %w", err)
		}
		return nil
	})
	step(sc, `^the scope "([^"]+)" still holds the mail of the account "([^"]+)"$`, func(ctx context.Context, name, account string) error {
		w, err := world()
		if err != nil {
			return err
		}
		k, err := reload(ctx, w)
		if err != nil {
			return err
		}
		held, ok := scope.Find(k, id(w, name))
		if !ok || !slices.ContainsFunc(held.Sources, func(s ports.KnowledgeScopeSource) bool {
			return s.Kind == ports.KnowledgeEmail && s.Ref == account
		}) {
			return fmt.Errorf("the scope %q holds %+v", name, held.Sources)
		}
		return nil
	})
	step(sc, `^the configuration is read without a problem$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if len(w.problems) != 0 {
			return fmt.Errorf("the file is refused: %v", w.problems)
		}
		return nil
	})
	step(sc, `^the configuration is refused with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(w.problems, func(p string) bool { return strings.Contains(p, code) }) {
			return fmt.Errorf("problems %v, want the code %s", w.problems, code)
		}
		if _, ok := errcode.As(errcode.New(errcode.Code(code))); !ok || !slices.Contains(errcode.Catalogue(), errcode.Code(code)) {
			return fmt.Errorf("%s is not a code of the catalogue", code)
		}
		return nil
	})
}
