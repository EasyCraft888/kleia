package agent_test

import (
	"context"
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
