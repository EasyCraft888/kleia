// Package transcribertest is a double of the transcription port for the
// tests of its consumers: it answers a scripted transcript, or a scripted
// failure, and records what it was asked.
package transcribertest

import (
	"context"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Fake is a ports.Transcriber and a ports.TranscriptionModels. The zero
// value answers DefaultTranscript, with the model installed.
type Fake struct {
	mu          sync.Mutex
	transcript  *ports.Transcript
	err         error
	missing     *ports.ModelMissingError
	unavailable error
	downloadErr error
	requests    []ports.TranscribeRequest
	downloads   int
	// Block, if set, is waited for (or the context) before answering: a
	// slow transcription the test can cancel.
	Block <-chan struct{}
}

// DefaultTranscript is what a Fake answers by default.
var DefaultTranscript = ports.Transcript{
	Language: "en",
	Duration: 6 * time.Second,
	Segments: []ports.TranscriptSegment{
		{Start: 0, End: 2500 * time.Millisecond, Text: "Hello everyone"},
		{Start: 2500 * time.Millisecond, End: 6 * time.Second, Text: "Let us begin"},
	},
	Decoder: "ffmpeg-downloaded",
}

// Answer sets the transcript the Fake returns.
func (f *Fake) Answer(t ports.Transcript) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transcript = &t
}

// Fail makes every transcription fail with err.
func (f *Fake) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// MissModel makes the model missing until Download succeeds.
func (f *Fake) MissModel(m ports.ModelMissingError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.missing = &m
}

// Unavailable makes Missing fail with err: the transcription cannot run
// here at all.
func (f *Fake) Unavailable(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unavailable = err
}

// FailDownload makes the next Download fail with err.
func (f *Fake) FailDownload(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.downloadErr = err
}

// Requests are the transcriptions asked for, in order.
func (f *Fake) Requests() []ports.TranscribeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ports.TranscribeRequest(nil), f.requests...)
}

// Downloads counts the calls of Download that fetched the model.
func (f *Fake) Downloads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.downloads
}

// Transcribe records the request, then answers.
func (f *Fake) Transcribe(ctx context.Context, req ports.TranscribeRequest, progress func(int)) (ports.Transcript, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	missing, err, block := f.missing, f.err, f.Block
	t := DefaultTranscript
	if f.transcript != nil {
		t = *f.transcript
	}
	f.mu.Unlock()
	if missing != nil {
		return ports.Transcript{}, missing
	}
	if err != nil {
		return ports.Transcript{}, err
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ports.Transcript{}, ctx.Err() //nolint:wrapcheck // the caller's own cancellation
		}
	}
	if progress != nil {
		progress(0)
		progress(100)
	}
	return t, nil
}

// Download installs the model, reporting 0 then 100.
func (f *Fake) Download(ctx context.Context, progress func(int)) error {
	if err := ctx.Err(); err != nil {
		return err //nolint:wrapcheck // the caller's own cancellation
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.downloadErr; err != nil {
		f.downloadErr = nil // only the next Download fails
		return err
	}
	if f.missing == nil {
		return nil
	}
	if progress != nil {
		progress(0)
		progress(100)
	}
	f.missing = nil
	f.downloads++
	return nil
}

// Missing returns the model still to download, or nil; the error set by
// Unavailable, if any.
func (f *Fake) Missing() (*ports.ModelMissingError, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unavailable != nil {
		return nil, f.unavailable
	}
	return f.missing, nil
}

var (
	_ ports.Transcriber         = (*Fake)(nil)
	_ ports.TranscriptionModels = (*Fake)(nil)
)
