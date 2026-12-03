package wails_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// namedOrigins is the origin of the artifacts of the tests: the files of
// these names contaminate, or every file fails to be checked.
type namedOrigins struct {
	contaminating map[string]bool
	err           error
}

func (origins namedOrigins) Contaminating(_ context.Context, path string, _ func() ([]byte, error)) (bool, error) {
	if origins.err != nil {
		return true, origins.err
	}
	return origins.contaminating[filepath.Base(path)], nil
}

// scriptedModels serves one scripted model.
type scriptedModels struct {
	staticModels
	llm ports.LLM
}

func (models scriptedModels) LLM(string, string) (ports.LLM, error) { return models.llm, nil }

// originWorld sends picked files in the in-memory conversations of
// incognito (memstore), through a real session.
type originWorld struct {
	chat    *wails.ChatService
	store   *memstore.Store
	picker  *fakePicker
	folder  string
	changed chan ports.ConversationID
	mu      sync.Mutex
	events  []agent.Event
}

func newOriginWorld(t *testing.T, origins ports.ArtifactOrigins) *originWorld {
	t.Helper()
	world := &originWorld{store: memstore.New(), picker: &fakePicker{}, folder: t.TempDir(), changed: make(chan ports.ConversationID, 4)}
	blobs := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	keeper := attachment.NewKeeper(world.store, blobs, nil)
	llm := llmtest.New(llmtest.Text("Read."), llmtest.Text("Read."))
	sessions, err := session.New(session.Deps{
		Store: world.store, Models: scriptedModels{llm: llm}, Attachments: keeper, Blobs: blobs,
		Changed: func(id ports.ConversationID) { world.changed <- id },
		Sink: func(_ ports.ConversationID, event agent.Event) {
			world.mu.Lock()
			defer world.mu.Unlock()
			world.events = append(world.events, event)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	world.chat = wails.NewChatService(sessions, world.store, keeper, nil, nil,
		wails.WithFilePicker(world.picker, func(string, any) {}), wails.WithArtifactOrigins(origins))
	return world
}

// send picks the file of this name and content and sends it in a new
// conversation; it returns the conversation once saved.
func (world *originWorld) send(t *testing.T, id ports.ConversationID, name, content string) ports.Conversation {
	t.Helper()
	ctx := context.Background()
	if err := world.store.Save(ctx, ports.Conversation{ID: id}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(world.folder, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	world.picker.paths = []string{path}
	results, err := world.chat.PickFiles(ctx, "batch", nil)
	if err != nil || len(results) != 1 || results[0].Attachment == nil {
		t.Fatalf("picking %s: %+v %v", name, results, err)
	}
	attached := results[0].Attachment
	if err := world.chat.Send(ctx, string(id), "Look.", "", []wails.AttachmentRef{{ID: attached.ID, Name: attached.Name}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-world.changed:
	case <-time.After(5 * time.Second):
		t.Fatal("the message was never saved")
	}
	saved, err := world.store.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func (world *originWorld) contaminatedEvents() int {
	world.mu.Lock()
	defer world.mu.Unlock()
	count := 0
	for _, event := range world.events {
		if _, ok := event.(agent.Contaminated); ok {
			count++
		}
	}
	return count
}

// In incognito, the conversation lives in memory: attaching an artifact
// whose reading contaminates marks it all the same, once sent; a file that
// is not one does not.
func TestAttachedArtifactContaminatesTheIncognitoConversation(t *testing.T) {
	world := newOriginWorld(t, namedOrigins{contaminating: map[string]bool{"budget.html": true}})
	if saved := world.send(t, "incognito-1", "notes.txt", "Rent 900"); saved.Contaminated || world.contaminatedEvents() != 0 {
		t.Errorf("a file that is no artifact contaminated %+v", saved)
	}
	saved := world.send(t, "incognito-2", "budget.html", "<h1>Budget</h1>")
	if !saved.Contaminated || world.contaminatedEvents() != 1 {
		t.Errorf("the artifact did not contaminate: %+v, %d events", saved, world.contaminatedEvents())
	}
}

// An origin that cannot be read contaminates.
func TestAttachedFileOfUnreadableOriginContaminates(t *testing.T) {
	world := newOriginWorld(t, namedOrigins{err: errors.New("database locked")})
	if saved := world.send(t, "incognito-1", "budget.html", "<h1>Budget</h1>"); !saved.Contaminated {
		t.Errorf("%+v", saved)
	}
}
