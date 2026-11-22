package wails_test

import (
	"context"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// A text over the text budget of the settings says so when it is
// registered; a text within it, or another kind, does not.
func TestRegisteredTextOverflow(t *testing.T) {
	svc, _ := chatWithAttachments(t, ports.AttachmentLimits{MaxTextBytes: 1024})
	ctx := context.Background()
	info, err := svc.AttachBytes(ctx, "a.log", "", []byte(strings.Repeat("line 0001\n", 300)))
	if err != nil {
		t.Fatal(err)
	}
	want := wails.TextOverflow{Size: 3000, Limit: 1024, Lines: 300, KeptLines: 102}
	if info.Lines != 300 || info.Overflow == nil || *info.Overflow != want {
		t.Errorf("over: %+v (%+v)", info, info.Overflow)
	}
	info, err = svc.AttachBytes(ctx, "b.txt", "", []byte("short\n"))
	if err != nil || info.Lines != 1 || info.Overflow != nil {
		t.Errorf("within: %+v, %v", info, err)
	}
	info, err = svc.AttachBytes(ctx, "", "image/png", pngBytes)
	if err != nil || info.Lines != 0 || info.Overflow != nil {
		t.Errorf("image: %+v, %v", info, err)
	}
}

func TestSendRefusesAnUnknownChoice(t *testing.T) {
	svc := wails.NewChatService(nil, nil, nil, nil, nil)
	err := svc.Send(context.Background(), "c", "hi", []wails.AttachmentRef{{ID: "a", Name: "a.txt", Overflow: "half"}})
	if code, _ := sentCodeParams(t, err); code != "command.invalid_arguments" {
		t.Errorf("code %s", code)
	}
}

func TestSummarizeNeedsAnEmitter(t *testing.T) {
	svc := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParams(t, svc.Summarize(context.Background(), "", "a", "a.txt", false)); code != "internal" {
		t.Errorf("code %s", code)
	}
}
