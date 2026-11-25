package transcribe

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestLinesAndRender(t *testing.T) {
	if Lines(ports.Transcript{Segments: []ports.TranscriptSegment{{Text: "  "}}}) != "[no speech detected]" {
		t.Fatal("no speech")
	}
	long := strings.Repeat("x", MaxChars+10)
	out := render(ports.Note{ID: "n1", Title: "T"}, ports.Transcript{Duration: 3661 * time.Second}, long)
	if !strings.Contains(out, "01:01:01") || !strings.Contains(out, "the note holds all of it") || orUnknown("") != "unknown" {
		t.Fatalf("%s", out[:120])
	}
}

func TestFailureCodes(t *testing.T) {
	ctx := context.Background()
	for err, want := range map[error]errcode.Code{
		ports.ErrAudioUnreadable:        errcode.AttachmentAudioUnreadable,
		ports.ErrLanguageUnsupported:    errcode.TranscriptionLanguageUnsupported,
		ports.ErrTranscriberUnavailable: errcode.TranscriptionUnavailable,
	} {
		if c, ok := errcode.As(failure(ctx, err, "a.mp3", "fr", time.Hour)); !ok || c.Code != want {
			t.Errorf("%v: %v", err, c)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := failure(cancelled, ports.ErrAudioUnreadable, "a", "", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	if maxMinutes(ports.Settings{}) != DefaultMaxMinutes {
		t.Fatal("default limit")
	}
}
