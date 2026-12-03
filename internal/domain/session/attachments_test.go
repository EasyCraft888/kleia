package session_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// held is a session.Attachments over fixed parts, recording the releases.
type held struct {
	parts    map[string]ports.AttachmentPart
	released []bool
}

func (h *held) Claim(refs []ports.AttachmentRef) ([]ports.AttachmentPart, error) {
	var out []ports.AttachmentPart
	for _, ref := range refs {
		id := ref.ID
		p, ok := h.parts[id]
		if !ok {
			return nil, errcode.New(errcode.AttachmentNotFound, "id", id)
		}
		out = append(out, p)
	}
	return out, nil
}

func (h *held) Peek(refs []ports.AttachmentRef) ([]ports.AttachmentPart, error) { return h.Claim(refs) }

func (h *held) Release(_ context.Context, _ []ports.AttachmentRef, saved bool) {
	h.released = append(h.released, saved)
}

type blobs map[string][]byte

func (b blobs) Get(_ context.Context, id string) ([]byte, error) { return b[id], nil }

func (b blobs) Has(_ context.Context, id string) (bool, error) {
	_, ok := b[id]
	return ok, nil
}

// tinyPNG is a decodable 1×1 PNG.
func tinyPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func withAttachments(t *testing.T, caps *ports.Capabilities, turns ...llmtest.Turn) (*session.Manager, *memStore, *held, *llmtest.LLM) {
	t.Helper()
	if len(turns) == 0 {
		turns = []llmtest.Turn{llmtest.Text("A cat.")}
	}
	llm := llmtest.New(turns...)
	if caps != nil {
		llm = llm.WithCapabilities(*caps)
	}
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	h := &held{parts: map[string]ports.AttachmentPart{
		"p": {ID: "p", Name: "cat.png", MediaType: "image/png", Size: 3, Kind: ports.AttachmentImage},
	}}
	m, err := session.New(session.Deps{
		Store: store, Attachments: h, Blobs: blobs{"p": tinyPNG(t)},
		Models: models{llm: llm, def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return m, store, h, llm
}

// A message of attachments only (its text only spaces) is sent without a
// text part, titled after its first attachment, and its attachments are
// released as saved.
func TestSendAttachmentsWithoutText(t *testing.T) {
	m, store, h, llm := withAttachments(t, nil)
	done, err := m.Start(context.Background(), "c", "  \n", ports.AttachmentRef{ID: "p", Name: "cat.png"})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	c := store.convs["c"]
	if c.Title != "cat.png" || len(c.Messages) != 2 || c.Messages[0].Origin != ports.OriginUser || c.Contaminated {
		t.Errorf("conversation %+v", c)
	}
	if p, ok := c.Messages[0].Parts[0].(ports.AttachmentPart); !ok || p.ID != "p" || len(c.Messages[0].Parts) != 1 {
		t.Errorf("parts %+v", c.Messages[0].Parts)
	}
	req, _ := llm.LastRequest()
	if img, ok := req.Messages[0].Parts[1].(ports.ImagePart); !ok || img.MediaType != "image/png" || len(req.Messages[0].Parts) != 2 {
		t.Errorf("request %+v", req.Messages)
	}
	if len(h.released) != 1 || !h.released[0] {
		t.Errorf("released %v", h.released)
	}
}

// A refused message keeps its attachments registered, for another try.
func TestRefusedAttachmentsStayRegistered(t *testing.T) {
	m, store, h, _ := withAttachments(t, &ports.Capabilities{Tools: true})
	done, err := m.Start(context.Background(), "c", "look", ports.AttachmentRef{ID: "p", Name: "cat.png"})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; !isCode(err, errcode.AttachmentUnsupportedByModel) {
		t.Fatalf("error %v", err)
	}
	if len(store.convs["c"].Messages) != 0 || len(h.released) != 1 || h.released[0] {
		t.Errorf("messages %d, released %v", len(store.convs["c"].Messages), h.released)
	}
}

func TestStartRefusesUnknownAttachments(t *testing.T) {
	m, _, h, llm := withAttachments(t, nil)
	if _, err := m.Start(context.Background(), "c", "look", ports.AttachmentRef{ID: "nope", Name: "cat.png"}); !isCode(err, errcode.AttachmentNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	if _, err := m.Start(context.Background(), "c", " "); !isCode(err, errcode.CommandInvalidArguments) {
		t.Errorf("empty message: %v", err)
	}
	if len(llm.Requests()) != 0 || len(h.released) != 0 || m.Running("c") {
		t.Error("something ran")
	}
	bare, _, _, _ := setup(t, llmtest.New(llmtest.Text("ok")))
	if _, err := bare.Start(context.Background(), "c", "look", ports.AttachmentRef{ID: "p", Name: "cat.png"}); !isCode(err, errcode.AttachmentNotFound) {
		t.Errorf("without attachments: %v", err)
	}
}

func TestTitleFallsBackToTheFirstAttachment(t *testing.T) {
	a := ports.AttachmentPart{Name: "report.pdf"}
	if got := session.Title("  ", a); got != "report.pdf" {
		t.Errorf("%q", got)
	}
	if got := session.Title("Read this", a); got != "Read this" {
		t.Errorf("%q", got)
	}
}

// A busy conversation gives the claimed attachments back, still registered.
func TestBusyConversationReleasesTheAttachments(t *testing.T) {
	m, _, h, _ := withAttachments(t, nil, llmtest.Hang(ports.TextDelta{Text: "…"}))
	done, err := m.Start(context.Background(), "c", "first")
	if err != nil {
		t.Fatal(err)
	}
	for !m.Running("c") {
		time.Sleep(time.Millisecond)
	}
	if _, err := m.Start(context.Background(), "c", "look", ports.AttachmentRef{ID: "p", Name: "cat.png"}); !isCode(err, errcode.AgentBusy) {
		t.Errorf("busy: %v", err)
	}
	if len(h.released) != 1 || h.released[0] {
		t.Errorf("released %v", h.released)
	}
	m.Cancel("c")
	if err := <-done; err == nil {
		t.Error("the cancelled request succeeded")
	}
}

// An attachment of external content (an artifact read back, ADR 0088)
// marks the conversation contaminated before the model reads it, and the
// mark is saved with it.
func TestExternalAttachmentContaminatesTheConversation(t *testing.T) {
	m, store, _, _ := withAttachments(t, nil)
	done, err := m.Start(context.Background(), "c", "look", ports.AttachmentRef{ID: "p", Name: "cat.png", External: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if c := store.convs["c"]; !c.Contaminated || len(c.Messages) != 2 {
		t.Errorf("conversation %+v", c)
	}
}
