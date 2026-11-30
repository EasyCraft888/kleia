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
	settings, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.Providers) != 0 || len(settings.Permissions) != 0 {
		t.Fatalf("file applied without confirmation: %+v", settings)
	}
	change, ok := store.Pending()
	if !ok || !change.External || !strings.Contains(change.Diff, "+ default_model: claude-opus-5-5") || len(change.Current.Providers) != 2 {
		t.Fatalf("modification en attente = %+v", change)
	}
	applied, err := store.Approve()
	if err != nil || len(applied.Providers) != 2 {
		t.Fatalf("after confirmation: %+v, %v", applied, err)
	}
	// Restart: nothing pending anymore.
	again := yamlconfig.New(store.Path())
	if settings, _ := again.Load(context.Background()); len(settings.Providers) != 2 {
		t.Errorf("approved configuration lost: %+v", settings)
	}
	if _, ok := again.Pending(); ok {
		t.Error("already approved change still pending")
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

	// Another program makes the deletion automatic.
	edited := strings.Replace(string(saved), "level: confirm", "level: auto", 1)
	if err := os.WriteFile(store.Path(), []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	restarted := yamlconfig.New(store.Path())
	reloaded, err := restarted.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Permissions[0].Level != ports.LevelConfirm {
		t.Fatal("external change applied silently")
	}
	change, ok := restarted.Pending()
	if !ok || !strings.Contains(change.Diff, "-       level: confirm") || !strings.Contains(change.Diff, "+       level: auto") {
		t.Fatalf("differences = %q", change.Diff)
	}
	if err := restarted.Reject(); err != nil {
		t.Fatal(err)
	}
	if restored, _ := os.ReadFile(store.Path()); string(restored) != string(saved) {
		t.Error("the file did not go back to the approved version")
	}
	if _, err := restarted.Approve(); !errors.Is(err, yamlconfig.ErrNoPendingChange) {
		t.Errorf("Approve after Reject: %v", err)
	}
}

func TestInvalidExternalEditKeepsApprovedSettings(t *testing.T) {
	store := write(t, valid)
	loadApproved(t, store)
	if err := os.WriteFile(store.Path(), []byte("providers: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	restarted := yamlconfig.New(store.Path())
	settings, err := restarted.Load(context.Background())
	if err != nil || settings.SafeMode || len(settings.Providers) != 2 {
		t.Fatalf("the approved version must stay in force: %+v, %v", settings, err)
	}
	change, _ := restarted.Pending()
	if len(change.Problems) == 0 {
		t.Fatal("problems not reported")
	}
	var invalid *yamlconfig.InvalidError
	if _, err := restarted.Approve(); !errors.As(err, &invalid) {
		t.Errorf("invalid change applied: %v", err)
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
	case change := <-changes:
		if !change.External || len(change.Problems) == 0 && !strings.Contains(change.Diff, "+ ") {
			t.Errorf("changement = %+v", change)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("change not detected")
	}
	if store.Current().AllowedFolders[0] != "~/Documents" {
		t.Error("change applied without confirmation")
	}
}

func TestSaveRoundTrip(t *testing.T) {
	store := write(t, valid)
	settings := loadApproved(t, store)
	settings.DefaultModel = "claude-sonnet-5-5"
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	restarted := yamlconfig.New(store.Path())
	got, err := restarted.Load(context.Background())
	if err != nil || got.DefaultModel != "claude-sonnet-5-5" || len(got.Providers) != 2 || string(got.Modules["files"].Config) != `{"max_size":10}` {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, ok := restarted.Pending(); ok {
		t.Error("a change made by the application must not be pending")
	}
	bad := settings
	bad.Permissions = []ports.PermissionRule{{Pattern: "x*", Level: "auto"}}
	if err := store.Save(bad); err == nil {
		t.Error("invalid configuration saved")
	}
}

func TestDiff(t *testing.T) {
	diff := yamlconfig.Diff("a\nb\nc\n", "a\nB\nc\nd\n")
	if diff != "  a\n- b\n+ B\n  c\n+ d\n" {
		t.Errorf("diff = %q", diff)
	}
	if yamlconfig.Diff("x\n", "x\n") != "" {
		t.Error("diff of two identical texts is not empty")
	}
}
