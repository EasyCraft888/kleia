package wails_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

func TestFilesPreview(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := wails.NewFilesService(files.Deps{
		Settings:   func() ports.Settings { return ports.Settings{AllowedFolders: []string{dir}} },
		Downloaded: func(string) bool { return true },
	})
	got, err := s.Preview(filepath.Join(dir, "a.txt"))
	want := wails.FilePreview{Path: filepath.Join(dir, "a.txt"), Name: "a.txt", Size: 5, Content: "hello", Downloaded: true}
	if err != nil || got != want {
		t.Fatalf("Preview = %+v, %v", got, err)
	}
}

// An error the preview does not expect stays internal: its text never
// reaches the interface.
func TestFilesPreviewUnexpectedError(t *testing.T) {
	s := wails.NewFilesService(files.Deps{
		Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{""}} },
	})
	_, err := s.Preview("a.txt")
	var sent wails.ErrorPayload
	if jsonErr := json.Unmarshal(wails.MarshalError(err), &sent); jsonErr != nil || sent.Code != "internal" {
		t.Fatalf("error %v sent as %+v", err, sent)
	}
}
