package attachment_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/transcribertest"
)

// mp3 is the content of an MP3 recording (an ID3 tag).
const mp3 = "ID3\x04\x00\x00\x00\x00\x00\x00audio"

var memo = ports.AttachmentRef{ID: mp3, Name: "memo.mp3"}

func registerMemo(t *testing.T, k *attachment.Keeper) {
	t.Helper()
	if _, err := k.Register(context.Background(), attachment.File{Name: "memo.mp3", Data: []byte(mp3)}); err != nil {
		t.Fatal(err)
	}
}

// fake transcribes with transcribertest, counting its calls.
func fake(calls *int) attachment.TranscribeFunc {
	return func(ctx context.Context, data []byte) (ports.Transcript, error) {
		*calls++
		if string(data) != mp3 {
			return ports.Transcript{}, errors.New("not the bytes of the file")
		}
		var f transcribertest.Fake
		return f.Transcribe(ctx, ports.TranscribeRequest{Data: data}, nil)
	}
}

func TestTheTranscriptIsRenderedForTheModel(t *testing.T) {
	data, err := attachment.EncodeTranscript(transcribertest.DefaultTranscript)
	if err != nil {
		t.Fatal(err)
	}
	back, err := attachment.DecodeTranscript(data)
	if err != nil || back.Duration != 6*time.Second || len(back.Segments) != 2 || back.Segments[1].Start != 2500*time.Millisecond {
		t.Fatalf("%+v %v", back, err)
	}
	if got := attachment.RenderTranscript(back); got != "[00:00:00] Hello everyone\n[00:00:02] Let us begin\n" {
		t.Errorf("%q", got)
	}
	silent := ports.Transcript{Segments: []ports.TranscriptSegment{{Text: "  "}}}
	if got := attachment.RenderTranscript(silent); got != attachment.NoSpeech+"\n" {
		t.Errorf("silence %q", got)
	}
	if got := attachment.Clock(3*time.Hour + 2*time.Minute + 9500*time.Millisecond); got != "03:02:09" {
		t.Errorf("clock %s", got)
	}
	if got := attachment.TranscriptText("a\"b.mp3", "[00:00:00] hi\n"); got != "<file name=\"a&quot;b.mp3\" transcript=\"true\">\n[00:00:00] hi\n</file>" {
		t.Errorf("%q", got)
	}
	if got := attachment.TruncatedTranscriptText("a.mp3", "[00:00:00] hi", 1, 9); got !=
		"<file name=\"a.mp3\" transcript=\"true\" truncated=\"true\">\n[00:00:00] hi\n[… truncated: showing 1 of 9 lines]\n</file>" {
		t.Errorf("%q", got)
	}
	if _, err := attachment.DecodeTranscript([]byte("not json")); err == nil {
		t.Error("a blob that is not a transcript decoded")
	}
}

func TestTranscribeHoldsTheTranscriptWithTheBytes(t *testing.T) {
	ctx := context.Background()
	blobs := newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(newMemConvs(), blobs, nil)
	registerMemo(t, k)
	// Not sent until transcribed.
	if c := code(t, func() error { _, err := k.Claim([]ports.AttachmentRef{memo}); return err }()); c.Code != errcode.AttachmentTranscriptMissing || c.Params["name"] != "memo.mp3" {
		t.Fatalf("claim %v", c)
	}
	if c := code(t, func() error { _, err := k.Peek([]ports.AttachmentRef{memo}); return err }()); c.Code != errcode.AttachmentTranscriptMissing {
		t.Fatalf("peek %v", c)
	}
	var calls int
	part, err := k.Transcribe(ctx, memo, fake(&calls))
	if err != nil || part.Transcript == nil || part.Duration != 6*time.Second || part.TextBytes != int64(len("[00:00:00] Hello everyone\n[00:00:02] Let us begin\n")) {
		t.Fatalf("%+v %v", part, err)
	}
	if part.Transcript.Decoder != "ffmpeg-downloaded" || !blobs.has(part.Transcript.ID) {
		t.Errorf("transcript %+v", part.Transcript)
	}
	// Held: not transcribed again, and its text is the document text.
	if again, err := k.Transcribe(ctx, memo, fake(&calls)); err != nil || calls != 1 || again.Transcript.ID != part.Transcript.ID {
		t.Errorf("again %+v %v (%d calls)", again, err, calls)
	}
	if text, err := k.Text(ctx, memo); err != nil || text != "[00:00:00] Hello everyone\n[00:00:02] Let us begin\n" {
		t.Errorf("text %q %v", text, err)
	}
	// The same bytes attached again keep it.
	registered, err := k.Register(ctx, attachment.File{Name: "copy.mp3", Data: []byte(mp3)})
	if err != nil || registered[0].Transcript == nil || registered[0].Duration != 6*time.Second {
		t.Errorf("registered again %+v %v", registered, err)
	}
	claimed, err := k.Claim([]ports.AttachmentRef{memo})
	if err != nil || claimed[0].Transcript == nil {
		t.Fatalf("claim %+v %v", claimed, err)
	}
	k.Release(ctx, []ports.AttachmentRef{memo}, false)
	// Removed by everyone: the transcript goes with the bytes.
	for _, name := range []string{"memo.mp3", "copy.mp3"} {
		if err := k.Unregister(ctx, mp3, name); err != nil {
			t.Fatal(err)
		}
	}
	if blobs.has(part.Transcript.ID) || blobs.has(mp3) {
		t.Error("the blobs of a removed recording are still stored")
	}
}

func TestTranscribeReusesASavedTranscript(t *testing.T) {
	ctx := context.Background()
	blobs := newLockedBlobs(time.Time{})
	convs := newMemConvs()
	k := attachment.NewKeeper(convs, blobs, nil)
	blob, err := attachment.EncodeTranscript(transcribertest.DefaultTranscript)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := blobs.Put(ctx, blob)
	if err != nil {
		t.Fatal(err)
	}
	convs.transcripts = map[string]ports.AttachmentTranscript{mp3: {ID: saved, Decoder: "ffmpeg-downloaded"}}
	convs.save("c", mp3, saved)
	registerMemo(t, k)
	var calls int
	part, err := k.Transcribe(ctx, memo, fake(&calls))
	if err != nil || calls != 0 || part.Transcript.ID != saved || part.Duration != 6*time.Second {
		t.Fatalf("%+v %v (%d calls)", part, err, calls)
	}
	// A saved transcript whose blob is gone, or does not decode, is made again.
	for name, setup := range map[string]func(){
		"gone": func() { _ = blobs.Delete(ctx, saved) },
		"damaged": func() {
			_, _ = blobs.Put(ctx, []byte("damaged"))
			convs.transcripts[mp3] = ports.AttachmentTranscript{ID: "damaged"}
		},
		"no store": func() {},
	} {
		t.Run(name, func(t *testing.T) {
			setup()
			var store ports.ConversationStore = convs
			if name == "no store" {
				store = nil
			}
			k := attachment.NewKeeper(store, blobs, nil)
			registerMemo(t, k)
			calls = 0
			if _, err := k.Transcribe(ctx, memo, fake(&calls)); err != nil || calls != 1 {
				t.Errorf("%v (%d calls)", err, calls)
			}
		})
	}
	convs.err = errors.New("database down")
	k = attachment.NewKeeper(convs, blobs, nil)
	registerMemo(t, k)
	if _, err := k.Transcribe(ctx, memo, fake(&calls)); err == nil {
		t.Error("a failing store was ignored")
	}
}

func TestTranscribeRefusals(t *testing.T) {
	ctx := context.Background()
	blobs := newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(newMemConvs(), blobs, nil)
	var calls int
	if c := code(t, func() error { _, err := k.Transcribe(ctx, memo, fake(&calls)); return err }()); c.Code != errcode.AttachmentNotFound {
		t.Errorf("unregistered %v", c)
	}
	if _, err := k.Register(ctx, text("a.txt", "a")); err != nil {
		t.Fatal(err)
	}
	if c := code(t, func() error { _, err := k.Transcribe(ctx, refs("a")[0], fake(&calls)); return err }()); c.Code != errcode.AttachmentAudioUnreadable {
		t.Errorf("a text %v", c)
	}
	registerMemo(t, k)
	failure := errors.New("whisper failed")
	if _, err := k.Transcribe(ctx, memo, func(context.Context, []byte) (ports.Transcript, error) { return ports.Transcript{}, failure }); !errors.Is(err, failure) {
		t.Errorf("failure %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := k.Transcribe(cancelled, memo, fake(&calls)); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled %v", err)
	}
	// Removed while it is transcribed: no transcript is kept.
	if _, err := k.Transcribe(ctx, memo, func(ctx context.Context, _ []byte) (ports.Transcript, error) {
		if err := k.Unregister(ctx, mp3, "memo.mp3"); err != nil {
			return ports.Transcript{}, err
		}
		return transcribertest.DefaultTranscript, nil
	}); err == nil {
		t.Error("a removed recording got a transcript")
	}
	if stored, _ := blobs.List(ctx); len(stored) != 1 {
		t.Errorf("stored %+v: want the text file only", stored)
	}
	// Its blob gone, the recording cannot be transcribed.
	registerMemo(t, k)
	_ = blobs.Delete(ctx, mp3)
	if c := code(t, func() error { _, err := k.Transcribe(ctx, memo, fake(&calls)); return err }()); c.Code != errcode.AttachmentNotFound {
		t.Errorf("blob gone %v", c)
	}
}

func TestReadPartOfAnAudio(t *testing.T) {
	ctx := context.Background()
	get := func(context.Context, string) ([]byte, error) { return nil, errors.New("down") }
	p := ports.AttachmentPart{ID: mp3, Name: "memo.mp3", Kind: ports.AttachmentAudio}
	if c := code(t, func() error { _, err := attachment.ReadPart(ctx, get, nil, ports.AttachmentLimits{}, p); return err }()); c.Code != errcode.AttachmentTranscriptMissing {
		t.Errorf("%v", c)
	}
	p.Transcript = &ports.AttachmentTranscript{ID: "t"}
	if _, err := attachment.ReadPart(ctx, get, nil, ports.AttachmentLimits{}, p); err == nil {
		t.Error("a failing store was ignored")
	}
	bad := func(context.Context, string) ([]byte, error) { return []byte("{"), nil }
	if _, err := attachment.ReadPart(ctx, bad, nil, ports.AttachmentLimits{}, p); err == nil {
		t.Error("a damaged transcript was read")
	}
	if _, err := attachment.ReadPart(ctx, get, nil, ports.AttachmentLimits{}, ports.AttachmentPart{ID: "x", Kind: ports.AttachmentText}); err == nil {
		t.Error("a failing store was ignored for a text")
	}
	if !attachment.IsDocument(ports.AttachmentVideo) || attachment.IsTranscribed(ports.AttachmentPDF) {
		t.Error("a video is read as its transcript, a PDF is not")
	}
	if d := attachment.DefaultLimits().MaxAudioDuration; d != time.Hour || attachment.EffectiveLimits(ports.AttachmentLimits{}).MaxAudioDuration != d {
		t.Errorf("default duration limit %s", d)
	}
}

// A transcript held with its registration is spared by the sweep and by the
// deletion of a conversation that referenced it, and goes with the bytes at
// quit when they were never sent.
func TestAHeldTranscriptLivesWithItsRegistration(t *testing.T) {
	ctx := context.Background()
	blobs := newLockedBlobs(time.Time{}) // stored long ago: past the grace
	convs := newMemConvs()
	k := attachment.NewKeeper(convs, blobs, nil)
	registerMemo(t, k)
	var calls int
	part, err := k.Transcribe(ctx, memo, fake(&calls))
	if err != nil {
		t.Fatal(err)
	}
	transcript := part.Transcript.ID
	if err := k.Sweep(ctx, time.Now(), attachment.SweepGrace); err != nil {
		t.Fatal(err)
	}
	if !blobs.has(transcript) || !blobs.has(mp3) {
		t.Fatal("the sweep deleted a held transcript")
	}
	if err := k.Discard(ctx); err != nil {
		t.Fatal(err)
	}
	if blobs.has(transcript) || blobs.has(mp3) {
		t.Error("an unsent transcript outlived the quit")
	}
}

func TestDeletingAConversationSparesAnAdoptedTranscript(t *testing.T) {
	ctx := context.Background()
	blobs := newLockedBlobs(time.Time{})
	convs := newMemConvs()
	k := attachment.NewKeeper(convs, blobs, nil)
	blob, err := attachment.EncodeTranscript(transcribertest.DefaultTranscript)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := blobs.Put(ctx, blob)
	if err != nil {
		t.Fatal(err)
	}
	// A saved message sent the recording with its transcript.
	if _, err := blobs.Put(ctx, []byte(mp3)); err != nil {
		t.Fatal(err)
	}
	convs.save("c", mp3, saved)
	convs.transcripts = map[string]ports.AttachmentTranscript{mp3: {ID: saved}}
	// Attached again: the transcript is adopted, then the conversation goes.
	registerMemo(t, k)
	var calls int
	if part, err := k.Transcribe(ctx, memo, fake(&calls)); err != nil || calls != 0 || part.Transcript.ID != saved {
		t.Fatalf("%+v %v (%d calls)", part, err, calls)
	}
	if err := k.DeleteConversation(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if !blobs.has(saved) || !blobs.has(mp3) {
		t.Error("deleting the conversation removed a transcript still held")
	}
}
