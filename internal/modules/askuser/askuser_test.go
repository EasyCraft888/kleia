package askuser_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/ports"
)

type scripted struct {
	answer ports.QuestionAnswer
	asked  []ports.Question
	block  bool
}

func (s *scripted) Ask(ctx context.Context, q ports.Question) (ports.QuestionAnswer, error) {
	s.asked = append(s.asked, q)
	if s.block {
		<-ctx.Done()
		return ports.QuestionAnswer{Action: ports.QuestionCancel}, ctx.Err()
	}
	return s.answer, nil
}

const question = `{"message":"Which room?","schema":{"type":"object","required":["room"],"properties":{
	"room":{"type":"string","title":"Room","enum":["A","B"]},
	"people":{"type":"integer","minimum":1}}}}`

func run(t *testing.T, q *scripted, args string, inv command.Invocation) command.Result {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, askuser.Name, "auto")
	cmd := env.Wrap(t, askuser.New(q))
	res, _ := cmd.Execute(context.Background(), inv, json.RawMessage(args))
	return res
}

func TestAccept(t *testing.T) {
	q := &scripted{answer: ports.QuestionAnswer{Action: ports.QuestionAccept, Content: json.RawMessage(`{"room":"A","people":3}`)}}
	inv := command.Invocation{Conversation: "c1", Contaminated: true, Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}}}
	res := run(t, q, question, inv)
	if res.Status != command.StatusSuccess || res.Untrusted || res.Output.Text != `{"action":"accept","content":{"room":"A","people":3}}` {
		t.Fatalf("%+v", res)
	}
	if len(q.asked) != 1 || q.asked[0].Conversation != "c1" || !q.asked[0].Contaminated || q.asked[0].Message != "Which room?" {
		t.Errorf("asked %+v", q.asked)
	}
}

func TestDeclineAndCancel(t *testing.T) {
	for _, action := range []ports.QuestionAction{ports.QuestionDecline, ports.QuestionCancel} {
		res := run(t, &scripted{answer: ports.QuestionAnswer{Action: action}}, question, command.Invocation{})
		if res.Status != command.StatusSuccess || res.Output.Text != `{"action":"`+string(action)+`"}` {
			t.Errorf("%s: %+v", action, res)
		}
	}
}

func TestInvalidAnswerIsRefused(t *testing.T) {
	q := &scripted{answer: ports.QuestionAnswer{Action: ports.QuestionAccept, Content: json.RawMessage(`{"room":"Z"}`)}}
	if res := run(t, q, question, command.Invocation{}); res.Status == command.StatusSuccess {
		t.Errorf("invalid answer accepted: %+v", res)
	}
}

func TestSchemaOutsideTheSubsetIsRefusedBeforeAsking(t *testing.T) {
	bad := []string{
		`{"message":"x","schema":{"type":"object","properties":{"pw":{"type":"string","format":"password"}}}}`,
		`{"message":"x","schema":{"type":"object","properties":{"o":{"type":"object"}}}}`,
		`{"message":"x","schema":{"type":"object","properties":{"a":{"type":"array","items":{"type":"string"}}}}}`,
		`{"message":"x","schema":{"type":"object","properties":{"a":{"type":"string","oneOf":[]}}}}`,
		`{"message":"x","schema":{"type":"object","properties":{}}}`,
	}
	for _, args := range bad {
		q := &scripted{}
		res := run(t, q, args, command.Invocation{})
		if res.Status != command.StatusInvalidArgs || len(q.asked) != 0 {
			t.Errorf("%s: %+v, asked %d", args, res, len(q.asked))
		}
	}
}

func TestStoppingTheAgentCancelsTheQuestion(t *testing.T) {
	q := &scripted{block: true}
	env := commandtest.NewEnv(t, command.Deps{}, askuser.Name, "auto")
	cmd := env.Wrap(t, askuser.New(q))
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	res, err := cmd.Execute(ctx, command.Invocation{}, json.RawMessage(question))
	if res.Status != command.StatusCancelled || !errors.Is(err, context.Canceled) {
		t.Errorf("%+v %v", res, err)
	}
}
