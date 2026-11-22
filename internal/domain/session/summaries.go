package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Summaries make the texts derived from a registered attachment: the
// summary of a text over the text budget, the transcript of an audio or a
// video, and hold them with the attachment (attachment.Keeper).
type Summaries interface {
	// Text returns the decoded text of a registered text attachment.
	Text(ctx context.Context, ref ports.AttachmentRef) (string, error)
	// Summarize makes the summary with fn, once, and holds its blob.
	Summarize(ctx context.Context, ref ports.AttachmentRef, fn attachment.SummarizeFunc) (ports.AttachmentDerived, error)
	// Transcribe makes the transcript with fn, once, and holds its blob;
	// it returns the part with its transcript and its duration.
	Transcribe(ctx context.Context, ref ports.AttachmentRef, fn attachment.TranscribeFunc) (ports.AttachmentPart, error)
	// OnForget tells fn the id of each attachment no one holds any more.
	OnForget(fn func(id string))
}

// ErrUsageNotRecorded is joined to a summary made whose usage could not be
// recorded: the summary is done, the boundary logs it.
var ErrUsageNotRecorded = errors.New("session : usage of a summary not recorded")

// SummaryPlan is what summarizing a text attachment takes, shown before the
// user confirms it: the model that summarizes, the calls, and the
// estimated tokens (chars/4) and cost.
type SummaryPlan struct {
	Model ModelInfo
	summary.DocumentEstimate
	Cost float64
	// Priced: the model is in the price grid (a local model is free).
	Priced bool
}

// summaryModel is the model that summarizes the attachments of a
// conversation: the first local model configured, otherwise (or when the
// user asks for it, selected) the model of the conversation (the default
// one for a new conversation).
func (m *Manager) summaryModel(ctx context.Context, conv ports.ConversationID, selected bool) (ModelInfo, ports.LLM, error) {
	info, found := ModelInfo{}, false
	for _, a := range m.d.Models.Available() {
		if a.Local && !selected {
			info, found = a, true
			break
		}
	}
	if !found {
		selected, ok, err := m.Selection(ctx, conv)
		if err != nil {
			return ModelInfo{}, nil, err
		}
		if !ok {
			return ModelInfo{}, nil, fmt.Errorf("session : %w", errcode.New(errcode.ModelNotConfigured))
		}
		info = selected
	}
	llm, err := m.d.Models.LLM(info.Provider, info.Model.Model)
	if err != nil {
		return ModelInfo{}, nil, fmt.Errorf("session : %w", errcode.Wrap(errcode.ModelNotConfigured, err))
	}
	return info, llm, nil
}

func (m *Manager) summaries() (Summaries, error) {
	if m.d.Summaries == nil {
		return nil, errors.New("session : no summaries")
	}
	return m.d.Summaries, nil
}

// PlanSummary estimates the summary of a registered text attachment, for
// the conversation conv ("" for a new one), by the summary model, or the
// conversation's when selected: nothing is sent.
func (m *Manager) PlanSummary(ctx context.Context, conv ports.ConversationID, ref ports.AttachmentRef, selected bool) (SummaryPlan, error) {
	sums, err := m.summaries()
	if err != nil {
		return SummaryPlan{}, err
	}
	info, llm, err := m.summaryModel(ctx, conv, selected)
	if err != nil {
		return SummaryPlan{}, err
	}
	text, err := sums.Text(ctx, ref)
	if err != nil {
		return SummaryPlan{}, fmt.Errorf("session : %w", err)
	}
	plan := SummaryPlan{Model: info, DocumentEstimate: summary.EstimateDocument(text, summary.ChunkBytesFor(llm.Capabilities().ContextWindow))}
	plan.Priced = info.Local
	if m.d.Usage != nil {
		var local bool
		plan.Cost, plan.Priced, local = m.d.Usage.Price(info.Provider, info.Model.Model,
			ports.Usage{InputTokens: plan.InputTokens, OutputTokens: plan.OutputTokens})
		plan.Priced = plan.Priced || local
	}
	return plan, nil
}

// Summarize makes the summary of a registered text attachment, by chunked
// map-reduce summaries (summary.SummarizeDocument) with the summary model,
// through the LLM port: it is the user's click, not a tool call, so nothing
// else is confirmed. progress is told each call done, of the total. The
// usage of each call is recorded for the conversation conv ("" for a new
// one), cancelled or not; a failure to record it does not fail the
// summary, which is returned with ErrUsageNotRecorded. selected: the
// conversation's model summarizes, not the local one (the user's retry). A
// summary already made is returned at once; one being made of the same
// bytes is errcode.AgentBusy. CancelSummary, or the attachment forgotten
// (Summaries.OnForget), stops it, with an error rattached to
// context.Canceled.
func (m *Manager) Summarize(ctx context.Context, conv ports.ConversationID, ref ports.AttachmentRef, selected bool, progress func(done, total int)) (ports.AttachmentDerived, error) {
	sums, err := m.summaries()
	if err != nil {
		return ports.AttachmentDerived{}, err
	}
	info, llm, err := m.summaryModel(ctx, conv, selected)
	if err != nil {
		return ports.AttachmentDerived{}, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	key := ref.ID
	m.mu.Lock()
	if _, busy := m.summarizing[key]; busy {
		m.mu.Unlock()
		return ports.AttachmentDerived{}, fmt.Errorf("session : %w", errcode.New(errcode.AgentBusy))
	}
	m.summarizing[key] = cancel
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.summarizing, key)
		m.mu.Unlock()
	}()

	var calls []ports.Usage
	derived, err := sums.Summarize(runCtx, ref, func(ctx context.Context, text string) (attachment.Summary, error) {
		doc, err := summary.SummarizeDocument(ctx, llm, summary.DocumentRequest{
			Model: info.Model.Model, Name: ref.Name, Text: text, Progress: progress,
		})
		calls = doc.Calls
		if err != nil {
			return attachment.Summary{}, fmt.Errorf("session : %w", err)
		}
		return attachment.Summary{Text: doc.Text, Chunks: doc.Chunks}, nil
	})
	recErr := m.record(ctx, conv, info, calls)
	if err != nil {
		return ports.AttachmentDerived{}, fmt.Errorf("session : %w", err)
	}
	return derived, recErr
}

// record records the usage of the calls of a summary; a failure is
// ErrUsageNotRecorded.
func (m *Manager) record(ctx context.Context, conv ports.ConversationID, info ModelInfo, calls []ports.Usage) error {
	if m.d.Usage == nil {
		return nil
	}
	for _, u := range calls {
		if err := m.d.Usage.Record(context.WithoutCancel(ctx), conv, info.Provider, info.Model.Model, u); err != nil {
			return errors.Join(ErrUsageNotRecorded, fmt.Errorf("session : %w", err))
		}
	}
	return nil
}

// CancelSummary stops the summary being made of the bytes of a file; false
// if none is.
func (m *Manager) CancelSummary(ref ports.AttachmentRef) bool { return m.cancelSummaryOf(ref.ID) }

func (m *Manager) cancelSummaryOf(id string) bool {
	m.mu.Lock()
	cancel, ok := m.summarizing[id]
	m.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

// settleText refuses at once, before the request starts, a document the
// model reads as text over the text budget of the model with no choice
// made (attachment.Settle): the interface keeps the message to send and
// asks the user. A PDF without text for a model that does not read PDFs
// is refused as well (attachment.no_text_layer). The agent settles them
// again with the model it calls (and the PDF limits of the request).
func (m *Manager) settleText(ctx context.Context, llm ports.LLM, parts []ports.AttachmentPart) error {
	caps := llm.Capabilities()
	budget := attachment.TextBudget(m.limits(), caps.ContextWindow)
	for _, p := range parts {
		if !attachment.IsDocument(p.Kind) || (p.Kind == ports.AttachmentPDF && caps.PDF) ||
			(p.Derived != nil && p.Derived.Mode == ports.DerivedSummary) || m.d.Blobs == nil {
			continue
		}
		doc, err := attachment.ReadPart(ctx, m.d.Blobs.Get, m.d.Extractor, m.limits(), p)
		if coded, ok := errcode.As(err); ok && coded.Code == errcode.AttachmentNoTextLayer {
			return fmt.Errorf("session : %w", err)
		}
		if err != nil {
			// The agent reports it (a missing blob, an unreadable file).
			continue
		}
		if _, err := attachment.Settle(p, doc.Text, budget); err != nil {
			return fmt.Errorf("session : %w", err)
		}
	}
	return nil
}

func (m *Manager) limits() ports.AttachmentLimits {
	if m.d.Limits == nil {
		return ports.AttachmentLimits{}
	}
	return m.d.Limits()
}
