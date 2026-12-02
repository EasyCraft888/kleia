package wails_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/transcribertest"
)

// The acceptance scenarios (features/attachments/dictation.feature) cover
// the codes; these are the edges they do not reach.
func TestDictationEdges(t *testing.T) {
	ctx := context.Background()
	if _, err := wails.NewDictationService(nil, nil).Transcribe(ctx, []byte("sound")); !hasCode(err, errcode.TranscriptionUnavailable) {
		t.Errorf("no transcriber: %v", err)
	}
	fake := &transcribertest.Fake{}
	service := wails.NewDictationService(fake, nil)
	text, err := service.Transcribe(ctx, []byte("sound"))
	if err != nil || text != "Hello everyone Let us begin" {
		t.Errorf("no settings: %q %v", text, err)
	}
	if requests := fake.Requests(); len(requests) != 1 || requests[0].Language != "" || requests[0].MaxDuration == 0 {
		t.Errorf("request %+v", requests)
	}
	// A language detected, not set, has no parameter.
	fake.Fail(fmt.Errorf("provider: %w", ports.ErrLanguageUnsupported))
	_, err = service.Transcribe(ctx, []byte("sound"))
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.TranscriptionLanguageUnsupported || len(coded.Params) != 0 {
		t.Errorf("detected language: %v", err)
	}
	// A remote transcriber's own codes pass through unchanged.
	for _, kept := range []*errcode.Error{
		errcode.Wrap(errcode.SettingsProviderUnauthorized, ports.ErrTranscriberUnavailable, "id", "openai"),
		errcode.Wrap(errcode.TranscriptionNotConfigured, ports.ErrTranscriberUnavailable),
		errcode.Wrap(errcode.TranscriptionFileTooLarge, ports.ErrTranscriberUnavailable, "limit", "25"),
		errcode.Wrap(errcode.TranscriptionFormatUnsupported, ports.ErrTranscriberUnavailable, "format", "mov"),
	} {
		fake.Fail(fmt.Errorf("remote: %w", kept))
		_, err = service.Transcribe(ctx, []byte("sound"))
		if coded, ok := errcode.As(err); !ok || coded.Code != kept.Code || fmt.Sprint(coded.Params) != fmt.Sprint(kept.Params) {
			t.Errorf("%s: %v", kept.Code, err)
		}
	}
	fake.Fail(errcode.Wrap(errcode.ToolFailed, ports.ErrTranscriberUnavailable))
	if _, err := service.Transcribe(ctx, []byte("sound")); !hasCode(err, errcode.TranscriptionUnavailable) {
		t.Errorf("another code: %v", err)
	}
	fake.Fail(errors.New("provider crashed"))
	if _, err := service.Transcribe(ctx, []byte("sound")); !hasCode(err, errcode.TranscriptionUnavailable) {
		t.Errorf("any failure: %v", err)
	}
}

// Ready tells, before anything is recorded, whether a provider is chosen.
func TestDictationReady(t *testing.T) {
	if err := wails.NewDictationService(nil, nil).Ready(); !hasCode(err, errcode.TranscriptionUnavailable) {
		t.Errorf("no transcriber: %v", err)
	}
	fake := &transcribertest.Fake{}
	if err := wails.NewDictationService(fake, nil).Ready(); !hasCode(err, errcode.TranscriptionNotConfigured) {
		t.Errorf("no settings: %v", err)
	}
	if err := wails.NewDictationService(fake, func() ports.Settings { return ports.Settings{} }).Ready(); !hasCode(err, errcode.TranscriptionNotConfigured) {
		t.Errorf("no choice: %v", err)
	}
	chosen := func() ports.Settings {
		return ports.Settings{Transcription: ports.TranscriptionSettings{CapabilityChoice: ports.CapabilityChoice{Provider: "openai"}}}
	}
	if err := wails.NewDictationService(fake, chosen).Ready(); err != nil {
		t.Errorf("a choice: %v", err)
	}
}

func hasCode(err error, code errcode.Code) bool {
	coded, ok := errcode.As(err)
	return ok && coded.Code == code
}

// The main window allows the microphone only (ADR 0039).
func TestMainWindowPermissions(t *testing.T) {
	permissions := wails.MainWindowPermissions()
	if permissions[application.PermissionMicrophone] != application.PermissionAllow {
		t.Error("the microphone is not allowed")
	}
	for _, kind := range []application.PermissionType{
		application.PermissionCamera, application.PermissionGeolocation,
		application.PermissionNotifications, application.PermissionClipboardRead,
	} {
		if permissions[kind] != application.PermissionDeny {
			t.Errorf("%d is not denied", kind)
		}
	}
}
