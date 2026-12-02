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
func (service *ChatService) Transcribe(ctx context.Context, conversationID, id, name string) error {
	if service.emit == nil {
		return fail(errors.New("chat: no event emitter"))
	}
	reference := ports.AttachmentRef{ID: id, Name: name}
	emit := func(progress TranscriptionProgress) {
		progress.ID, progress.Name = id, name
		service.emit(TranscriptionEvent, progress)
	}
	language := ""
	if service.settings != nil {
		language = service.settings().Transcription.Language
	}
	_ = conversationID // the transcript belongs to the bytes, not to a conversation
	// The call ends at once; the transcription runs until done or cancelled.
	runCtx := context.WithoutCancel(ctx)
	go func() {
		part, err := service.sessions.Transcribe(runCtx, reference, language, func(percent int) {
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
func (service *ChatService) CancelTranscription(id, name string) bool {
	return service.sessions.CancelTranscription(ports.AttachmentRef{ID: id, Name: name})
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
func (service *ChatService) AttachmentTranscript(ctx context.Context, conversation, id string) (TranscriptView, error) {
	if service.blobs == nil {
		return TranscriptView{}, fail(errors.New("chat: no attachment store"))
	}
	part, err := service.find(ctx, conversation, id)
	if err != nil {
		return TranscriptView{}, fail(err)
	}
	if part.Transcript == nil {
		return TranscriptView{}, fail(notFound(id))
	}
	data, err := service.blobs.Get(ctx, part.Transcript.ID)
	if errors.Is(err, ports.ErrAttachmentNotFound) {
		return TranscriptView{}, fail(notFound(id))
	}
	if err != nil {
		return TranscriptView{}, fail(fmt.Errorf("chat: %w", err))
	}
	transcript, err := attachment.DecodeTranscript(data)
	if err != nil {
		return TranscriptView{}, fail(fmt.Errorf("chat: %w", err))
	}
	view := TranscriptView{DurationSeconds: transcript.Duration.Seconds(), Segments: make([]TranscriptSegmentView, len(transcript.Segments))}
	for i, segment := range transcript.Segments {
		view.Segments[i] = TranscriptSegmentView{Start: segment.Start.Seconds(), End: segment.End.Seconds(), Text: segment.Text}
	}
	return view, nil
}
