package agent_test

import (
	"context"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

func userText(t *testing.T, req ports.Request, i int) []string {
	t.Helper()
	var out []string
	for _, p := range req.Messages[i].Parts {
		out = append(out, strings.TrimSpace(p.(ports.TextPart).Text))
	}
	return out
}

// Every model reads a text attachment, whole within the budget; over it,
// the user's choice is required, and a head is recorded with the message.
func TestTextAttachments(t *testing.T) {
	long := strings.Repeat("line\n", 300) // 1500 bytes
	blobs := memBlobs{"t": []byte("a,b\n1,2\n"), "l": []byte(long), "s": []byte("The summary."), "bin": []byte("a\x00b")}
	llm := llmtest.New(llmtest.Text("ok"), llmtest.Text("ok"), llmtest.Text("ok")).WithCapabilities(ports.Capabilities{ContextWindow: 100_000})
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(blobs), agent.WithAttachmentLimits(ports.AttachmentLimits{MaxTextBytes: 100}))
	conv := &ports.Conversation{}
	csv := ports.AttachmentPart{ID: "t", Name: "r.csv", Kind: ports.AttachmentText, MediaType: "text/plain; charset=utf-8"}
	if err := a.Send(context.Background(), conv, "Read", csv); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	if got := userText(t, req, 0); len(got) != 2 || got[1] != "<file name=\"r.csv\">\na,b\n1,2\n</file>" {
		t.Errorf("whole: %q", got)
	}
	if p := conv.Messages[0].Parts[1].(ports.AttachmentPart); p.Lines != 2 || p.Derived != nil {
		t.Errorf("stored %+v", p)
	}

	log := ports.AttachmentPart{ID: "l", Name: "a.log", Kind: ports.AttachmentText, MediaType: "text/plain; charset=utf-8"}
	err := a.Send(context.Background(), conv, "Read", log)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.AttachmentOverBudget || c.Params["keptLines"] != "20" {
		t.Errorf("no choice: %v", err)
	}
	log.Derived = &ports.AttachmentDerived{Mode: ports.DerivedTruncated}
	if err := a.Send(context.Background(), conv, "Read", log); err != nil {
		t.Fatal(err)
	}
	req, _ = llm.LastRequest()
	got := userText(t, req, len(req.Messages)-1)
	if !strings.HasSuffix(got[1], "[… truncated: showing 20 of 300 lines]\n</file>") || !strings.HasPrefix(got[1], "<file name=\"a.log\" truncated=\"true\">\nline\n") {
		t.Errorf("truncated: %q", got[1])
	}
	stored := conv.Messages[len(conv.Messages)-2].Parts[1].(ports.AttachmentPart)
	if stored.Derived == nil || *stored.Derived != (ports.AttachmentDerived{Mode: ports.DerivedTruncated, Lines: 20}) || stored.Lines != 300 {
		t.Errorf("stored %+v", stored)
	}

	sum := ports.AttachmentPart{ID: "l", Name: "a.log", Kind: ports.AttachmentText, MediaType: "text/plain; charset=utf-8",
		Derived: &ports.AttachmentDerived{Mode: ports.DerivedSummary, ID: "s", Chunks: 2}}
	if err := a.Send(context.Background(), conv, "Again", sum); err != nil {
		t.Fatal(err)
	}
	req, _ = llm.LastRequest()
	got = userText(t, req, len(req.Messages)-1)
	if got[1] != "<file name=\"a.log\" summarized=\"true\">\n[Summary of a.log, made from 2 chunks; the full text is not shown]\nThe summary.\n</file>" {
		t.Errorf("summary: %q", got[1])
	}

	bin := ports.AttachmentPart{ID: "bin", Name: "x.txt", Kind: ports.AttachmentText, MediaType: "text/plain; charset=utf-8"}
	if c, ok := errcode.As(a.Send(context.Background(), conv, "Read", bin)); !ok || c.Code != errcode.AttachmentBinary {
		t.Errorf("binary: %v", c)
	}
}

// An earlier text over the budget the user chose nothing for (the model
// changed) is sent truncated, with its marker.
func TestEarlierTextOverTheBudget(t *testing.T) {
	long := strings.Repeat("line\n", 300)
	llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{ContextWindow: 50})
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(memBlobs{"l": []byte(long)}))
	log := ports.AttachmentPart{ID: "l", Name: "a.log", Kind: ports.AttachmentText, MediaType: "text/plain"}
	conv := &ports.Conversation{Messages: []ports.Message{
		{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Read"}, log}},
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Done"}}},
	}}
	if err := a.Send(context.Background(), conv, "And?"); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	if got := userText(t, req, 0); !strings.Contains(got[1], "showing 20 of 300 lines") {
		t.Errorf("earlier: %q", got)
	}
}
