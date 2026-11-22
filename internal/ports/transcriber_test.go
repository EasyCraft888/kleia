package ports_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestTranscriptText(t *testing.T) {
	for _, tc := range []struct {
		segments []string
		want     string
	}{
		{nil, ""},
		{[]string{"   ", ""}, ""},
		{[]string{" Hello everyone ", "  ", "Let us begin"}, "Hello everyone Let us begin"},
		{[]string{"one"}, "one"},
	} {
		var tr ports.Transcript
		for _, s := range tc.segments {
			tr.Segments = append(tr.Segments, ports.TranscriptSegment{Text: s})
		}
		if got := tr.Text(); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.segments, got, tc.want)
		}
	}
}
