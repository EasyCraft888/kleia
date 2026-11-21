package agent_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

func TestUserMessageProducesTextReply(t *testing.T) {
	llm := llmtest.New(llmtest.Text("Bonjour", ", que puis-je faire ?"))
	a, err := agent.New(llm, nil, agent.Config{Model: "m", System: "Tu es une assistante."})
	if err != nil {
		t.Fatal(err)
	}
	conv := &ports.Conversation{ID: "c"}
	if err := a.Send(context.Background(), conv, "Salut"); err != nil {
		t.Fatal(err)
	}

	if len(conv.Messages) != 2 {
		t.Fatalf("%d messages, attendu 2", len(conv.Messages))
	}
	user, assistant := conv.Messages[0], conv.Messages[1]
	if user.Role != ports.RoleUser || user.Origin != ports.OriginUser || conversation.Text(user) != "Salut" {
		t.Errorf("message utilisateur = %+v", user)
	}
	if assistant.Role != ports.RoleAssistant || assistant.Origin != ports.OriginModel || conversation.Text(assistant) != "Bonjour, que puis-je faire ?" {
		t.Errorf("réponse = %+v", assistant)
	}
	if conv.CreatedAt.IsZero() || conv.UpdatedAt.Before(conv.CreatedAt) {
		t.Errorf("dates = %v, %v", conv.CreatedAt, conv.UpdatedAt)
	}

	req, _ := llm.LastRequest()
	if req.Model != "m" || req.System != "Tu es une assistante." || len(req.Messages) != 1 {
		t.Errorf("requête = %+v", req)
	}
}

func TestHistoryIsSentOnNextMessage(t *testing.T) {
	llm := llmtest.New(llmtest.Text("Un"), llmtest.Text("Deux"))
	a, _ := agent.New(llm, nil, agent.Config{})
	conv := &ports.Conversation{}
	_ = a.Send(context.Background(), conv, "1")
	_ = a.Send(context.Background(), conv, "2")
	req, _ := llm.LastRequest()
	if len(req.Messages) != 3 || len(conv.Messages) != 4 {
		t.Errorf("requête : %d messages, historique : %d", len(req.Messages), len(conv.Messages))
	}
}

func TestModelFailureIsReported(t *testing.T) {
	boom := errors.New("réseau")
	for name, turn := range map[string]llmtest.Turn{"flux": llmtest.Fail(boom, true), "appel": llmtest.Refuse(boom)} {
		t.Run(name, func(t *testing.T) {
			a, _ := agent.New(llmtest.New(turn), nil, agent.Config{})
			conv := &ports.Conversation{}
			if err := a.Send(context.Background(), conv, "?"); !errors.Is(err, boom) {
				t.Fatalf("erreur = %v", err)
			}
			if len(conv.Messages) != 1 {
				t.Errorf("seul le message de l'utilisateur doit rester : %d messages", len(conv.Messages))
			}
		})
	}
}
