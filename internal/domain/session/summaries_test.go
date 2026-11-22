package session_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// summaries is a session.Summaries over one text, running fn as the
// Keeper does.
type summaries struct {
	text    string
	err     error
	block   chan struct{}
	started chan struct{}
	forget  func(id string)
}

func (s *summaries) OnForget(fn func(id string)) { s.forget = fn }

func (s *summaries) Text(context.Context, ports.AttachmentRef) (string, error) { return s.text, s.err }

func (s *summaries) Summarize(ctx context.Context, _ ports.AttachmentRef, fn attachment.SummarizeFunc) (ports.AttachmentDerived, error) {
	if s.started != nil {
		s.started <- struct{}{}
	}
	if s.block != nil {
		<-s.block
	}
	sum, err := fn(ctx, s.text)
	if err != nil {
		return ports.AttachmentDerived{}, err
	}
	return ports.AttachmentDerived{Mode: ports.DerivedSummary, ID: sum.Text, Chunks: sum.Chunks}, nil
}

func (s *summaries) Transcribe(ctx context.Context, ref ports.AttachmentRef, fn attachment.TranscribeFunc) (ports.AttachmentPart, error) {
	if s.started != nil {
		s.started <- struct{}{}
	}
	if s.block != nil {
		<-s.block
	}
	t, err := fn(ctx, []byte(s.text))
	if err != nil {
		return ports.AttachmentPart{}, err
	}
	return ports.AttachmentPart{ID: ref.ID, Name: ref.Name, Kind: ports.AttachmentAudio, Duration: t.Duration,
		Transcript: &ports.AttachmentTranscript{ID: "t", Decoder: t.Decoder}}, nil
}

func summaryManager(t *testing.T, sums session.Summaries, llm ports.LLM, u session.Usage) *session.Manager {
	t.Helper()
	m, err := session.New(session.Deps{
		Store:     &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}},
		Models:    models{llm: llm, def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		Summaries: sums, Usage: u,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

var logRef = ports.AttachmentRef{ID: "l", Name: "a.log"}

func TestPlanAndMakeASummary(t *testing.T) {
	u := &usage{}
	llm := llmtest.New(llmtest.Text("The summary."))
	m := summaryManager(t, &summaries{text: strings.Repeat("line\n", 100)}, llm, u)
	plan, err := m.PlanSummary(context.Background(), "c", logRef, false)
	// The local model of the settings summarizes.
	if err != nil || plan.Model.Model.Model != "qwen3-32b" || !plan.Model.Local || plan.Chunks != 1 || plan.Steps != 1 || plan.InputTokens < 125 || !plan.Priced {
		t.Fatalf("plan %+v, %v", plan, err)
	}
	var steps []int
	d, err := m.Summarize(context.Background(), "c", logRef, false, func(done, _ int) { steps = append(steps, done) })
	if err != nil || d.ID != "The summary." || d.Chunks != 1 || len(steps) != 2 {
		t.Fatalf("summary %+v, %v, %v", d, err, steps)
	}
	if req, _ := llm.LastRequest(); req.Model != "qwen3-32b" || req.Messages[0].Origin != ports.OriginUser {
		t.Errorf("request %+v", req)
	}
	if len(u.recorded) != 1 || u.recorded[0].InputTokens == 0 {
		t.Errorf("recorded %+v", u.recorded)
	}
	if m.CancelSummary(logRef) {
		t.Error("nothing to cancel")
	}
}

func TestSummaryRefusals(t *testing.T) {
	ctx := context.Background()
	m := summaryManager(t, nil, llmtest.New(), nil)
	if _, err := m.PlanSummary(ctx, "c", logRef, false); err == nil {
		t.Error("plan without summaries")
	}
	if _, err := m.Summarize(ctx, "c", logRef, false, nil); err == nil {
		t.Error("summarize without summaries")
	}
	m = summaryManager(t, &summaries{err: errcode.New(errcode.AttachmentNotFound, "id", "l")}, llmtest.New(), nil)
	if _, err := m.PlanSummary(ctx, "c", logRef, false); !isCode(err, errcode.AttachmentNotFound) {
		t.Errorf("plan of an unknown file: %v", err)
	}
	m = summaryManager(t, &summaries{text: "a"}, llmtest.New(llmtest.Refuse(errors.New("down"))), nil)
	if _, err := m.Summarize(ctx, "c", logRef, false, nil); err == nil {
		t.Error("a failed model call is an error")
	}
}

func TestCancelASummary(t *testing.T) {
	sums := &summaries{text: "a", block: make(chan struct{})}
	m := summaryManager(t, sums, llmtest.New(llmtest.Hang()), &usage{})
	done := make(chan error, 1)
	go func() {
		_, err := m.Summarize(context.Background(), "c", logRef, false, nil)
		done <- err
	}()
	// The summary is registered before it reads the text.
	for !m.CancelSummary(logRef) {
		runtime.Gosched()
	}
	// A second summary of the same file is busy meanwhile.
	if _, err := m.Summarize(context.Background(), "c", logRef, false, nil); !isCode(err, errcode.AgentBusy) {
		t.Errorf("busy: %v", err)
	}
	close(sums.block)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

// A text over the budget with no choice is refused at once, before the
// request starts; its attachments stay registered.
func TestStartRefusesATextOverTheBudget(t *testing.T) {
	h := &held{parts: map[string]ports.AttachmentPart{
		"l": {ID: "l", Name: "a.log", MediaType: "text/plain; charset=utf-8", Kind: ports.AttachmentText},
	}}
	m, err := session.New(session.Deps{
		Store:       &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}},
		Models:      models{llm: llmtest.New(), def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		Attachments: h, Blobs: blobs{"l": []byte(strings.Repeat("line\n", 100))},
		Limits: func() ports.AttachmentLimits { return ports.AttachmentLimits{MaxTextBytes: 100} },
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Start(context.Background(), "c", "Read", logRef)
	if !isCode(err, errcode.AttachmentOverBudget) || len(h.released) != 1 || h.released[0] {
		t.Errorf("error %v, released %v", err, h.released)
	}
}

// The attachment forgotten (removed, discarded) cancels its summary.
func TestForgettingCancelsTheSummary(t *testing.T) {
	sums := &summaries{text: "a", block: make(chan struct{}), started: make(chan struct{}, 1)}
	m := summaryManager(t, sums, llmtest.New(llmtest.Hang()), nil)
	done := make(chan error, 1)
	go func() {
		_, err := m.Summarize(context.Background(), "c", logRef, false, nil)
		done <- err
	}()
	<-sums.started
	sums.forget("l")
	close(sums.block)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("forgotten: %v", err)
	}
}

type failingUsage struct{ *usage }

func (failingUsage) Record(context.Context, ports.ConversationID, string, string, ports.Usage) error {
	return errors.New("disk full")
}

// A usage that cannot be recorded does not fail the summary; the user's
// retry summarizes with the conversation's model.
func TestSummaryUsageNotRecordedAndSelectedModel(t *testing.T) {
	m := summaryManager(t, &summaries{text: "a"}, llmtest.New(llmtest.Text("S.")), failingUsage{&usage{}})
	d, err := m.Summarize(context.Background(), "c", logRef, true, nil)
	if !errors.Is(err, session.ErrUsageNotRecorded) || d.ID != "S." {
		t.Errorf("summary %+v, %v", d, err)
	}
	plan, err := m.PlanSummary(context.Background(), "c", logRef, true)
	if err != nil || plan.Model.Model.Model != "claude-sonnet-5-5" || plan.Model.Local {
		t.Errorf("selected plan %+v, %v", plan, err)
	}
}
