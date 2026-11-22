package agent_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// memBlobs is an in-memory attachment store, by id.
type memBlobs map[string][]byte

func (m memBlobs) Get(_ context.Context, id string) ([]byte, error) {
	if b, ok := m[id]; ok {
		return b, nil
	}
	if id == "broken" {
		return nil, errors.New("disk failure")
	}
	return nil, ports.ErrAttachmentNotFound
}

func (m memBlobs) Has(_ context.Context, id string) (bool, error) {
	if id == "broken" {
		return false, errors.New("disk failure")
	}
	_, ok := m[id]
	return ok, nil
}

// Image attachments reach the model as their label then their prepared
// image, in the order the user attached them, earlier ones included; the
// conversation keeps the attachment parts.
func TestImageAttachmentsAreResolvedInOrder(t *testing.T) {
	llm := llmtest.New(llmtest.Text("ok"), llmtest.Text("ok"))
	blobs := memBlobs{"a": pngOf(t, 4, 3), "b": jpegOf(t, 5, 2), "old": pngOf(t, 2, 2)}
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(blobs))
	old := ports.AttachmentPart{ID: "old", Name: "old.png", MediaType: "image/png", Kind: ports.AttachmentImage}
	conv := &ports.Conversation{Messages: []ports.Message{
		{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{old}},
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "seen"}}},
	}}
	first := ports.AttachmentPart{ID: "a", Name: "a.png", MediaType: "image/png", Kind: ports.AttachmentImage}
	second := ports.AttachmentPart{ID: "b", Name: "b.jpg", MediaType: "image/jpeg", Kind: ports.AttachmentImage}
	if err := a.Send(context.Background(), conv, "", first, second); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	want := [][]string{
		{"text [image: old.png]", "image/png 2×2"},
		{"text seen"},
		{"text [image: a.png]", "image/png 4×3", "text [image: b.jpg]", "image/jpeg 5×2"},
	}
	for i := range want {
		if got := describe(t, req.Messages[i].Parts); fmt.Sprint(got) != fmt.Sprint(want[i]) {
			t.Errorf("message %d: %v, want %v", i, got, want[i])
		}
	}
	// No text: the message has no empty text part, and keeps its attachments.
	if parts := conv.Messages[2].Parts; len(parts) != 2 || !reflect.DeepEqual(parts[0], ports.Part(first)) || !reflect.DeepEqual(parts[1], ports.Part(second)) {
		t.Errorf("stored parts %+v", parts)
	}
}

// A kind Kleia cannot give a model yet, or a blob no longer stored, refuses
// the message before it is added: an attachment is never dropped silently.
func TestUnresolvableAttachmentRefusesTheMessage(t *testing.T) {
	for _, tc := range []struct {
		part   ports.AttachmentPart
		code   errcode.Code
		params map[string]string
	}{
		{ports.AttachmentPart{ID: "p", Name: "report.pdf", Kind: ports.AttachmentPDF}, errcode.AttachmentKindNotSupported, map[string]string{"kind": "pdf", "name": "report.pdf"}},
		{ports.AttachmentPart{ID: "o", Name: "letter.docx", Kind: ports.AttachmentOffice}, errcode.AttachmentKindNotSupported, map[string]string{"kind": "office", "name": "letter.docx"}},
		{ports.AttachmentPart{ID: "gone", Name: "notes.txt", Kind: ports.AttachmentText}, errcode.AttachmentNotFound, map[string]string{"id": "gone"}},
		{ports.AttachmentPart{ID: "gone", Name: "photo.png", Kind: ports.AttachmentImage}, errcode.AttachmentNotFound, map[string]string{"id": "gone"}},
	} {
		llm := llmtest.New(llmtest.Text("ok"))
		// The PDF and the Word document are stored, but no extractor reads
		// their text.
		a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(memBlobs{"p": []byte("%PDF-1.7"), "o": []byte("PK\x03\x04")}))
		conv := &ports.Conversation{}
		err := a.Send(context.Background(), conv, "look", tc.part)
		coded, ok := errcode.As(err)
		if !ok || coded.Code != tc.code || fmt.Sprint(coded.Params) != fmt.Sprint(tc.params) {
			t.Errorf("%s: error %v", tc.part.Name, err)
		}
		if len(llm.Requests()) != 0 || len(conv.Messages) != 0 {
			t.Errorf("%s: sent %d, messages %d", tc.part.Name, len(llm.Requests()), len(conv.Messages))
		}
	}
}

// Without a store, or when the store fails, nothing reaches the model.
func TestAttachmentWithoutStore(t *testing.T) {
	img := ports.AttachmentPart{ID: "x", Name: "photo.png", Kind: ports.AttachmentImage}
	a, _ := agent.New(llmtest.New(llmtest.Text("ok")), nil, agent.Config{})
	if coded, ok := errcode.As(a.Send(context.Background(), &ports.Conversation{}, "", img)); !ok || coded.Code != errcode.AttachmentNotFound {
		t.Errorf("no store: %v", coded)
	}
	cache := agent.NewImageCache(agent.DefaultImageCacheBytes)
	a, _ = agent.New(llmtest.New(llmtest.Text("ok"), llmtest.Text("ok")), nil, agent.Config{}, agent.WithBlobs(memBlobs{"x": pngOf(t, 2, 2)}), agent.WithImageCache(cache))
	if err := a.Send(context.Background(), &ports.Conversation{}, "", img); err != nil {
		t.Fatal(err)
	}
	// Cached, but without a store to tell it is still there.
	a, _ = agent.New(llmtest.New(llmtest.Text("ok")), nil, agent.Config{}, agent.WithImageCache(cache))
	if coded, ok := errcode.As(a.Send(context.Background(), &ports.Conversation{}, "", img)); !ok || coded.Code != errcode.AttachmentNotFound {
		t.Errorf("cached, no store: %v", coded)
	}
	a, _ = agent.New(llmtest.New(llmtest.Text("ok")), nil, agent.Config{}, agent.WithBlobs(memBlobs{}))
	img.ID = "broken"
	if err := a.Send(context.Background(), &ports.Conversation{}, "", img); err == nil || strings.Contains(err.Error(), "attachment.not_found") {
		t.Errorf("store failure: %v", err)
	}
}

// An earlier attachment whose blob is gone reaches the model as a
// placeholder, and the user is told once per Send, however many turns.
func TestHistoryAttachmentGoneIsAPlaceholder(t *testing.T) {
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("t1", "x", `{}`)), llmtest.Text("ok"))
	var notices []agent.Notice
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if n, ok := e.(agent.Notice); ok {
			notices = append(notices, n)
		}
	})
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(memBlobs{}), agent.WithHub(hub))
	old := ports.AttachmentPart{ID: "gone", Name: "old.png", Kind: ports.AttachmentImage}
	conv := &ports.Conversation{Messages: []ports.Message{{
		Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{old, old},
	}}}
	if err := a.Send(context.Background(), conv, "and now?"); err != nil {
		t.Fatal(err)
	}
	reqs := llm.Requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	placeholder := ports.TextPart{Text: "\n[attachment: old.png — no longer available]\n"}
	if parts := reqs[1].Messages[0].Parts; len(parts) != 2 || !reflect.DeepEqual(parts[0], ports.Part(placeholder)) {
		t.Errorf("parts %q", parts)
	}
	if len(notices) != 1 || notices[0].Code != errcode.AttachmentMissingOmitted || notices[0].Params["names"] != "old.png" {
		t.Errorf("notices %+v", notices)
	}
	if !reflect.DeepEqual(conv.Messages[0].Parts[0], ports.Part(old)) {
		t.Error("the conversation lost its attachment")
	}
}

var textOnly = ports.Capabilities{Tools: true, ContextWindow: 8192}

// The capability check, on the metadata, comes before the resolution: an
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
	if !reflect.DeepEqual(conv.Messages[0].Parts[1], ports.Part(att)) {
		t.Error("the conversation lost its attachment")
	}
	if got := agent.Placeholder(ports.AttachmentAudio, "memo.mp3"); got != "[audio: memo.mp3 — not shown, the current model can't read audio files]" {
		t.Errorf("placeholder %q", got)
	}
}
