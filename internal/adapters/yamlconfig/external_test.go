package yamlconfig_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestFirstStartWithFileIsNotAppliedSilently(t *testing.T) {
	store := write(t, valid)
	s, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Providers) != 0 || len(s.Permissions) != 0 {
		t.Fatalf("fichier appliqué sans confirmation : %+v", s)
	}
	change, ok := store.Pending()
	if !ok || !change.External || !strings.Contains(change.Diff, "+ default_model: claude-opus-5-5") || len(change.Current.Providers) != 2 {
		t.Fatalf("modification en attente = %+v", change)
	}
	applied, err := store.Approve()
	if err != nil || len(applied.Providers) != 2 {
		t.Fatalf("après confirmation : %+v, %v", applied, err)
	}
	// Redémarrage : plus rien en attente.
	again := yamlconfig.New(store.Path())
	if s, _ := again.Load(context.Background()); len(s.Providers) != 2 {
		t.Errorf("configuration approuvée perdue : %+v", s)
	}
	if _, ok := again.Pending(); ok {
		t.Error("modification déjà approuvée encore en attente")
	}
}

func TestExternalEditAfterSave(t *testing.T) {
	store := write(t, "")
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	settings := yamlconfig.Defaults()
	settings.Permissions = []ports.PermissionRule{{Pattern: "files.delete", Level: ports.LevelConfirm}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(store.Path())

	// Un autre programme rend la suppression automatique.
	edited := strings.Replace(string(saved), "level: confirm", "level: auto", 1)
	if err := os.WriteFile(store.Path(), []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	restarted := yamlconfig.New(store.Path())
	s, err := restarted.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.Permissions[0].Level != ports.LevelConfirm {
		t.Fatal("modification externe appliquée en silence")
	}
	change, ok := restarted.Pending()
	if !ok || !strings.Contains(change.Diff, "-       level: confirm") || !strings.Contains(change.Diff, "+       level: auto") {
		t.Fatalf("différences = %q", change.Diff)
	}
	if err := restarted.Reject(); err != nil {
		t.Fatal(err)
	}
	if restored, _ := os.ReadFile(store.Path()); string(restored) != string(saved) {
		t.Error("le fichier n'a pas repris la version approuvée")
	}
	if _, err := restarted.Approve(); !errors.Is(err, yamlconfig.ErrNoPendingChange) {
		t.Errorf("Approve après Reject : %v", err)
	}
}

func TestInvalidExternalEditKeepsApprovedSettings(t *testing.T) {
	store := write(t, valid)
	loadApproved(t, store)
	if err := os.WriteFile(store.Path(), []byte("providers: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	restarted := yamlconfig.New(store.Path())
	s, err := restarted.Load(context.Background())
	if err != nil || s.SafeMode || len(s.Providers) != 2 {
		t.Fatalf("la version approuvée doit rester en vigueur : %+v, %v", s, err)
	}
	change, _ := restarted.Pending()
	if len(change.Problems) == 0 {
		t.Fatal("problèmes non signalés")
	}
	var invalid *yamlconfig.InvalidError
	if _, err := restarted.Approve(); !errors.As(err, &invalid) {
		t.Errorf("modification invalide appliquée : %v", err)
	}
}

func TestWatchReportsRuntimeEdits(t *testing.T) {
	store := write(t, valid)
	loadApproved(t, store)
	store.SetPollInterval(10 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes, err := store.Watch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path(), []byte(valid+"\nallowed_folders: [/]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-changes:
		if !c.External || len(c.Problems) == 0 && !strings.Contains(c.Diff, "+ ") {
			t.Errorf("changement = %+v", c)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("modification non détectée")
	}
	if store.Current().AllowedFolders[0] != "~/Documents" {
		t.Error("modification appliquée sans confirmation")
	}
}

func TestSaveRoundTrip(t *testing.T) {
	store := write(t, valid)
	s := loadApproved(t, store)
	s.DefaultModel = "claude-sonnet-5-5"
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	restarted := yamlconfig.New(store.Path())
	got, err := restarted.Load(context.Background())
	if err != nil || got.DefaultModel != "claude-sonnet-5-5" || len(got.Providers) != 2 || string(got.Modules["files"].Config) != `{"max_size":10}` {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, ok := restarted.Pending(); ok {
		t.Error("une modification faite par l'application ne doit pas être en attente")
	}
	bad := s
	bad.Permissions = []ports.PermissionRule{{Pattern: "x*", Level: "auto"}}
	if err := store.Save(bad); err == nil {
		t.Error("configuration invalide enregistrée")
	}
}

func TestDiff(t *testing.T) {
	d := yamlconfig.Diff("a\nb\nc\n", "a\nB\nc\nd\n")
	if d != "  a\n- b\n+ B\n  c\n+ d\n" {
		t.Errorf("diff = %q", d)
	}
	if yamlconfig.Diff("x\n", "x\n") != "" {
		t.Error("diff de deux textes identiques non vide")
	}
}
