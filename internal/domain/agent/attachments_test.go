package agent_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// An attachment is never dropped silently: until the agent turns it into
// what the model reads (E17-2), a request holding one is refused before the
// model is called.
func TestUnresolvedAttachmentIsNeverSent(t *testing.T) {
	llm := llmtest.New(llmtest.Text("ok"))
	a, _ := agent.New(llm, nil, agent.Config{})
	conv := &ports.Conversation{Messages: []ports.Message{{
		Role: ports.RoleUser, Origin: ports.OriginUser,
		Parts: []ports.Part{ports.AttachmentPart{ID: "x", Name: "report.pdf", Kind: ports.AttachmentPDF}},
	}}}
	err := a.Send(context.Background(), conv, "summarise it")
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.AttachmentUnresolved || coded.Params["name"] != "report.pdf" {
		t.Fatalf("error %v", err)
	}
	if n := len(llm.Requests()); n != 0 {
		t.Errorf("the model was called %d times", n)
	}
}

var textOnly = ports.Capabilities{Tools: true, ContextWindow: 8192}

// The capability check comes before the attachment.unresolved guard: an
// image attachment to a model without image support is refused for that.
func TestImageToModelWithoutImagesIsRefused(t *testing.T) {
	for _, part := range []ports.Part{
		ports.ImagePart{MediaType: "image/png", Data: []byte("png")},
		ports.AttachmentPart{ID: "x", Name: "photo.png", Kind: ports.AttachmentImage},
	} {
		llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(textOnly)
		a, _ := agent.New(llm, nil, agent.Config{Model: "qwen3-8b"})
		conv := &ports.Conversation{}
		err := a.Send(context.Background(), conv, "what is it?", part)
		coded, ok := errcode.As(err)
		if !ok || coded.Code != errcode.AttachmentUnsupportedByModel || coded.Params["kind"] != "image" || coded.Params["model"] != "qwen3-8b" {
			t.Fatalf("error %v", err)
		}
		if len(llm.Requests()) != 0 || len(conv.Messages) != 0 {
			t.Errorf("sent %d, messages %d", len(llm.Requests()), len(conv.Messages))
		}
	}
}

func TestImageToModelWithImagesIsSent(t *testing.T) {
	llm := llmtest.New(llmtest.Text("a cat"))
	a, _ := agent.New(llm, nil, agent.Config{})
	img := ports.ImagePart{MediaType: "image/png", Data: []byte("png")}
	if err := a.Send(context.Background(), &ports.Conversation{}, "what is it?", img); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	if parts := req.Messages[0].Parts; len(parts) != 2 || fmt.Sprint(parts[1]) != fmt.Sprint(img) {
		t.Errorf("parts %+v", parts)
	}
}

// Earlier images reach a model without image support as a placeholder; the
// conversation keeps them.
func TestEarlierImagesBecomePlaceholders(t *testing.T) {
	llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(textOnly)
	a, _ := agent.New(llm, nil, agent.Config{})
	att := ports.AttachmentPart{ID: "x", Name: "holiday.jpg", Kind: ports.AttachmentImage}
	pdf := ports.AttachmentPart{ID: "y", Name: "report.pdf", Kind: ports.AttachmentPDF}
	conv := &ports.Conversation{Messages: []ports.Message{
		{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "look"}, att, ports.ImagePart{MediaType: "image/png"}}},
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "nice"}}},
	}}
	if names := agent.Unreadable(conv.Messages, textOnly); len(names) != 2 || names[0] != "holiday.jpg" || names[1] != "" {
		t.Errorf("unreadable %q", names)
	}
	if names := agent.Unreadable([]ports.Message{{Parts: []ports.Part{pdf}}}, textOnly); len(names) != 0 {
		t.Errorf("a PDF is read as text by every model: %q", names)
	}
	if err := a.Send(context.Background(), conv, "and now?"); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	parts := req.Messages[0].Parts
	want := []ports.Part{
		ports.TextPart{Text: "look"},
		ports.TextPart{Text: "\n[image: holiday.jpg — not shown, the current model can't read images]\n"},
		ports.TextPart{Text: "\n[image — not shown, the current model can't read images]\n"},
	}
	if fmt.Sprint(parts) != fmt.Sprint(want) {
		t.Errorf("parts %q", parts)
	}
	if conv.Messages[0].Parts[1] != ports.Part(att) {
		t.Error("the conversation lost its attachment")
	}
	if got := agent.Placeholder(ports.AttachmentAudio, "memo.mp3"); got != "[audio: memo.mp3 — not shown, the current model can't read audio files]" {
		t.Errorf("placeholder %q", got)
	}
}
