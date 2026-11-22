package summary_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// long renvoie un texte d'environ n tokens.
func long(n int) string { return strings.Repeat("abcd", n) }

// history construit des échanges : question, appel d'outil, résultat, réponse.
func history(exchanges, tokens int) []ports.Message {
	var msgs []ports.Message
	for i := range exchanges {
		id := string(rune('a' + i))
		msgs = append(msgs,
			conversation.UserMessage("question "+id+" "+long(tokens)),
			ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.ToolCallPart{ID: id, Name: "files.read", Args: []byte(`{}`)}}},
			ports.Message{Role: ports.RoleTool, Origin: ports.OriginTool, Parts: []ports.Part{ports.ToolResultPart{CallID: id, Content: long(tokens)}}},
			ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "réponse " + id}}},
		)
	}
	return msgs
}

func newSummarizer(t *testing.T, window int, turns ...llmtest.Turn) (*summary.Summarizer, *llmtest.LLM) {
	t.Helper()
	llm := llmtest.New(turns...).WithCapabilities(ports.Capabilities{Tools: true, ContextWindow: window})
	s, err := summary.New(llm, summary.Config{Model: "petit"})
	if err != nil {
		t.Fatal(err)
	}
	return s, llm
}

func TestBelowThresholdNothingHappens(t *testing.T) {
	s, llm := newSummarizer(t, 100_000)
	conv := &ports.Conversation{Messages: history(3, 100)}
	done, err := s.Maybe(context.Background(), conv, "")
	if err != nil || done || conv.Summary != nil || len(llm.Requests()) != 0 {
		t.Fatalf("résumé inutile : %v, %v, %+v", done, err, conv.Summary)
	}
}

func TestOldMessagesAreSummarizedRecentKept(t *testing.T) {
	s, llm := newSummarizer(t, 2000, llmtest.Text("L'utilisateur a lu a, b et c."))
	conv := &ports.Conversation{Messages: history(6, 150)} // ~1900 tokens, seuil 1400
	done, err := s.Maybe(context.Background(), conv, "")
	if err != nil || !done {
		t.Fatalf("pas de résumé : %v", err)
	}
	cut := conv.Summary.Covers
	if cut <= 0 || cut >= len(conv.Messages) {
		t.Fatalf("Covers = %d", cut)
	}
	if first := conv.Messages[cut]; first.Role != ports.RoleUser || first.Origin != ports.OriginUser {
		t.Errorf("la coupure sépare un échange : premier message conservé %+v", first)
	}
	if len(conv.Messages) != 24 {
		t.Errorf("l'historique complet doit être conservé : %d messages", len(conv.Messages))
	}

	ctxMsgs := summary.Context(conv)
	if len(ctxMsgs) != len(conv.Messages)-cut+1 {
		t.Fatalf("contexte : %d messages", len(ctxMsgs))
	}
	if !strings.Contains(conversation.Text(ctxMsgs[0]), "L'utilisateur a lu a, b et c.") {
		t.Errorf("résumé absent du contexte : %+v", ctxMsgs[0])
	}
	for i, m := range ctxMsgs[1:] {
		if conversation.Text(m) != conversation.Text(conv.Messages[cut+i]) || len(m.Parts) != len(conv.Messages[cut+i].Parts) {
			t.Fatalf("message récent %d modifié", i)
		}
	}
	if summary.Estimate(ctxMsgs, attachment.Estimator{}) >= summary.Estimate(conv.Messages, attachment.Estimator{}) {
		t.Error("le contexte n'a pas raccourci")
	}

	req, _ := llm.LastRequest()
	if req.Model != "petit" || len(req.Tools) != 0 || !strings.Contains(conversation.Text(req.Messages[0]), "question a") {
		t.Errorf("requête de résumé = %+v", req)
	}
}

func TestContaminationIsPreserved(t *testing.T) {
	s, llm := newSummarizer(t, 2000, llmtest.Text("Résumé."))
	conv := &ports.Conversation{Messages: history(6, 150), Contaminated: true}
	if _, err := s.Maybe(context.Background(), conv, ""); err != nil {
		t.Fatal(err)
	}
	if !conv.Contaminated {
		t.Fatal("contamination perdue")
	}
	if head := summary.Context(conv)[0]; head.Origin != ports.OriginExternal {
		t.Errorf("résumé d'une conversation contaminée : origine %s", head.Origin)
	}
	if req, _ := llm.LastRequest(); req.Messages[0].Origin != ports.OriginExternal {
		t.Errorf("transcription envoyée comme fiable : %s", req.Messages[0].Origin)
	}
}

func TestSummaryIsIncremental(t *testing.T) {
	s, llm := newSummarizer(t, 2000, llmtest.Text("Premier résumé."), llmtest.Text("Second résumé."))
	conv := &ports.Conversation{Messages: history(6, 150)}
	if _, err := s.Maybe(context.Background(), conv, ""); err != nil {
		t.Fatal(err)
	}
	first := conv.Summary.Covers
	conv.Messages = append(conv.Messages, history(6, 150)...)
	if done, err := s.Maybe(context.Background(), conv, ""); err != nil || !done {
		t.Fatalf("second résumé : %v, %v", done, err)
	}
	if conv.Summary.Covers <= first || conv.Summary.Text != "Second résumé." {
		t.Errorf("résumé = %+v", conv.Summary)
	}
	if req, _ := llm.LastRequest(); !strings.Contains(conversation.Text(req.Messages[0]), "Premier résumé.") {
		t.Error("le résumé précédent n'est pas repris")
	}
}

func TestFailureLeavesConversationUntouched(t *testing.T) {
	s, _ := newSummarizer(t, 2000, llmtest.Fail(errors.New("réseau"), true))
	conv := &ports.Conversation{Messages: history(6, 150)}
	if _, err := s.Maybe(context.Background(), conv, ""); err == nil {
		t.Fatal("erreur attendue")
	}
	if conv.Summary != nil {
		t.Error("résumé partiel enregistré")
	}
}

func TestLastExchangeAlwaysKept(t *testing.T) {
	s, _ := newSummarizer(t, 2000, llmtest.Text("Résumé."))
	conv := &ports.Conversation{Messages: history(3, 400)} // chaque échange dépasse la réserve
	if _, err := s.Maybe(context.Background(), conv, ""); err != nil {
		t.Fatal(err)
	}
	if conv.Summary == nil || conv.Summary.Covers != 8 {
		t.Errorf("résumé = %+v, attendu Covers = 8 (dernier échange entier)", conv.Summary)
	}
}

// The view data of a tool result is never sent to the model (ADR 0011): the
// summary request is the same with or without it, and the estimate too.
func TestToolResultDataIsNotSent(t *testing.T) {
	request := func(data []byte) (ports.Request, int) {
		s, llm := newSummarizer(t, 2000, llmtest.Text("Résumé."))
		msgs := history(6, 150)
		for i, m := range msgs {
			if m.Role == ports.RoleTool {
				r := m.Parts[0].(ports.ToolResultPart)
				r.Data = data
				msgs[i].Parts = []ports.Part{r}
			}
		}
		conv := &ports.Conversation{Messages: msgs}
		if _, err := s.Maybe(context.Background(), conv, ""); err != nil {
			t.Fatal(err)
		}
		req, _ := llm.LastRequest()
		return req, summary.Estimate(msgs, attachment.Estimator{})
	}
	with, withEstimate := request([]byte(`{"results":[{"title":"Hidden view title"}]}`))
	without, withoutEstimate := request(nil)
	if conversation.Text(with.Messages[0]) != conversation.Text(without.Messages[0]) || withEstimate != withoutEstimate {
		t.Fatalf("the view data changes the summary request:\n%+v\nwithout it:\n%+v", with, without)
	}
	if strings.Contains(conversation.Text(with.Messages[0]), "Hidden view title") {
		t.Fatal("the view data reaches the summary model")
	}
}
