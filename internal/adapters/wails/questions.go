package wails

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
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
	// Chain says who asks ("agent:agent", "subagent:researcher").
	Chain []string `json:"chain,omitempty"`
	// Tainted: the question may come from external content.
	Tainted bool            `json:"tainted"`
	Message string          `json:"message"`
	Schema  json.RawMessage `json:"schema"`
	// UI holds the presentation hints (field order, widget, placeholder).
	UI json.RawMessage `json:"ui,omitempty"`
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
	mu      sync.Mutex
	pending map[string]*question
	emit    func(event string)
	now     func() time.Time
}

var _ ports.Questioner = (*QuestionService)(nil)

// NewQuestionService creates the service; emit sends a Wails event.
func NewQuestionService(emit func(event string)) *QuestionService {
	if emit == nil {
		emit = func(string) {}
	}
	return &QuestionService{pending: map[string]*question{}, emit: emit, now: time.Now}
}

// Ask implements ports.Questioner: it waits for Answer, or for the end of
// the agent run (Stop, Esc), which cancels the question.
func (service *QuestionService) Ask(ctx context.Context, request ports.Question) (ports.QuestionAnswer, error) {
	view := QuestionView{
		ID: request.ID, Conversation: string(request.Conversation), Tainted: request.Contaminated,
		Message: request.Message, Schema: request.Schema, UI: request.UI, AskedAt: service.now().Format(time.RFC3339),
	}
	for _, caller := range request.Chain {
		view.Chain = append(view.Chain, string(caller.Kind)+":"+caller.ID)
	}
	asked := &question{view: view, at: service.now(), answer: make(chan ports.QuestionAnswer, 1)}
	service.mu.Lock()
	service.pending[request.ID] = asked
	service.mu.Unlock()
	service.emit(QuestionsChangedEvent)
	defer func() {
		service.mu.Lock()
		delete(service.pending, request.ID)
		service.mu.Unlock()
		service.emit(QuestionsChangedEvent)
	}()
	select {
	case answer := <-asked.answer:
		return answer, nil
	case <-ctx.Done():
		return ports.QuestionAnswer{Action: ports.QuestionCancel}, fmt.Errorf("question: %w", context.Cause(ctx))
	}
}

// Pending returns the pending questions of a conversation, oldest first: a
// question still pending when the conversation is reopened is shown again.
func (service *QuestionService) Pending(conversation string) []QuestionView {
	service.mu.Lock()
	list := make([]*question, 0, len(service.pending))
	for _, asked := range service.pending {
		if asked.view.Conversation == conversation {
			list = append(list, asked)
		}
	}
	service.mu.Unlock()
	sort.Slice(list, func(first, second int) bool { return list[first].at.Before(list[second].at) })
	out := make([]QuestionView, 0, len(list))
	for _, asked := range list {
		out = append(out, asked.view)
	}
	return out
}

// Answer answers a question: accept with the content (validated against the
// question's schema, errors per field), or decline.
func (service *QuestionService) Answer(id, action string, content json.RawMessage) error {
	service.mu.Lock()
	asked, ok := service.pending[id]
	service.mu.Unlock()
	if !ok {
		return fail(errcode.New(errcode.QuestionNotFound, "id", id))
	}
	answer := ports.QuestionAnswer{Action: ports.QuestionDecline}
	if action == string(ports.QuestionAccept) {
		schema, err := schemaform.Compile("question", asked.view.Schema)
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
		answer = ports.QuestionAnswer{Action: ports.QuestionAccept, Content: content}
	}
	service.mu.Lock()
	_, still := service.pending[id]
	if still {
		delete(service.pending, id)
	}
	service.mu.Unlock()
	if !still {
		return fail(errcode.New(errcode.QuestionNotFound, "id", id))
	}
	asked.answer <- answer
	return nil
}

// WaitsForUser tells whether a validation or a question waits for the user
// in a conversation: the light model suggests no next message then (F15-4).
func WaitsForUser(approvals *ApprovalService, questions *QuestionService) func(ports.ConversationID) bool {
	return func(id ports.ConversationID) bool {
		if len(questions.Pending(string(id))) > 0 {
			return true
		}
		return slices.ContainsFunc(approvals.Pending(), func(waiting PendingApproval) bool {
			return waiting.Conversation == string(id)
		})
	}
}
