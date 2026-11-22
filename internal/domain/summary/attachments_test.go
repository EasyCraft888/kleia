package summary_test

import (
	"context"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

func TestAttachmentsAreEstimatedAndNamedInTheTranscript(t *testing.T) {
	img := ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.AttachmentPart{Name: "a.png", Kind: ports.AttachmentImage, Size: 1 << 20}}}
	doc := ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.AttachmentPart{Name: "notes.txt", Kind: ports.AttachmentText, Size: 4000}}}
	est := attachment.Estimator{Caps: ports.Capabilities{Images: true}}
	if summary.Estimate([]ports.Message{img}, est) != summary.Estimate([]ports.Message{{Parts: []ports.Part{ports.ImagePart{}}}}, est) {
		t.Error("an image attachment is not estimated as an image")
	}
	if n := summary.Estimate([]ports.Message{doc}, est); n < 1000 {
		t.Errorf("a text attachment of 4000 bytes estimated %d tokens", n)
	}

	s, llm := newSummarizer(t, 2000, llmtest.Text("Summary."))
	conv := &ports.Conversation{Messages: append([]ports.Message{doc}, history(6, 150)...)}
	if _, err := s.Maybe(context.Background(), conv, ""); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	if !strings.Contains(conversation.Text(req.Messages[0]), "[attachment notes.txt, text]") {
		t.Errorf("transcript %q", conversation.Text(req.Messages[0]))
	}
}

func TestAttachmentsAreEstimatedByTheEstimatorOfTheModel(t *testing.T) {
	photo := ports.AttachmentPart{Name: "a.png", Kind: ports.AttachmentImage, Size: 1 << 20, Width: 1500, Height: 750}
	msgs := []ports.Message{{Role: ports.RoleUser, Parts: []ports.Part{photo}}}
	est := attachment.Estimator{Caps: ports.Capabilities{Images: true, ImageTokens: ports.ImageTokensArea}}
	// 1500×750 / 750 = 1500 tokens, plus the overhead of the part.
	if got, want := summary.Estimate(msgs, est), est.Tokens(photo)+8; got != want || est.Tokens(photo) != 1500 {
		t.Errorf("estimated %d, want %d", got, want)
	}
}

func TestOverheadCountsTheSystemPromptAndTheTools(t *testing.T) {
	tools := []ports.ToolSpec{{Name: "notes_read", Description: "Reads a note.", InputSchema: []byte(`{"type":"object"}`)}}
	// 40 + 10 + 13 + 17 bytes.
	if got := summary.Overhead(strings.Repeat("s", 40), tools); got != 20 {
		t.Errorf("overhead %d tokens", got)
	}
}

func TestTheToolsCountTowardTheThreshold(t *testing.T) {
	msgs := history(4, 100)
	// The threshold of a window of 4000 tokens is 2800.
	used := summary.Estimate(msgs, attachment.Estimator{})
	if used >= 2800 {
		t.Fatalf("history of %d tokens", used)
	}
	tools := []ports.ToolSpec{{Name: "notes_read", Description: strings.Repeat("d", (2800-used+10)*4)}}

	s, llm := newSummarizer(t, 4000, llmtest.Text("Summary."))
	conv := &ports.Conversation{Messages: msgs}
	if done, err := s.Maybe(context.Background(), conv, ""); err != nil || done {
		t.Fatalf("without the tools: %v, %v", done, err)
	}
	if done, err := s.Maybe(context.Background(), conv, "", tools...); err != nil || !done || len(llm.Requests()) != 1 {
		t.Errorf("with the tools: %v, %v", done, err)
	}
}
