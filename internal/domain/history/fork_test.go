package history_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// answered saves, in the store of the current conversation, an exchange
// whose answer opens at index 1, and returns the conversation.
func answered(t *testing.T, settingsWorld *settingsWorld) ports.ConversationID {
	t.Helper()
	ctx := context.Background()
	id, err := settingsWorld.h.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := settingsWorld.h.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	saved.Title, saved.Contaminated = "Trip", true
	saved.Messages = []ports.Message{
		conversation.UserMessage("Plan a trip"),
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Lisbon."}}},
		conversation.UserMessage("Add Porto"),
	}
	if err := settingsWorld.h.Save(ctx, saved); err != nil {
		t.Fatal(err)
	}
	return id
}

// A fork of a normal conversation is saved in the database with a copy of
// its source's settings, and leaves the current conversation as it is.
func TestForkCopiesIntoTheSourceStore(t *testing.T) {
	ctx := context.Background()
	settingsWorld := newSettingsWorld(t)
	source := answered(t, settingsWorld)
	own := ports.ConversationSettings{
		Permissions:        []ports.PermissionRule{{Pattern: "email.send", Level: ports.LevelForbidden}},
		ContaminatedGrants: []ports.Grant{{Tool: "web.fetch"}},
		Instructions:       "Answer in Portuguese.", Scope: "travel",
	}
	settingsWorld.disk.m[source] = own
	forked, err := settingsWorld.h.Fork(ctx, source, 1, "Trip (fork)")
	if err != nil {
		t.Fatal(err)
	}
	if forked.Title != "Trip (fork)" || !forked.Contaminated || forked.Incognito || forked.UpdatedAt.IsZero() {
		t.Fatalf("summary = %+v", forked)
	}
	copyID := forked.ID
	copied, err := settingsWorld.world.disk.Load(ctx, copyID)
	if err != nil || copied.Title != "Trip (fork)" || len(copied.Messages) != 2 || !copied.Contaminated {
		t.Fatalf("copy = %+v, %v", copied, err)
	}
	if settingsWorld.h.IsIncognito(copyID) || has(settingsWorld.world.mem, copyID) {
		t.Fatal("the fork of a normal conversation belongs to the database")
	}
	if !reflect.DeepEqual(settingsWorld.disk.m[copyID], own) {
		t.Fatalf("copied settings = %+v, expected %+v", settingsWorld.disk.m[copyID], own)
	}
	own.Permissions[0].Level = ports.LevelAuto
	if settingsWorld.disk.m[copyID].Permissions[0].Level != ports.LevelForbidden {
		t.Fatal("the fork shares its settings with the source")
	}
	if settingsWorld.h.Current() != source {
		t.Fatalf("current = %s, expected the source %s", settingsWorld.h.Current(), source)
	}
}

// A fork of an incognito conversation held in memory stays in memory, with
// its settings.
func TestForkOfAnIncognitoConversationStaysInMemory(t *testing.T) {
	ctx := context.Background()
	settingsWorld := newSettingsWorld(t)
	if err := settingsWorld.h.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	source := answered(t, settingsWorld)
	forked, err := settingsWorld.h.Fork(ctx, source, 1, "Secret (fork)")
	if err != nil {
		t.Fatal(err)
	}
	copyID := forked.ID
	if !settingsWorld.h.IsIncognito(copyID) || !has(settingsWorld.world.mem, copyID) || has(settingsWorld.world.disk, copyID) {
		t.Fatal("the fork of an incognito conversation belongs to memory")
	}
	if _, found := settingsWorld.mem.m[copyID]; !found {
		t.Fatal("the fork's settings belong to memory")
	}
	if _, found := settingsWorld.disk.m[copyID]; found {
		t.Fatal("an incognito fork's settings never reach the database")
	}
}

// A source without settings of its own gives a fork without them: both
// follow the user's current defaults.
func TestForkOfASourceWithoutSettings(t *testing.T) {
	ctx := context.Background()
	settingsWorld := newSettingsWorld(t)
	_ = settingsWorld.h.Save(ctx, ports.Conversation{ID: "old", Messages: []ports.Message{
		conversation.UserMessage("Plan a trip"),
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Lisbon."}}},
	}})
	forked, err := settingsWorld.h.Fork(ctx, "old", 1, "Old (fork)")
	if err != nil {
		t.Fatal(err)
	}
	if _, found := settingsWorld.disk.m[forked.ID]; found {
		t.Fatal("the fork got settings its source has not")
	}
}

// A fork whose settings cannot be saved is undone: no copy is left.
func TestForkUndoneWhenItsSettingsCannotBeSaved(t *testing.T) {
	ctx := context.Background()
	settingsWorld := newSettingsWorld(t)
	source := answered(t, settingsWorld)
	before := len(settingsWorld.world.disk.convs)
	settingsWorld.disk.err = errors.New("disk full")
	if _, err := settingsWorld.h.Fork(ctx, source, 1, "Trip (fork)"); err == nil {
		t.Fatal("the fork succeeded")
	}
	if len(settingsWorld.world.disk.convs) != before {
		t.Fatalf("%d conversations, expected %d: the copy was left", len(settingsWorld.world.disk.convs), before)
	}
}

// The same, in memory: the copy is forgotten and not marked incognito.
func TestForkInMemoryUndoneWhenItsSettingsCannotBeSaved(t *testing.T) {
	ctx := context.Background()
	settingsWorld := newSettingsWorld(t)
	_ = settingsWorld.h.Activate(ctx)
	source := answered(t, settingsWorld)
	before := len(settingsWorld.world.mem.convs)
	settingsWorld.mem.err = errors.New("no memory")
	if _, err := settingsWorld.h.Fork(ctx, source, 1, "Secret (fork)"); err == nil {
		t.Fatal("the fork succeeded")
	}
	if len(settingsWorld.world.mem.convs) != before || settingsWorld.h.IsIncognito("c2") {
		t.Fatal("the in-memory copy was left")
	}
}

// Only a final answer can be forked from, and nothing is saved otherwise.
func TestForkRefusesAnotherPoint(t *testing.T) {
	ctx := context.Background()
	settingsWorld := newSettingsWorld(t)
	source := answered(t, settingsWorld)
	before := len(settingsWorld.world.disk.convs)
	for _, index := range []int{0, 2, -1, 3} {
		_, err := settingsWorld.h.Fork(ctx, source, index, "Trip (fork)")
		var coded *errcode.Error
		if !errors.As(err, &coded) || coded.Code != errcode.CommandInvalidArguments {
			t.Errorf("index %d: err = %v, expected command.invalid_arguments", index, err)
		}
	}
	if len(settingsWorld.world.disk.convs) != before {
		t.Fatal("a refused fork saved a conversation")
	}
}

// A discarded incognito conversation, or an unknown one, cannot be forked.
func TestForkOfAGoneConversation(t *testing.T) {
	ctx := context.Background()
	settingsWorld := newSettingsWorld(t)
	_ = settingsWorld.h.Activate(ctx)
	source := answered(t, settingsWorld)
	_ = settingsWorld.h.Deactivate(ctx)
	if _, err := settingsWorld.h.Fork(ctx, source, 1, "x"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("discarded: err = %v", err)
	}
	if _, err := settingsWorld.h.Fork(ctx, "unknown", 1, "x"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("unknown: err = %v", err)
	}
}

// Without settings stores (no defaults), a fork copies no settings.
func TestForkWithoutSettingsStores(t *testing.T) {
	ctx := context.Background()
	plain := newWorld(t)
	_ = plain.h.Save(ctx, ports.Conversation{ID: "old", Messages: []ports.Message{
		conversation.UserMessage("Plan a trip"),
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Lisbon."}}},
	}})
	forked, err := plain.h.Fork(ctx, "old", 1, "Old (fork)")
	if err != nil || !has(plain.disk, forked.ID) {
		t.Fatalf("fork = %+v, %v", forked, err)
	}
}
