package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

var roomQuestion = ports.Question{
	ID: "q1", Conversation: "c1", Message: "Which room?", Contaminated: true,
	Chain:  []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}, {Kind: ports.CallerSubagent, ID: "researcher"}},
	Schema: json.RawMessage(`{"type":"object","required":["room"],"properties":{"room":{"type":"string","enum":["A","B"]}}}`),
}

func waitQuestions(t *testing.T, service *wails.QuestionService, count int) []wails.QuestionView {
	t.Helper()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if questions := service.Pending("c1"); len(questions) == count {
			return questions
		}
	}
	t.Fatalf("%d questions expected", count)
	return nil
}

func TestQuestionAnswered(t *testing.T) {
	var events int
	service := wails.NewQuestionService(func(string) { events++ })
	got := make(chan ports.QuestionAnswer, 1)
	go func() {
		answer, _ := service.Ask(context.Background(), roomQuestion)
		got <- answer
	}()
	questions := waitQuestions(t, service, 1)
	if questions[0].Message != "Which room?" || !questions[0].Tainted || len(questions[0].Chain) != 2 {
		t.Fatalf("%+v", questions[0])
	}
	err := service.Answer("q1", "accept", json.RawMessage(`{"room":"Z"}`))
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.QuestionInvalidAnswer || len(coded.Fields) != 1 || coded.Fields[0].InstancePath != "/room" {
		t.Fatalf("invalid answer: %v", err)
	}
	if err := service.Answer("q1", "accept", json.RawMessage(`{"room":"A"}`)); err != nil {
		t.Fatal(err)
	}
	if answer := <-got; answer.Action != ports.QuestionAccept || string(answer.Content) != `{"room":"A"}` {
		t.Errorf("%+v", answer)
	}
	waitQuestions(t, service, 0)
	if coded, _ := errcode.As(service.Answer("q1", "decline", nil)); coded == nil || coded.Code != errcode.QuestionNotFound {
		t.Error("answered twice")
	}
}

func TestQuestionCancelledWithTheRun(t *testing.T) {
	service := wails.NewQuestionService(nil)
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan error, 1)
	go func() {
		_, err := service.Ask(ctx, roomQuestion)
		got <- err
	}()
	waitQuestions(t, service, 1)
	cancel()
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	waitQuestions(t, service, 0)
}
