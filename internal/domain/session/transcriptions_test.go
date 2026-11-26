package session_test

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/ports/transcribertest"
)

var memoRef = ports.AttachmentRef{ID: "m", Name: "memo.mp3"}

func transcriptionManager(t *testing.T, sums session.Summaries, tr ports.Transcriber, limits ports.AttachmentLimits) *session.Manager {
	t.Helper()
	m, err := session.New(session.Deps{
		Store:       &memStore{convs: map[ports.ConversationID]ports.Conversation{}},
		Models:      models{llm: llmtest.New()},
		Summaries:   sums,
		Transcriber: tr,
		Limits:      func() ports.AttachmentLimits { return limits },
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTranscribeGivesTheBytesWithinTheLimit(t *testing.T) {
	fake := &transcribertest.Fake{}
	m := transcriptionManager(t, &summaries{text: "bytes"}, fake, ports.AttachmentLimits{MaxAudioDuration: 15 * time.Minute})
	var steps []int
	part, err := m.Transcribe(context.Background(), memoRef, "fr", func(p int) { steps = append(steps, p) })
	if err != nil || part.Duration != 6*time.Second || part.Transcript == nil || len(steps) != 2 {
		t.Fatalf("%+v %v %v", part, err, steps)
	}
	if r := fake.Requests(); len(r) != 1 || string(r[0].Data) != "bytes" || r[0].Language != "fr" || r[0].MaxDuration != 15*time.Minute {
		t.Errorf("requests %+v", r)
	}
	// The default limit: an hour.
	m = transcriptionManager(t, &summaries{text: "bytes"}, fake, ports.AttachmentLimits{})
	if _, err := m.Transcribe(context.Background(), memoRef, "", nil); err != nil || fake.Requests()[1].MaxDuration != time.Hour {
		t.Errorf("%v %+v", err, fake.Requests())
	}
	if m.CancelTranscription(memoRef) {
		t.Error("nothing to cancel")
	}
}

func TestTranscriptionFailuresAreCoded(t *testing.T) {
	missing := &ports.ModelMissingError{ModelSize: "small", Size: 488636416, Source: "https://x/ggml-small.bin"}
	for _, c := range []struct {
		err    error
		code   errcode.Code
		params map[string]string
	}{
		{ports.ErrTranscriberUnavailable, errcode.TranscriptionUnavailable, nil},
		{errors.New("anything"), errcode.TranscriptionUnavailable, nil},
		{ports.ErrAudioUnreadable, errcode.AttachmentAudioUnreadable, map[string]string{"name": "memo.mp3"}},
		{ports.ErrAudioTooLong, errcode.AttachmentTooLong, map[string]string{"name": "memo.mp3", "limit": "15"}},
		{ports.ErrLanguageUnsupported, errcode.TranscriptionLanguageUnsupported, map[string]string{"language": "xx"}},
		{missing, errcode.TranscriptionModelMissing, map[string]string{"modelSize": "small", "size": "488636416", "source": "https://x/ggml-small.bin"}},
		// A remote transcriber's own codes pass through unchanged.
		{errcode.Wrap(errcode.SettingsProviderUnauthorized, ports.ErrTranscriberUnavailable, "id", "openai"),
			errcode.SettingsProviderUnauthorized, map[string]string{"id": "openai"}},
		{errcode.Wrap(errcode.SettingsProviderUnsupported, ports.ErrTranscriberUnavailable, "id", "openai", "capability", "transcription"),
			errcode.SettingsProviderUnsupported, map[string]string{"id": "openai", "capability": "transcription"}},
		{errcode.Wrap(errcode.TranscriptionFileTooLarge, ports.ErrTranscriberUnavailable, "limit", "25"),
			errcode.TranscriptionFileTooLarge, map[string]string{"limit": "25"}},
		{errcode.Wrap(errcode.TranscriptionFormatUnsupported, ports.ErrTranscriberUnavailable, "format", "mov"),
			errcode.TranscriptionFormatUnsupported, map[string]string{"format": "mov"}},
		// Another coded failure is still the transcription's.
		{errcode.Wrap(errcode.ToolFailed, ports.ErrTranscriberUnavailable), errcode.TranscriptionUnavailable, nil},
	} {
		fake := &transcribertest.Fake{}
		fake.Fail(c.err)
		m := transcriptionManager(t, &summaries{text: "bytes"}, fake, ports.AttachmentLimits{MaxAudioDuration: 15 * time.Minute})
		_, err := m.Transcribe(context.Background(), memoRef, "xx", nil)
		coded, ok := errcode.As(err)
		if !ok || coded.Code != c.code || len(coded.Params) != len(c.params) {
			t.Errorf("%v: %v, want %s %v", c.err, err, c.code, c.params)
			continue
		}
		for k, v := range c.params {
			if coded.Params[k] != v {
				t.Errorf("%v: %s=%q, want %q", c.err, k, coded.Params[k], v)
			}
		}
	}
}

// A language the model detected and does not know is not named.
func TestAnUnsupportedDetectedLanguageIsNotNamed(t *testing.T) {
	fake := &transcribertest.Fake{}
	fake.Fail(ports.ErrLanguageUnsupported)
	_, err := transcriptionManager(t, &summaries{text: "bytes"}, fake, ports.AttachmentLimits{}).Transcribe(context.Background(), memoRef, "", nil)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.TranscriptionLanguageUnsupported || len(coded.Params) != 0 {
		t.Errorf("%v", err)
	}
}

func TestTranscribeRefusals(t *testing.T) {
	ctx := context.Background()
	if _, err := transcriptionManager(t, nil, &transcribertest.Fake{}, ports.AttachmentLimits{}).Transcribe(ctx, memoRef, "", nil); err == nil {
		t.Error("transcribed without summaries")
	}
	_, err := transcriptionManager(t, &summaries{}, nil, ports.AttachmentLimits{}).Transcribe(ctx, memoRef, "", nil)
	if !isCode(err, errcode.TranscriptionUnavailable) {
		t.Errorf("no transcriber: %v", err)
	}
}

func TestCancelATranscription(t *testing.T) {
	sums := &summaries{text: "a", block: make(chan struct{}), started: make(chan struct{}, 2)}
	m := transcriptionManager(t, sums, &transcribertest.Fake{Block: make(chan struct{})}, ports.AttachmentLimits{})
	done := make(chan error, 1)
	go func() {
		_, err := m.Transcribe(context.Background(), memoRef, "", nil)
		done <- err
	}()
	for !m.CancelTranscription(memoRef) {
		runtime.Gosched()
	}
	// The same bytes are busy meanwhile.
	if _, err := m.Transcribe(context.Background(), memoRef, "", nil); !isCode(err, errcode.AgentBusy) {
		t.Errorf("busy: %v", err)
	}
	close(sums.block)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

// The attachment forgotten (removed, discarded) cancels its transcription.
func TestForgettingCancelsTheTranscription(t *testing.T) {
	sums := &summaries{text: "a", started: make(chan struct{}, 1)}
	m := transcriptionManager(t, sums, &transcribertest.Fake{Block: make(chan struct{})}, ports.AttachmentLimits{})
	done := make(chan error, 1)
	go func() {
		_, err := m.Transcribe(context.Background(), memoRef, "", nil)
		done <- err
	}()
	// Registered before the Keeper is called.
	<-sums.started
	sums.forget("m")
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("forgotten: %v", err)
	}
}
