package wails_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

func TestFilesPreview(t *testing.T) {
	directory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "a.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := wails.NewFilesService(files.Deps{
		Settings:   func() ports.Settings { return ports.Settings{AllowedFolders: []string{directory}} },
		Downloaded: func(string) bool { return true },
	}, nil)
	got, err := service.Preview(filepath.Join(directory, "a.txt"))
	want := wails.FilePreview{Path: filepath.Join(directory, "a.txt"), Name: "a.txt", Size: 5, Content: "hello", Downloaded: true}
	if err != nil || got != want {
		t.Fatalf("Preview = %+v, %v", got, err)
	}
}

// An error the preview does not expect stays internal: its text never
// reaches the interface.
func TestFilesPreviewUnexpectedError(t *testing.T) {
	service := wails.NewFilesService(files.Deps{
		Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{""}} },
	}, nil)
	_, err := service.Preview("a.txt")
	var sent wails.ErrorPayload
	if jsonErr := json.Unmarshal(wails.MarshalError(err), &sent); jsonErr != nil || sent.Code != "internal" {
		t.Fatalf("error %v sent as %+v", err, sent)
	}
}

func TestConversationFiles(t *testing.T) {
	ctx := context.Background()
	directory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "a.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	date := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	data, _ := json.Marshal(files.CreateResult{Path: path, Size: 5})
	conversation := ports.Conversation{ID: "c1", CreatedAt: date, UpdatedAt: date, Messages: []ports.Message{
		{Role: ports.RoleUser, At: date, Parts: []ports.Part{
			ports.TextPart{Text: "hi"},
			ports.AttachmentPart{ID: "x", Name: "x.pdf", MediaType: "application/pdf", Size: 10, Kind: ports.AttachmentPDF},
		}},
		{Role: ports.RoleAssistant, At: date, Parts: []ports.Part{ports.ToolCallPart{ID: "t1", Name: files.CreateName, Args: json.RawMessage(`{"path":"a.txt"}`)}}},
		{Role: ports.RoleTool, At: date, Parts: []ports.Part{ports.ToolResultPart{CallID: "t1", Content: "ok", Data: data}}},
	}}
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	service := wails.NewFilesService(files.Deps{
		Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{directory}} },
	}, store)
	got, err := service.ConversationFiles(ctx, "c1")
	want := wails.ConversationFiles{
		Files:       []wails.ConversationFile{{Path: path, Exists: true, At: date.Local().Format(time.RFC3339)}},
		Attachments: []wails.ConversationAttachment{{ID: "x", Name: "x.pdf", Type: "application/pdf", Size: 10}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ConversationFiles = %+v, %v", got, err)
	}

	for _, service := range []*wails.FilesService{service, wails.NewFilesService(files.Deps{}, nil)} {
		_, err = service.ConversationFiles(ctx, "nope")
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ConversationNotFound || coded.Params["id"] != "nope" {
			t.Fatalf("unknown conversation: %v", err)
		}
	}
}
