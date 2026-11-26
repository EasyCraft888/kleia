package wails_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type convSettingsFixture struct {
	store     *memstore.Store
	svc       *wails.ConversationSettingsService
	userRules []ports.PermissionRule
	forgotten []ports.ConversationID
}

func newConvSettingsFixture(t *testing.T) *convSettingsFixture {
	t.Helper()
	ctx := context.Background()
	f := &convSettingsFixture{store: memstore.New(), userRules: []ports.PermissionRule{
		{Pattern: "notes.*", Level: ports.LevelAuto}, {Pattern: "email.send", Level: ports.LevelForbidden},
	}}
	if err := f.store.Save(ctx, ports.Conversation{ID: "c1"}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetConversationSettings(ctx, "c1", ports.ConversationSettings{Permissions: f.userRules, Instructions: "terse"}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Save(ctx, ports.Conversation{ID: "old"}); err != nil {
		t.Fatal(err)
	}
	f.svc = wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: f.store,
		Ceiling: func() *policy.Policy {
			p, err := policy.WithDefaults(f.userRules, ports.PermissionRule{Pattern: "core.ask_user", Level: ports.LevelAuto})
			if err != nil {
				t.Fatal(err)
			}
			return p
		},
		Tools:    func() []string { return []string{"core.ask_user", "email.send", "notes.read"} },
		Defaults: func() []ports.PermissionRule { return f.userRules },
		Forget:   func(id ports.ConversationID) { f.forgotten = append(f.forgotten, id) },
	})
	return f
}

func TestConversationSettingsGet(t *testing.T) {
	f := newConvSettingsFixture(t)
	v, err := f.svc.Get(context.Background(), "c1")
	want := wails.ConversationSettingsView{
		Permissions:  []wails.PermissionView{{Pattern: "notes.*", Level: "auto"}, {Pattern: "email.send", Level: "forbidden"}},
		Instructions: "terse", Custom: true,
	}
	if err != nil || !reflect.DeepEqual(v, want) {
		t.Fatalf("got %+v, %v", v, err)
	}
	if v, err := f.svc.Get(context.Background(), "old"); err != nil || v.Custom || len(v.Permissions) != 0 {
		t.Fatalf("without settings: %+v, %v", v, err)
	}
}

func TestConversationSettingsSetPermissionsKeepsTheInstructions(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	err := f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: " notes.* ", Level: "confirm"}, {Pattern: "email.send", Level: "forbidden"}})
	if err != nil {
		t.Fatal(err)
	}
	set, _, _ := f.store.ConversationSettings(ctx, "c1")
	if set.Instructions != "terse" || set.Permissions[0] != (ports.PermissionRule{Pattern: "notes.*", Level: ports.LevelConfirm}) {
		t.Fatalf("saved %+v", set)
	}
	if !reflect.DeepEqual(f.forgotten, []ports.ConversationID{"c1"}) {
		t.Errorf("grants forgotten for %v", f.forgotten)
	}
}

func TestConversationSettingsRefusesALooserRule(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	err := f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: "email.*", Level: "auto"}})
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.SettingsAboveCeiling || coded.Params["pattern"] != "email.*" || coded.Params["tool"] != "email.send" {
		t.Fatalf("got %v", err)
	}
	err = f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: "x*y", Level: "auto"}})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidPattern {
		t.Fatalf("invalid: %v", err)
	}
	set, _, _ := f.store.ConversationSettings(ctx, "c1")
	if len(set.Permissions) != 2 || len(f.forgotten) != 0 {
		t.Errorf("a refused save changed something: %+v, forgotten %v", set, f.forgotten)
	}
}

func TestConversationSettingsResetAndInstructions(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	if err := f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: "*", Level: "forbidden"}}); err != nil {
		t.Fatal(err)
	}
	f.userRules = append(f.userRules, ports.PermissionRule{Pattern: "web.*", Level: ports.LevelAuto})
	if err := f.svc.ResetPermissions(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetInstructions(ctx, "c1", "formal"); err != nil {
		t.Fatal(err)
	}
	set, found, _ := f.store.ConversationSettings(ctx, "c1")
	if !found || !reflect.DeepEqual(set.Permissions, f.userRules) || set.Instructions != "formal" {
		t.Fatalf("saved %+v", set)
	}
	if len(f.forgotten) != 2 {
		t.Errorf("forgotten %v, want one per permissions save", f.forgotten)
	}
}

func TestConversationSettingsUnknownConversation(t *testing.T) {
	f := newConvSettingsFixture(t)
	err := f.svc.SetInstructions(context.Background(), "nope", "x")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ConversationNotFound {
		t.Fatalf("got %v", err)
	}
	if err := f.svc.ResetPermissions(context.Background(), "nope"); err == nil || len(f.forgotten) != 0 {
		t.Fatalf("reset of an unknown conversation forgot grants: %v", f.forgotten)
	}
}

type failingSettings struct{ err error }

func (s failingSettings) ConversationSettings(context.Context, ports.ConversationID) (ports.ConversationSettings, bool, error) {
	return ports.ConversationSettings{}, false, s.err
}

func (s failingSettings) SetConversationSettings(context.Context, ports.ConversationID, ports.ConversationSettings) error {
	return s.err
}

func TestConversationSettingsStoreFailureIsCoded(t *testing.T) {
	svc := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{Store: failingSettings{errors.New("disk")}})
	if _, err := svc.Get(context.Background(), "c1"); err == nil {
		t.Fatal("no error")
	} else if coded, ok := errcode.As(err); !ok || coded.Code != errcode.Internal {
		t.Fatalf("got %v", err)
	}
	if err := svc.SetInstructions(context.Background(), "c1", "x"); err == nil {
		t.Fatal("no error")
	}
}
