package history_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/ports"
)

// settingsStore is a settings store that accepts any conversation, or fails
// every write with err.
type settingsStore struct {
	m   map[ports.ConversationID]ports.ConversationSettings
	err error
	mu  *sync.Mutex // optional, for concurrent tests
}

func (s *settingsStore) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func newSettingsStore() *settingsStore {
	return &settingsStore{m: map[ports.ConversationID]ports.ConversationSettings{}}
}

func (s *settingsStore) ConversationSettings(_ context.Context, id ports.ConversationID) (ports.ConversationSettings, bool, error) {
	defer s.lock()()
	set, ok := s.m[id]
	return set, ok, nil
}

func (s *settingsStore) SetConversationSettings(_ context.Context, id ports.ConversationID, set ports.ConversationSettings) error {
	defer s.lock()()
	if s.err != nil {
		return s.err
	}
	s.m[id] = set
	return nil
}

type settingsWorld struct {
	*world
	rules     []ports.PermissionRule // the user's current rules
	disk, mem *settingsStore
	// defaults are the grants saved to the user's settings (ADR 0079).
	defaults []ports.Grant
}

func newSettingsWorld(t *testing.T) *settingsWorld {
	t.Helper()
	w := &settingsWorld{
		world: &world{disk: newFake(), mem: newFake()},
		rules: []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelConfirm}},
		disk:  newSettingsStore(), mem: newSettingsStore(),
	}
	w.settings.Incognito = ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}
	n := 0
	h, err := history.New(history.Deps{
		Persisted: w.world.disk, Memory: w.world.mem,
		Mode:  incognito.New(func() ports.Settings { return w.settings }),
		NewID: func() ports.ConversationID { n++; return ports.ConversationID(fmt.Sprintf("c%d", n)) },
		// Returns the user's slice itself: History must clone it.
		Defaults:          func() ports.ConversationSettings { return ports.ConversationSettings{Permissions: w.rules} },
		PersistedSettings: w.disk, MemorySettings: w.mem,
		SaveDefaultGrant: func(_ context.Context, g ports.Grant) error {
			w.defaults = append(w.defaults, g)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.h = h
	return w
}

func TestNewRequiresSettingsStoresWithDefaults(t *testing.T) {
	_, err := history.New(history.Deps{
		Persisted: newFake(), Memory: newFake(), Mode: incognito.New(func() ports.Settings { return ports.Settings{} }),
		Defaults: func() ports.ConversationSettings { return ports.ConversationSettings{} },
	})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestNewConversationGetsACloneOfTheDefaults(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	id, err := w.h.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	w.rules[0].Level = ports.LevelAuto // the user's rules change in place
	set, found, err := w.h.Settings().ConversationSettings(ctx, id)
	if err != nil || !found || len(set.Permissions) != 1 || set.Permissions[0].Level != ports.LevelConfirm {
		t.Fatalf("settings = %+v, %v, %v", set, found, err)
	}
	if _, ok := w.mem.m[id]; ok {
		t.Fatal("a normal conversation's settings belong to the database")
	}
}

func TestReusedEmptyConversationTakesTheCurrentDefaults(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	id, _ := w.h.Open(ctx)
	w.rules = []ports.PermissionRule{{Pattern: "*", Level: ports.LevelForbidden}}
	again, err := w.h.Open(ctx)
	if err != nil || again != id {
		t.Fatalf("reopen = %s, %v", again, err)
	}
	if got := w.disk.m[id].Permissions; len(got) != 1 || got[0].Pattern != "*" {
		t.Fatalf("copy = %+v", got)
	}
	w.disk.err = errors.New("disk full")
	if _, err := w.h.Open(ctx); err == nil {
		t.Fatal("a failed copy must fail the open")
	}
}

func TestOldConversationReadsTheCurrentDefaults(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	// Saved before E26: a conversation with no settings.
	_ = w.h.Save(ctx, ports.Conversation{ID: "old"})
	w.rules = []ports.PermissionRule{{Pattern: "email.send", Level: ports.LevelForbidden}}
	set, found, err := w.h.Settings().ConversationSettings(ctx, "old")
	if err != nil || found || len(set.Permissions) != 1 || set.Permissions[0].Pattern != "email.send" {
		t.Fatalf("settings = %+v, %v, %v", set, found, err)
	}
	set.Permissions[0].Level = ports.LevelAuto
	if w.rules[0].Level != ports.LevelForbidden {
		t.Fatal("the defaults read must be a copy")
	}
}

func TestIncognitoSettingsStayInMemory(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	_ = w.h.Activate(ctx)
	secret := w.h.Current()
	if _, ok := w.mem.m[secret]; !ok {
		t.Fatal("the incognito copy belongs to memory")
	}
	store := w.h.Settings()
	if err := store.SetConversationSettings(ctx, secret, ports.ConversationSettings{Instructions: "terse"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.disk.m[secret]; ok || w.mem.m[secret].Instructions != "terse" {
		t.Fatalf("disk %v, memory %v", w.disk.m, w.mem.m)
	}
	// Incognito off: the conversation is discarded, and so are its settings.
	_ = w.h.Deactivate(ctx)
	if _, _, err := store.ConversationSettings(ctx, secret); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("discarded read: %v", err)
	}
	if err := store.SetConversationSettings(ctx, secret, ports.ConversationSettings{}); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("discarded write: %v", err)
	}
}

func TestFailedCopyUndoesTheConversation(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	w.disk.err = errors.New("disk full")
	if _, err := w.h.Open(ctx); err == nil {
		t.Fatal("expected an error")
	}
	if len(w.world.disk.convs) != 0 || w.h.Current() != "" {
		t.Fatal("the conversation without its copy must be undone")
	}
}

func TestSettingsWithoutDefaults(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	id, _ := w.h.Open(ctx)
	set, found, err := w.h.Settings().ConversationSettings(ctx, id)
	if err != nil || found || set.Permissions != nil {
		t.Fatalf("settings = %+v, %v, %v", set, found, err)
	}
}

func TestSetSettingsWithoutStore(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	id, _ := w.h.Open(ctx)
	if err := w.h.Settings().SetConversationSettings(ctx, id, ports.ConversationSettings{}); err == nil {
		t.Fatal("expected an error")
	}
}

// Permissions are what the security core reads: the conversation's own
// rules, none for a conversation without settings (it follows the user's
// current rules), an error for a discarded one.
func TestPermissionsAreTheConversationsOwnRules(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	id, err := w.h.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	perms := w.h.Permissions()
	rules, found, err := perms.Rules(ctx, id)
	if err != nil || !found || len(rules) != 1 || rules[0].Pattern != "files.*" {
		t.Fatalf("rules %v, found %v, %v", rules, found, err)
	}
	if rules, found, err := perms.Rules(ctx, "before-e26"); err != nil || found || rules != nil {
		t.Fatalf("without settings: %v, %v, %v", rules, found, err)
	}
	_ = w.h.Activate(ctx)
	secret := w.h.Current()
	_ = w.h.Deactivate(ctx)
	if _, _, err := perms.Rules(ctx, secret); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("discarded: %v", err)
	}
}

// A rule granted from a permission request (ADR 0079) joins the
// conversation's rules; one without settings first gets the copy of the
// user's rules.
func TestGrantRuleSavesInTheConversationSettings(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	_ = w.h.Save(ctx, ports.Conversation{ID: "old"})
	within := &ports.Constraints{Folders: []string{"/home/me/Projects"}, Outside: ports.LevelConfirm}
	if err := w.h.Grants().GrantRule(ctx, "old", ports.PermissionRule{Pattern: "files.write", Level: ports.LevelAuto, Constraints: within}); err != nil {
		t.Fatal(err)
	}
	got := w.disk.m["old"].Permissions
	if len(got) != 2 || got[0].Pattern != "files.*" || got[1].Pattern != "files.write" || !reflect.DeepEqual(got[1].Constraints, within) {
		t.Fatalf("rules = %+v", got)
	}
	w.disk.err = errors.New("disk full")
	if err := w.h.Grants().GrantRule(ctx, "old", ports.PermissionRule{Pattern: "files.read", Level: ports.LevelAuto}); err == nil {
		t.Fatal("a failed write must fail the grant")
	}
}

// Grants and the user's changes are serialised: none loses the other's.
func TestGrantRulesDoNotLoseEachOther(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	w.disk.mu = &sync.Mutex{}
	_ = w.h.Save(ctx, ports.Conversation{ID: "c"})
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = w.h.Grants().GrantRule(ctx, "c", ports.PermissionRule{Pattern: fmt.Sprintf("notes.t%d", i), Level: ports.LevelAuto})
		}()
	}
	wg.Wait()
	set, _, _ := w.h.Settings().ConversationSettings(ctx, "c")
	if len(set.Permissions) != 21 {
		t.Fatalf("%d rules, expected 21", len(set.Permissions))
	}
}

// A dedicated grant of contaminated conversations (ADR 0079) is saved in
// the conversation's settings or handed to the user's defaults.
func TestGrantContaminatedSavesWhereTheUserChose(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	_ = w.h.Save(ctx, ports.Conversation{ID: "old"})
	perms := w.h.Permissions()
	if g, err := perms.ContaminatedGrants(ctx, "old"); err != nil || g != nil {
		t.Fatalf("without settings: %+v, %v", g, err)
	}
	grants := w.h.Grants()
	if err := grants.GrantContaminated(ctx, "old", ports.Grant{Tool: "email.send"}, ports.ScopeConversation); err != nil {
		t.Fatal(err)
	}
	if got := w.disk.m["old"]; len(got.ContaminatedGrants) != 1 || len(got.Permissions) != 1 {
		t.Fatalf("settings = %+v", got)
	}
	if g, err := perms.ContaminatedGrants(ctx, "old"); err != nil || len(g) != 1 || g[0].Tool != "email.send" {
		t.Fatalf("read back: %+v, %v", g, err)
	}
	if err := grants.GrantContaminated(ctx, "old", ports.Grant{Tool: "files.write"}, ports.ScopeDefaults); err != nil || len(w.defaults) != 1 {
		t.Fatalf("defaults: %v %+v", err, w.defaults)
	}
	if err := grants.GrantContaminated(ctx, "old", ports.Grant{Tool: "files.write"}, ports.ScopeSession); err == nil {
		t.Fatal("a session scope saved a grant")
	}
}

func TestGrantContaminatedToDefaultsWithoutSaver(t *testing.T) {
	h, err := history.New(history.Deps{Persisted: newFake(), Memory: newFake(),
		Mode: incognito.New(func() ports.Settings { return ports.Settings{} })})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Grants().GrantContaminated(context.Background(), "c", ports.Grant{Tool: "a.b"}, ports.ScopeDefaults); err == nil {
		t.Fatal("saved without a saver")
	}
}

// An incognito conversation's grants stay in its memory store: one for the
// user's defaults is refused (ADR 0036, ADR 0079).
func TestIncognitoGrantsStayInMemory(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	_ = w.h.Activate(ctx)
	secret := w.h.Current()
	grants := w.h.Grants()
	if err := grants.GrantContaminated(ctx, secret, ports.Grant{Tool: "files.write"}, ports.ScopeDefaults); err == nil || len(w.defaults) != 0 {
		t.Fatalf("defaults: %v %+v", err, w.defaults)
	}
	if err := grants.GrantContaminated(ctx, secret, ports.Grant{Tool: "files.write"}, ports.ScopeConversation); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.disk.m[secret]; ok || len(w.mem.m[secret].ContaminatedGrants) != 1 {
		t.Fatalf("disk %v, memory %v", w.disk.m, w.mem.m)
	}
}
