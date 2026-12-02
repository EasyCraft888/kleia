package wails_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeDrops struct{ listen func(wails.FileDrop) }

func (fake *fakeDrops) OnFilesDropped(listen func(wails.FileDrop)) { fake.listen = listen }

func droppingChat(t *testing.T) (*wails.ChatService, *fakeDrops, *[]wails.Dropped) {
	t.Helper()
	blobs := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	keeper := attachment.NewKeeper(nil, blobs, func() ports.AttachmentLimits { return ports.AttachmentLimits{} })
	drops := &fakeDrops{}
	var told []wails.Dropped
	service := wails.NewChatService(nil, nil, keeper, nil, nil, wails.WithFileDrops(drops, func(name string, data any) {
		if dropped, ok := data.(wails.Dropped); ok && name == wails.DroppedEvent {
			told = append(told, dropped)
		}
	}))
	return service, drops, &told
}

// The oldest drop no composer claimed is forgotten past the bound; a drop
// with no file tells nothing.
func TestDropsUnclaimedAreBounded(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "photo.png")
	if err := os.WriteFile(path, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	service, drops, told := droppingChat(t)
	drops.listen(wails.FileDrop{Target: wails.DropTargetChat})
	if len(*told) != 0 {
		t.Fatalf("empty drop told %+v", *told)
	}
	for range 9 {
		drops.listen(wails.FileDrop{Paths: []string{path}, Target: wails.DropTargetChat})
	}
	if len(*told) != 9 || (*told)[0].Drop == (*told)[1].Drop {
		t.Fatalf("told %+v", *told)
	}
	ctx := context.Background()
	if results, err := service.AttachDropped(ctx, (*told)[0].Drop, nil); err != nil || len(results) != 0 {
		t.Errorf("forgotten drop: %+v, %v", results, err)
	}
	for i := 1; i < 9; i++ {
		results, err := service.AttachDropped(ctx, (*told)[i].Drop, nil)
		if err != nil || len(results) != 1 || results[0].Attachment == nil {
			t.Errorf("drop %s: %+v, %v", strconv.Itoa(i), results, err)
		}
	}
}
