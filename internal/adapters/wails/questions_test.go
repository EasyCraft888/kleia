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
	Chain:  []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}, {Kind: ports.CallerPlugin, ID: "docker"}},
	Schema: json.RawMessage(`{"type":"object","required":["room"],"properties":{"room":{"type":"string","enum":["A","B"]}}}`),
}

func waitQuestions(t *testing.T, s *wails.QuestionService, n int) []wails.QuestionView {
	t.Helper()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if p := noErr(s.Pending("c1")); len(p) == n {
			return p
		}
	}
	t.Fatalf("%d questions expected", n)
	return nil
}

func TestQuestionAnswered(t *testing.T) {
	var events int
	s := wails.NewQuestionService(func(string) { events++ })
	got := make(chan ports.QuestionAnswer, 1)
	go func() {
		a, _ := wails.QuestionPort(s).Ask(context.Background(), roomQuestion)
		got <- a
	}()
	p := waitQuestions(t, s, 1)
	if p[0].Message != "Which room?" || !p[0].Tainted || len(p[0].Chain) != 2 {
		t.Fatalf("%+v", p[0])
	}
	err := s.Answer("q1", "accept", json.RawMessage(`{"room":"Z"}`))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.QuestionInvalidAnswer || len(c.Fields) != 1 || c.Fields[0].InstancePath != "/room" {
		t.Fatalf("invalid answer: %v", err)
	}
	if err := s.Answer("q1", "accept", json.RawMessage(`{"room":"A"}`)); err != nil {
		t.Fatal(err)
	}
	if a := <-got; a.Action != ports.QuestionAccept || string(a.Content) != `{"room":"A"}` {
		t.Errorf("%+v", a)
	}
	waitQuestions(t, s, 0)
	if c, _ := errcode.As(s.Answer("q1", "decline", nil)); c == nil || c.Code != errcode.QuestionNotFound {
		t.Error("answered twice")
	}
}

func TestQuestionCancelledWithTheRun(t *testing.T) {
	s := wails.NewQuestionService(nil)
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan error, 1)
	go func() {
		_, err := wails.QuestionPort(s).Ask(ctx, roomQuestion)
		got <- err
	}()
	waitQuestions(t, s, 1)
	cancel()
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	waitQuestions(t, s, 0)
}
