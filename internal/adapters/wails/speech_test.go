package wails_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/transcribertest"
)

// speechEvents keeps the events of one name.
type speechEvents struct {
	name string
	mu   sync.Mutex
	got  []any
}

func (r *speechEvents) emit(name string, data any) {
	if name != r.name {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, data)
}

// ended waits for an event that is not running.
func (r *speechEvents) ended(t *testing.T) []wails.SpeechModelProgress {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		var out []wails.SpeechModelProgress
		for _, e := range r.got {
			out = append(out, e.(wails.SpeechModelProgress))
		}
		r.mu.Unlock()
		if n := len(out); n > 0 && out[n-1].State != wails.TranscriptionRunning {
			return out
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the download did not end")
	return nil
}

func TestTheSpeechModelIsOfferedThenDownloaded(t *testing.T) {
	fake := &transcribertest.Fake{}
	rec := &speechEvents{name: wails.SpeechModelEvent}
	svc := wails.NewSpeechModelService(fake, rec.emit)
	if need, err := svc.Missing(); need != nil || err != nil {
		t.Errorf("an installed model: %+v, %v", need, err)
	}
	fake.MissModel(ports.ModelMissingError{ModelSize: "small", Size: 488636416, Source: "https://x"})
	if need, err := svc.Missing(); err != nil || need == nil || *need != (wails.SpeechModelNeed{ModelSize: "small", Size: 488636416, Source: "https://x"}) {
		t.Fatalf("need %+v, %v", need, err)
	}
	if svc.CancelDownload() {
		t.Error("nothing to cancel")
	}
	if err := svc.Download(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := rec.ended(t); len(got) != 3 || got[2].State != wails.TranscriptionDone || fake.Downloads() != 1 || stillMissing(svc) {
		t.Errorf("events %+v, %d downloads", got, fake.Downloads())
	}
}

func TestAFailedDownloadIsCoded(t *testing.T) {
	fake := &transcribertest.Fake{}
	fake.MissModel(ports.ModelMissingError{ModelSize: "small", Size: 1, Source: "https://x"})
	fake.FailDownload(errors.New("connection reset"))
	rec := &speechEvents{name: wails.SpeechModelEvent}
	if err := wails.NewSpeechModelService(fake, rec.emit).Download(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := rec.ended(t)
	if last := got[len(got)-1]; last.State != wails.TranscriptionFailed || last.Error == nil || last.Error.Code != "transcription.unavailable" {
		t.Errorf("events %+v", got)
	}
	if code, _ := sentCodeParams(t, wails.NewSpeechModelService(nil, nil).Download(context.Background())); code != "transcription.unavailable" {
		t.Errorf("no models: %s", code)
	}
	need, err := wails.NewSpeechModelService(nil, nil).Missing()
	if code, _ := sentCodeParams(t, err); need != nil || code != "transcription.unavailable" {
		t.Errorf("no models: %+v, %s", need, code)
	}
}

func stillMissing(svc *wails.SpeechModelService) bool {
	need, err := svc.Missing()
	return need != nil || err != nil
}

func TestAnUnavailableTranscriptionIsCodedBeforeAnyRecording(t *testing.T) {
	fake := &transcribertest.Fake{}
	fake.Unavailable(fmt.Errorf("%w: no runtime for plan9_amd64", ports.ErrTranscriberUnavailable))
	need, err := wails.NewSpeechModelService(fake, nil).Missing()
	if code, _ := sentCodeParams(t, err); need != nil || code != "transcription.unavailable" {
		t.Errorf("%+v, %s", need, code)
	}
}

// slowModels downloads until cancelled.
type slowModels struct{ started chan struct{} }

func (s slowModels) Download(ctx context.Context, _ func(int)) error {
	close(s.started)
	<-ctx.Done()
	return ctx.Err()
}

func (slowModels) Missing() (*ports.ModelMissingError, error) {
	return &ports.ModelMissingError{ModelSize: "small"}, nil
}

func TestOneDownloadAtATimeCanBeCancelled(t *testing.T) {
	models := slowModels{started: make(chan struct{})}
	rec := &speechEvents{name: wails.SpeechModelEvent}
	svc := wails.NewSpeechModelService(models, rec.emit)
	if err := svc.Download(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-models.started
	// A second Download while one runs does nothing.
	if err := svc.Download(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !svc.CancelDownload() {
		t.Fatal("the running download was not cancelled")
	}
	if got := rec.ended(t); len(got) != 1 || got[0].State != wails.TranscriptionCancelled {
		t.Errorf("events %+v", got)
	}
}

func TestTranscribeNeedsAnEmitter(t *testing.T) {
	svc := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParams(t, svc.Transcribe(context.Background(), "", "a", "a.mp3")); code != "internal" {
		t.Errorf("code %s", code)
	}
}

// The transcript of a registered recording is shown read-only; one without
// a transcript is attachment.not_found.
func TestAttachmentTranscript(t *testing.T) {
	ctx := context.Background()
	blobs := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	keeper := attachment.NewKeeper(nil, blobs, nil)
	svc := wails.NewChatService(nil, nil, keeper, nil, nil, wails.WithBlobs(blobs))
	parts, err := keeper.Register(ctx, attachment.File{Name: "memo.mp3", Data: []byte("ID3\x04\x00\x00\x00\x00\x00\x00audio")})
	if err != nil {
		t.Fatal(err)
	}
	id := parts[0].ID
	if code, _ := sentCodeParams(t, func() error { _, err := svc.AttachmentTranscript(ctx, "", id); return err }()); code != "attachment.not_found" {
		t.Errorf("not transcribed: %s", code)
	}
	var fake transcribertest.Fake
	ref := ports.AttachmentRef{ID: id, Name: "memo.mp3"}
	if _, err := keeper.Transcribe(ctx, ref, func(ctx context.Context, data []byte) (ports.Transcript, error) {
		return fake.Transcribe(ctx, ports.TranscribeRequest{Data: data}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	view, err := svc.AttachmentTranscript(ctx, "", id)
	if err != nil || view.DurationSeconds != 6 || len(view.Segments) != 2 || view.Segments[1] != (wails.TranscriptSegmentView{Start: 2.5, End: 6, Text: "Let us begin"}) {
		t.Fatalf("%+v %v", view, err)
	}
	held := keeper.Held([]string{id})[0]
	if err := blobs.Delete(ctx, held.Transcript.ID); err != nil {
		t.Fatal(err)
	}
	if code, _ := sentCodeParams(t, func() error { _, err := svc.AttachmentTranscript(ctx, "", id); return err }()); code != "attachment.not_found" {
		t.Errorf("transcript gone: %s", code)
	}
	if code, _ := sentCodeParams(t, func() error { _, err := svc.AttachmentTranscript(ctx, "", "bad id"); return err }()); code != "attachment.not_found" {
		t.Errorf("bad id: %s", code)
	}
	if code, _ := sentCodeParams(t, func() error {
		_, err := wails.NewChatService(nil, nil, nil, nil, nil).AttachmentTranscript(ctx, "", id)
		return err
	}()); code != "internal" {
		t.Errorf("no store: %s", code)
	}
}
