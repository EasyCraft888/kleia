package summary_test

import (
	"context"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

func TestAttachmentsAreEstimatedAndNamedInTheTranscript(t *testing.T) {
	img := ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.AttachmentPart{Name: "a.png", Kind: ports.AttachmentImage, Size: 1 << 20}}}
	doc := ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.AttachmentPart{Name: "notes.txt", Kind: ports.AttachmentText, Size: 4000}}}
	if summary.Estimate([]ports.Message{img}) != summary.Estimate([]ports.Message{{Parts: []ports.Part{ports.ImagePart{}}}}) {
		t.Error("an image attachment is not estimated as an image")
	}
	if n := summary.Estimate([]ports.Message{doc}); n < 1000 {
		t.Errorf("a text attachment of 4000 bytes estimated %d tokens", n)
	}

	s, llm := newSummarizer(t, 2000, llmtest.Text("Résumé."))
	conv := &ports.Conversation{Messages: append([]ports.Message{doc}, history(6, 150)...)}
	if _, err := s.Maybe(context.Background(), conv, ""); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	if !strings.Contains(conversation.Text(req.Messages[0]), "[attachment notes.txt, text]") {
		t.Errorf("transcript %q", conversation.Text(req.Messages[0]))
	}
}
