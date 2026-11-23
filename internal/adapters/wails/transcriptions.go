package wails

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// TranscriptionEvent is emitted while the transcript of an audio or a
// video is made (Transcribe), with a TranscriptionProgress.
const TranscriptionEvent = "attachments:transcription"

// The states of a transcription.
const (
	TranscriptionRunning   = "running"
	TranscriptionDone      = "done"
	TranscriptionFailed    = "failed"
	TranscriptionCancelled = "cancelled"
)

// TranscriptionProgress is the data of TranscriptionEvent: the file (id and
// name), its state, its percent while it runs, the duration of the file
// once done, the code of its failure.
type TranscriptionProgress struct {
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	State           string        `json:"state"`
	Percent         int           `json:"percent"`
	DurationSeconds float64       `json:"durationSeconds"`
	Error           *ErrorPayload `json:"error,omitempty"`
}

// Transcribe starts the transcription of the registered audio or video id,
// under name, as the composer does once it is attached, and returns at
// once: its progress, then its outcome, come as TranscriptionEvent. It runs
// on the user's machine, in the language of the settings, within the
// duration limit of the settings; the transcript is held with the
// attachment, and Send gives it to the model. CancelTranscription stops it.
// conversationID is the conversation written to ("" before its first
// message).
func (s *ChatService) Transcribe(ctx context.Context, conversationID, id, name string) error {
	if err := s.closed(); err != nil {
		return err
	}
	if s.emit == nil {
		return fail(errors.New("chat: no event emitter"))
	}
	ref := ports.AttachmentRef{ID: id, Name: name}
	emit := func(p TranscriptionProgress) {
		p.ID, p.Name = id, name
		s.emit(TranscriptionEvent, p)
	}
	language := ""
	if s.settings != nil {
		language = s.settings().Transcription.Language
	}
	_ = conversationID // the transcript belongs to the bytes, not to a conversation
	// The call ends at once; the transcription runs until done or cancelled.
	runCtx := context.WithoutCancel(ctx)
	go func() {
		part, err := s.sessions.Transcribe(runCtx, ref, language, func(percent int) {
			emit(TranscriptionProgress{State: TranscriptionRunning, Percent: percent})
		})
		switch coded := Classify(err); {
		case err == nil:
			emit(TranscriptionProgress{State: TranscriptionDone, Percent: 100, DurationSeconds: part.Duration.Seconds()})
		case coded.Code == errcode.Cancelled:
			emit(TranscriptionProgress{State: TranscriptionCancelled})
		default:
			emit(TranscriptionProgress{State: TranscriptionFailed, Error: payload(err)})
		}
	}()
	return nil
}

// CancelTranscription stops the transcription being made of the bytes id
// (the file name, for the record); false if none is.
func (s *ChatService) CancelTranscription(id, name string) (bool, error) {
	if err := s.closed(); err != nil {
		return false, err
	}
	return s.sessions.CancelTranscription(ports.AttachmentRef{ID: id, Name: name}), nil
}

// TranscriptView is a stored transcript, as the "Show transcript" dialog
// shows it: the duration of the file and its segments, times in seconds.
type TranscriptView struct {
	DurationSeconds float64                 `json:"durationSeconds"`
	Segments        []TranscriptSegmentView `json:"segments"`
}

// TranscriptSegmentView is a stretch of speech, from start to end seconds.
type TranscriptSegmentView struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// AttachmentTranscript returns the transcript of the audio or video id of
// the conversation (or registered for the message being written), read
// only. One with no transcript, or whose transcript is gone, is
// attachment.not_found.
func (s *ChatService) AttachmentTranscript(ctx context.Context, conversation, id string) (TranscriptView, error) {
	if err := s.closed(); err != nil {
		return TranscriptView{}, err
	}
	if s.blobs == nil {
		return TranscriptView{}, fail(errors.New("chat: no attachment store"))
	}
	part, err := s.find(ctx, conversation, id)
	if err != nil {
		return TranscriptView{}, fail(err)
	}
	if part.Transcript == nil {
		return TranscriptView{}, fail(notFound(id))
	}
	data, err := s.blobs.Get(ctx, part.Transcript.ID)
	if errors.Is(err, ports.ErrAttachmentNotFound) {
		return TranscriptView{}, fail(notFound(id))
	}
	if err != nil {
		return TranscriptView{}, fail(fmt.Errorf("chat: %w", err))
	}
	t, err := attachment.DecodeTranscript(data)
	if err != nil {
		return TranscriptView{}, fail(fmt.Errorf("chat: %w", err))
	}
	view := TranscriptView{DurationSeconds: t.Duration.Seconds(), Segments: make([]TranscriptSegmentView, len(t.Segments))}
	for i, seg := range t.Segments {
		view.Segments[i] = TranscriptSegmentView{Start: seg.Start.Seconds(), End: seg.End.Seconds(), Text: seg.Text}
	}
	return view, nil
}
