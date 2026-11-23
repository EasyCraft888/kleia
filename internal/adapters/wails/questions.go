package wails

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/schemaform"
)

// QuestionsChangedEvent tells the frontend the pending questions changed.
const QuestionsChangedEvent = "questions:changed"

// QuestionView is a pending question of the agent, shown inline in the
// conversation with a generated form.
type QuestionView struct {
	ID           string `json:"id"`
	Conversation string `json:"conversation"`
	// Chain says who asks ("agent:agent", "plugin:docker").
	Chain []string `json:"chain,omitempty"`
	// Tainted: the question may come from external content.
	Tainted bool            `json:"tainted"`
	Message string          `json:"message"`
	Schema  json.RawMessage `json:"schema"`
	// AskedAt is an RFC 3339 date.
	AskedAt string `json:"askedAt"`
}

type question struct {
	view   QuestionView
	at     time.Time
	answer chan ports.QuestionAnswer
}

// QuestionService implements ports.Questioner for the interface.
type QuestionService struct {
	gated
	mu      sync.Mutex
	pending map[string]*question
	emit    func(event string)
	now     func() time.Time
}

var _ ports.Questioner = QuestionPort(nil)

// QuestionPort is the ports.Questioner side of the service, for the
// ask_user tool. It is not a method, so that the window cannot call it and
// the gate does not refuse a question asked while locked (ADR 0042).
func QuestionPort(s *QuestionService) ports.Questioner { return questionPort{s} }

type questionPort struct{ s *QuestionService }

func (p questionPort) Ask(ctx context.Context, q ports.Question) (ports.QuestionAnswer, error) {
	return p.s.ask(ctx, q)
}

// NewQuestionService creates the service; emit sends a Wails event.
func NewQuestionService(emit func(event string)) *QuestionService {
	if emit == nil {
		emit = func(string) {}
	}
	return &QuestionService{pending: map[string]*question{}, emit: emit, now: time.Now}
}

// ask implements ports.Questioner: it waits for Answer, or for the end of
// the agent run (Stop, Esc), which cancels the question.
func (s *QuestionService) ask(ctx context.Context, q ports.Question) (ports.QuestionAnswer, error) {
	v := QuestionView{
		ID: q.ID, Conversation: string(q.Conversation), Tainted: q.Contaminated,
		Message: q.Message, Schema: q.Schema, AskedAt: s.now().Format(time.RFC3339),
	}
	for _, c := range q.Chain {
		v.Chain = append(v.Chain, string(c.Kind)+":"+c.ID)
	}
	p := &question{view: v, at: s.now(), answer: make(chan ports.QuestionAnswer, 1)}
	s.mu.Lock()
	s.pending[q.ID] = p
	s.mu.Unlock()
	s.emit(QuestionsChangedEvent)
	defer func() {
		s.mu.Lock()
		delete(s.pending, q.ID)
		s.mu.Unlock()
		s.emit(QuestionsChangedEvent)
	}()
	select {
	case a := <-p.answer:
		return a, nil
	case <-ctx.Done():
		return ports.QuestionAnswer{Action: ports.QuestionCancel}, fmt.Errorf("question: %w", context.Cause(ctx))
	}
}

// Pending returns the pending questions of a conversation, oldest first: a
// question still pending when the conversation is reopened is shown again.
func (s *QuestionService) Pending(conversation string) ([]QuestionView, error) {
	if err := s.closed(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	list := make([]*question, 0, len(s.pending))
	for _, p := range s.pending {
		if p.view.Conversation == conversation {
			list = append(list, p)
		}
	}
	s.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].at.Before(list[j].at) })
	out := make([]QuestionView, 0, len(list))
	for _, p := range list {
		out = append(out, p.view)
	}
	return out, nil
}

// Answer answers a question: accept with the content (validated against the
// question's schema, errors per field), or decline.
func (s *QuestionService) Answer(id, action string, content json.RawMessage) error {
	if err := s.closed(); err != nil {
		return err
	}
	s.mu.Lock()
	p, ok := s.pending[id]
	s.mu.Unlock()
	if !ok {
		return fail(errcode.New(errcode.QuestionNotFound, "id", id))
	}
	a := ports.QuestionAnswer{Action: ports.QuestionDecline}
	if action == string(ports.QuestionAccept) {
		schema, err := schemaform.Compile("question", p.view.Schema)
		if err != nil {
			return fail(err)
		}
		fields, err := schemaform.Validate(schema, content)
		if err != nil {
			return fail(errcode.Wrap(errcode.QuestionInvalidAnswer, err))
		}
		if fields != nil {
			return fail(errcode.New(errcode.QuestionInvalidAnswer).WithFields(fields))
		}
		a = ports.QuestionAnswer{Action: ports.QuestionAccept, Content: content}
	}
	s.mu.Lock()
	_, still := s.pending[id]
	if still {
		delete(s.pending, id)
	}
	s.mu.Unlock()
	if !still {
		return fail(errcode.New(errcode.QuestionNotFound, "id", id))
	}
	p.answer <- a
	return nil
}
