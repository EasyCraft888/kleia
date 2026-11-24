package askuser_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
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
	bad := map[string]string{
		`{"message":"x","schema":{"type":"object","properties":{"pw":{"type":"string","format":"password"}}}}`:                                      "a secret cannot be asked for",
		`{"message":"x","schema":{"type":"object","properties":{"s":{"type":"object","properties":{"pw":{"type":"string","format":"password"}}}}}}`: "field /s/pw: a secret",
		`{"message":"x","schema":{"type":"object","properties":{"a":{"type":"string","oneOf":[]}}}}`:                                                "keyword=oneOf",
		`{"message":"x","schema":{"type":"object","if":{},"properties":{"a":{"type":"string"}}}}`:                                                   "keyword=if",
		`{"message":"x","schema":{"type":"object","properties":{"a":{"type":"array","items":{"type":"object"}}}}}`:                                  "path=/a/items",
		`{"message":"x","schema":{"type":"object","properties":{}}}`:                                                                                "an object with fields",
	}
	for args, note := range bad {
		q := &scripted{}
		res := run(t, q, args, command.Invocation{})
		if res.Status != command.StatusInvalidArgs || len(q.asked) != 0 || !strings.Contains(res.Note, note) {
			t.Errorf("%s: %+v, asked %d, want note %q", args, res, len(q.asked), note)
		}
	}
}

func TestRichSchemasAreAsked(t *testing.T) {
	cases := map[string]string{
		`{"message":"x","schema":{"type":"object","properties":{"tags":{"type":"array","items":{"type":"string","enum":["a","b"]},"minItems":1,"uniqueItems":true}}}}`:                           `{"tags":["a","b"]}`,
		`{"message":"x","schema":{"type":"object","properties":{"names":{"type":"array","items":{"type":"string"},"maxItems":3}}}}`:                                                              `{"names":["Ann","Bob"]}`,
		`{"message":"x","schema":{"type":"object","properties":{"trip":{"type":"object","required":["city"],"properties":{"city":{"type":"string"},"nights":{"type":"integer","minimum":1}}}}}}`: `{"trip":{"city":"Lyon","nights":2}}`,
	}
	for args, content := range cases {
		q := &scripted{answer: ports.QuestionAnswer{Action: ports.QuestionAccept, Content: json.RawMessage(content)}}
		res := run(t, q, args, command.Invocation{})
		if res.Status != command.StatusSuccess || res.Output.Text != `{"action":"accept","content":`+content+`}` {
			t.Errorf("%s: %+v", args, res)
		}
	}
}

func TestRichAnswerOutsideTheSchemaIsRefused(t *testing.T) {
	args := `{"message":"x","schema":{"type":"object","properties":{"tags":{"type":"array","items":{"type":"string","enum":["a","b"]},"maxItems":1}}}}`
	q := &scripted{answer: ports.QuestionAnswer{Action: ports.QuestionAccept, Content: json.RawMessage(`{"tags":["a","b"]}`)}}
	if res := run(t, q, args, command.Invocation{}); res.Status == command.StatusSuccess {
		t.Errorf("answer over maxItems accepted: %+v", res)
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

func TestPresentationHintsReachTheQuestion(t *testing.T) {
	args := `{"message":"x","schema":{"type":"object","properties":{"notes":{"type":"string"}}},
		"ui":{"fields":{"notes":{"widget":"textarea","placeholder":"Anything else?"}}}}`
	q := &scripted{answer: ports.QuestionAnswer{Action: ports.QuestionDecline}}
	if res := run(t, q, args, command.Invocation{}); res.Status != command.StatusSuccess {
		t.Fatalf("%+v", res)
	}
	if len(q.asked) != 1 || !strings.Contains(string(q.asked[0].UI), `"textarea"`) {
		t.Errorf("asked %+v", q.asked)
	}
}

func TestHintsThatDoNotFitAreRefusedBeforeAsking(t *testing.T) {
	args := `{"message":"x","schema":{"type":"object","properties":{"n":{"type":"integer"}}},
		"ui":{"fields":{"n":{"widget":"textarea"}}}}`
	q := &scripted{}
	res := run(t, q, args, command.Invocation{})
	if res.Status != command.StatusInvalidArgs || len(q.asked) != 0 || !strings.Contains(res.Note, "keyword=widget") {
		t.Errorf("%+v, asked %d", res, len(q.asked))
	}
}
