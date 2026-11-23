package transcribertest_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/transcribertest"
)

func TestDefaultAnswerAndRecording(t *testing.T) {
	var f transcribertest.Fake
	var seen []int
	got, err := f.Transcribe(context.Background(), ports.TranscribeRequest{Data: []byte("a.mp3"), Language: "fr"}, func(p int) { seen = append(seen, p) })
	if err != nil || len(got.Segments) != 2 || got.Language != "en" {
		t.Fatalf("%+v %v", got, err)
	}
	if r := f.Requests(); len(r) != 1 || string(r[0].Data) != "a.mp3" || r[0].Language != "fr" {
		t.Errorf("requests %+v", r)
	}
	if len(seen) != 2 || seen[1] != 100 {
		t.Errorf("progress %v", seen)
	}
	f.Answer(ports.Transcript{Language: "fr"})
	if got, _ := f.Transcribe(context.Background(), ports.TranscribeRequest{}, nil); got.Language != "fr" {
		t.Errorf("%+v", got)
	}
	f.Fail(ports.ErrAudioUnreadable)
	if _, err := f.Transcribe(context.Background(), ports.TranscribeRequest{}, nil); !errors.Is(err, ports.ErrAudioUnreadable) {
		t.Errorf("%v", err)
	}
}

func TestMissingModelThenDownload(t *testing.T) {
	var f transcribertest.Fake
	f.MissModel(ports.ModelMissingError{ModelSize: "small", Size: 10, Source: "https://x"})
	_, err := f.Transcribe(context.Background(), ports.TranscribeRequest{}, nil)
	var miss *ports.ModelMissingError
	if m, merr := f.Missing(); !errors.As(err, &miss) || miss.Size != 10 || m == nil || merr != nil {
		t.Fatalf("%v", err)
	}
	f.FailDownload(errors.New("down"))
	if err := f.Download(context.Background(), nil); err == nil {
		t.Error("the scripted failure was lost")
	}
	f.FailDownload(nil)
	var last int
	if err := f.Download(context.Background(), func(p int) { last = p }); err != nil || last != 100 || f.Downloads() != 1 || missing(t, &f) != nil {
		t.Errorf("%v %d", err, last)
	}
	if _, err := f.Transcribe(context.Background(), ports.TranscribeRequest{}, nil); err != nil {
		t.Errorf("%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.Download(ctx, nil); err == nil {
		t.Error("a cancelled download succeeded")
	}
}

func TestBlockedTranscriptionCanBeCancelled(t *testing.T) {
	block := make(chan struct{})
	f := transcribertest.Fake{Block: block}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := f.Transcribe(ctx, ports.TranscribeRequest{}, nil); done <- err }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still blocked")
	}
	close(block)
	if _, err := f.Transcribe(context.Background(), ports.TranscribeRequest{}, nil); err != nil {
		t.Error(err)
	}
}

func missing(t *testing.T, f *transcribertest.Fake) *ports.ModelMissingError {
	t.Helper()
	m, err := f.Missing()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestUnavailableFailsMissing(t *testing.T) {
	var f transcribertest.Fake
	f.MissModel(ports.ModelMissingError{ModelSize: "small", Size: 10})
	f.Unavailable(ports.ErrTranscriberUnavailable)
	if m, err := f.Missing(); m != nil || !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("%+v, %v", m, err)
	}
}
