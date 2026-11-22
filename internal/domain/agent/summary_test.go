package agent_test

import (
	"context"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

func TestLongConversationIsSummarizedBeforeCall(t *testing.T) {
	llm := llmtest.New(llmtest.Text("Summary of the exchanges."), llmtest.Text("Answer.")).
		WithCapabilities(ports.Capabilities{ContextWindow: 1000})
	sum, err := summary.New(llm, summary.Config{})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithSummarizer(sum))
	conv := &ports.Conversation{ID: "c", Contaminated: true}
	for range 10 {
		conversation.Append(conv, conversation.UserMessage(strings.Repeat("blabla ", 60)), conv.UpdatedAt)
		conversation.Append(conv, ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "ok"}}}, conv.UpdatedAt)
	}
	if err := a.Send(context.Background(), conv, "Et maintenant ?"); err != nil {
		t.Fatal(err)
	}
	if conv.Summary == nil || !conv.Contaminated {
		t.Fatalf("summary = %+v, contaminated = %v", conv.Summary, conv.Contaminated)
	}
	req, _ := llm.LastRequest()
	if !strings.Contains(conversation.Text(req.Messages[0]), "Summary of the exchanges.") {
		t.Errorf("the model does not receive the summary: %+v", req.Messages[0])
	}
	if last := req.Messages[len(req.Messages)-1]; conversation.Text(last) != "Et maintenant ?" {
		t.Errorf("last message sent = %+v", last)
	}
	if len(req.Messages) >= len(conv.Messages) {
		t.Error("contexte non raccourci")
	}
}
