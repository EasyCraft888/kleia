package wails

import (
	"context"
	"errors"
	"log/slog"

	"github.com/easycraft/kleia/internal/domain/session"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// SummaryEvent is emitted while the summary of a text attachment is made
// (Summarize), with a SummaryProgress.
const SummaryEvent = "attachments:summary"

// The states of a summary being made.
const (
	SummaryRunning   = "running"
	SummaryDone      = "done"
	SummaryFailed    = "failed"
	SummaryCancelled = "cancelled"
)

// SummaryProgress is the data of SummaryEvent: the file (id and name),
// its state, the calls done of the total while it runs, the summary once
// done, the code of its failure.
type SummaryProgress struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	State   string        `json:"state"`
	Done    int           `json:"done"`
	Total   int           `json:"total"`
	Derived *DerivedInfo  `json:"derived,omitempty"`
	Error   *ErrorPayload `json:"error,omitempty"`
}

// SummaryEstimate is what summarizing a text attachment takes, shown for
// the user to confirm: the model that summarizes, its calls, the estimated
// tokens and, for a priced remote model, the estimated cost in currency.
type SummaryEstimate struct {
	Provider     string  `json:"provider"`
	Model        string  `json:"model"`
	Local        bool    `json:"local"`
	Chunks       int     `json:"chunks"`
	Steps        int     `json:"steps"`
	InputTokens  int     `json:"inputTokens"`
	OutputTokens int     `json:"outputTokens"`
	Cost         float64 `json:"cost"`
	Priced       bool    `json:"priced"`
	Currency     string  `json:"currency"`
}

// EstimateSummary estimates the summary of the registered text attachment
// id, under name, for the conversation conversationID ("" before the first
// message): the local model when one is configured, otherwise (or when
// selected, the retry the user asks for after the local model failed) the
// model of the conversation. Nothing is sent.
func (s *ChatService) EstimateSummary(ctx context.Context, conversationID, id, name string, selected bool) (SummaryEstimate, error) {
	if err := s.closed(); err != nil {
		return SummaryEstimate{}, err
	}
	plan, err := s.sessions.PlanSummary(ctx, ports.ConversationID(conversationID), ports.AttachmentRef{ID: id, Name: name}, selected)
	if err != nil {
		return SummaryEstimate{}, fail(err)
	}
	return SummaryEstimate{
		Provider: plan.Model.Provider, Model: plan.Model.Model.Model, Local: plan.Model.Local,
		Chunks: plan.Chunks, Steps: plan.Steps, InputTokens: plan.InputTokens, OutputTokens: plan.OutputTokens,
		Cost: plan.Cost, Priced: plan.Priced, Currency: s.currency(),
	}, nil
}

// Summarize starts making the summary of the registered text attachment
// id, under name, once the user confirmed the estimate, and returns at
// once: its progress, then its outcome, come as SummaryEvent. The summary
// is held with the attachment; Send with the "summary" choice sends it.
// CancelSummary stops it. selected: by the conversation's model, as
// EstimateSummary. A usage that could not be recorded is logged; the
// summary is done all the same.
func (s *ChatService) Summarize(ctx context.Context, conversationID, id, name string, selected bool) error {
	if err := s.closed(); err != nil {
		return err
	}
	if s.emit == nil {
		return fail(errors.New("chat: no event emitter"))
	}
	ref := ports.AttachmentRef{ID: id, Name: name}
	emit := func(p SummaryProgress) {
		p.ID, p.Name = id, name
		s.emit(SummaryEvent, p)
	}
	// The call ends at once; the summary runs until done or cancelled.
	runCtx := context.WithoutCancel(ctx)
	go func() {
		d, err := s.sessions.Summarize(runCtx, ports.ConversationID(conversationID), ref, selected, func(done, total int) {
			emit(SummaryProgress{State: SummaryRunning, Done: done, Total: total})
		})
		if errors.Is(err, session.ErrUsageNotRecorded) {
			slog.Warn("summary usage not recorded", "err", err)
			err = nil
		}
		switch coded := Classify(err); {
		case err == nil:
			emit(SummaryProgress{State: SummaryDone, Derived: derivedInfo(&d)})
		case coded.Code == errcode.Cancelled:
			emit(SummaryProgress{State: SummaryCancelled})
		default:
			emit(SummaryProgress{State: SummaryFailed, Error: payload(err)})
		}
	}()
	return nil
}

// CancelSummary stops the summary being made of the bytes id (the file
// name, for the record); false if none is.
func (s *ChatService) CancelSummary(id, name string) (bool, error) {
	if err := s.closed(); err != nil {
		return false, err
	}
	return s.sessions.CancelSummary(ports.AttachmentRef{ID: id, Name: name}), nil
}
