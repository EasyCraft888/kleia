package sqlite

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func TestArtifactRecords(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	// The record of a conversation not saved yet: no foreign key refuses it.
	first := ports.Artifact{
		ID: "a1", Path: "/docs/Kleia/report.html", Kind: ports.ArtifactPage, Conversation: "c1",
		Hash: "abc", Contaminated: true, CreatedAt: when, UpdatedAt: when,
	}
	if err := store.SaveArtifact(ctx, first); err != nil {
		t.Fatal(err)
	}
	got, err := store.Artifact(ctx, "a1")
	got.CreatedAt, got.UpdatedAt = got.CreatedAt.UTC(), got.UpdatedAt.UTC()
	if err != nil || got != first {
		t.Fatalf("Artifact: %+v, %v", got, err)
	}
	// A file made again where a deleted one was: the latest record wins.
	second := first
	second.ID, second.Hash, second.Contaminated, second.UpdatedAt = "a2", "def", false, when.Add(time.Hour)
	if err := store.SaveArtifact(ctx, second); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ArtifactByPath(ctx, first.Path); err != nil || got.ID != "a2" {
		t.Fatalf("ArtifactByPath: %+v, %v", got, err)
	}
	if _, err := store.Artifact(ctx, "none"); !errors.Is(err, ports.ErrArtifactNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	if _, err := store.ArtifactByPath(ctx, "/elsewhere.html"); !errors.Is(err, ports.ErrArtifactNotFound) {
		t.Errorf("unknown path: %v", err)
	}
}

func TestUpdateArtifactChangesTheHashTheMarkAndTheTimeOnly(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	record := ports.Artifact{
		ID: "a1", Path: "/docs/Kleia/report.html", Kind: ports.ArtifactPage, Conversation: "c1",
		Hash: "abc", CreatedAt: when, UpdatedAt: when,
	}
	if err := store.SaveArtifact(ctx, record); err != nil {
		t.Fatal(err)
	}
	changed := record
	changed.Path, changed.Conversation = "/elsewhere.html", "c2"
	changed.Hash, changed.Contaminated, changed.UpdatedAt = "def", true, when.Add(time.Minute)
	if err := store.UpdateArtifact(ctx, changed); err != nil {
		t.Fatal(err)
	}
	got, err := store.Artifact(ctx, "a1")
	if err != nil {
		t.Fatal(err)
	}
	want := record
	want.Hash, want.Contaminated, want.UpdatedAt = "def", true, when.Add(time.Minute)
	got.CreatedAt, got.UpdatedAt = got.CreatedAt.UTC(), got.UpdatedAt.UTC()
	if got != want {
		t.Fatalf("record %+v, want %+v", got, want)
	}
	if err := store.UpdateArtifact(ctx, ports.Artifact{ID: "none"}); !errors.Is(err, ports.ErrArtifactNotFound) {
		t.Errorf("unknown id: %v", err)
	}
}

func TestDeleteRemovesTheConversationsArtifacts(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	conversation := sample()
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	for _, record := range []ports.Artifact{
		{ID: "mine", Path: "/a.html", Kind: ports.ArtifactPage, Conversation: conversation.ID, Hash: "h"},
		{ID: "other", Path: "/b.html", Kind: ports.ArtifactPage, Conversation: "c2", Hash: "h"},
	} {
		if err := store.SaveArtifact(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Delete(ctx, conversation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Artifact(ctx, "mine"); !errors.Is(err, ports.ErrArtifactNotFound) {
		t.Errorf("the deleted conversation's record: %v", err)
	}
	if _, err := store.Artifact(ctx, "other"); err != nil {
		t.Errorf("another conversation's record: %v", err)
	}
}

func TestArtifactHostsAreBoundToTheHash(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	if hosts, err := store.ArtifactHosts(ctx, "h1"); err != nil || hosts == nil || len(hosts) != 0 {
		t.Fatalf("no host: %q, %v", hosts, err)
	}
	for _, host := range []string{"data.example.com", "api.example.org", "data.example.com"} {
		if err := store.ApproveArtifactHost(ctx, "h1", host, when); err != nil {
			t.Fatal(err)
		}
	}
	if hosts, err := store.ArtifactHosts(ctx, "h1"); err != nil || !slices.Equal(hosts, []string{"api.example.org", "data.example.com"}) {
		t.Fatalf("hosts %q, %v", hosts, err)
	}
	if hosts, err := store.ArtifactHosts(ctx, "h2"); err != nil || len(hosts) != 0 {
		t.Fatalf("another page: %q, %v", hosts, err)
	}
	if err := store.RevokeArtifactHost(ctx, "h1", "data.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := store.RevokeArtifactHost(ctx, "h1", "never.example.com"); err != nil {
		t.Fatal(err)
	}
	if hosts, err := store.ArtifactHosts(ctx, "h1"); err != nil || !slices.Equal(hosts, []string{"api.example.org"}) {
		t.Fatalf("after revoking: %q, %v", hosts, err)
	}
	_ = store.Close()
	if _, err := store.ArtifactHosts(ctx, "h1"); err == nil {
		t.Error("a closed store listed hosts")
	}
	if err := store.ApproveArtifactHost(ctx, "h1", "x", when); err == nil {
		t.Error("a closed store approved")
	}
	if err := store.RevokeArtifactHost(ctx, "h1", "x"); err == nil {
		t.Error("a closed store revoked")
	}
}
