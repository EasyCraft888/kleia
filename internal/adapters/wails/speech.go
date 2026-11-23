package wails

import (
	"context"
	"errors"
	"strconv"
	"sync"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// SpeechModelEvent is emitted while the speech model downloads (Download),
// with a SpeechModelProgress.
const SpeechModelEvent = "speech:model"

// SpeechModelProgress is the data of SpeechModelEvent: running (with its
// percent), done, failed (with its code) or cancelled.
type SpeechModelProgress struct {
	State   string        `json:"state"`
	Percent int           `json:"percent"`
	Error   *ErrorPayload `json:"error,omitempty"`
}

// SpeechModelNeed is what the speech model of the settings needs before a
// transcription can run: its size ("base", "small", "medium"), the bytes
// still to download, and where they come from.
type SpeechModelNeed struct {
	ModelSize string `json:"modelSize"`
	Size      int64  `json:"size"`
	Source    string `json:"source"`
}

// SpeechModelService offers the speech model of the local transcription
// (ADR 0037): never downloaded by itself, only when the user asks for it,
// one download at a time for every chip waiting for it. The dictation
// (E17-14) reuses it.
type SpeechModelService struct {
	models ports.TranscriptionModels
	emit   func(name string, data any)

	mu     sync.Mutex
	cancel context.CancelFunc
}

// NewSpeechModelService returns the service; emit sends SpeechModelEvent.
func NewSpeechModelService(models ports.TranscriptionModels, emit func(name string, data any)) *SpeechModelService {
	return &SpeechModelService{models: models, emit: emit}
}

// Missing returns what the speech model needs; nil when it is in place. It
// fails with transcription.unavailable when the transcription cannot run on
// this computer, so the dictation says so before recording anything.
func (s *SpeechModelService) Missing() (*SpeechModelNeed, error) {
	if s.models == nil {
		return nil, fail(errcode.New(errcode.TranscriptionUnavailable))
	}
	m, err := s.models.Missing()
	if err != nil {
		return nil, fail(errcode.Wrap(errcode.TranscriptionUnavailable, err))
	}
	if m == nil {
		return nil, nil
	}
	return &SpeechModelNeed{ModelSize: m.ModelSize, Size: m.Size, Source: m.Source}, nil
}

// Download starts the download the user asked for and returns at once: its
// progress, then its outcome, come as SpeechModelEvent. A download already
// running goes on, and this call does nothing. CancelDownload stops it.
func (s *SpeechModelService) Download(ctx context.Context) error {
	if s.models == nil || s.emit == nil {
		return fail(errcode.New(errcode.TranscriptionUnavailable))
	}
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.cancel = cancel
	s.mu.Unlock()
	go func() {
		err := s.models.Download(runCtx, func(percent int) {
			s.emit(SpeechModelEvent, SpeechModelProgress{State: TranscriptionRunning, Percent: percent})
		})
		cancelled := runCtx.Err() != nil
		// Over before it is told: a Download asked on the final event starts
		// a new one.
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
		cancel()
		switch {
		case err == nil:
			s.emit(SpeechModelEvent, SpeechModelProgress{State: TranscriptionDone, Percent: 100})
		case cancelled:
			s.emit(SpeechModelEvent, SpeechModelProgress{State: TranscriptionCancelled})
		default:
			s.emit(SpeechModelEvent, SpeechModelProgress{State: TranscriptionFailed, Error: payload(downloadFailure(err))})
		}
	}()
	return nil
}

// CancelDownload stops the download of the speech model; false if none
// runs. A later Download resumes it.
func (s *SpeechModelService) CancelDownload() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel == nil {
		return false
	}
	s.cancel()
	return true
}

// downloadFailure codes a failed download: the runtime is unavailable.
func downloadFailure(err error) error {
	var missing *ports.ModelMissingError
	if errors.As(err, &missing) {
		return errcode.Wrap(errcode.TranscriptionModelMissing, err,
			"modelSize", missing.ModelSize, "size", strconv.FormatInt(missing.Size, 10), "source", missing.Source)
	}
	return errcode.Wrap(errcode.TranscriptionUnavailable, err)
}
