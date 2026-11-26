package acceptance_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/transcribertest"
)

// Dictation steps (E17-14), on the world of the send steps: the interface's
// DictationService transcribes the bytes the composer recorded, on the
// transcriber the session manager is wired with (the transcribertest
// double, set by "a transcription provider is chosen", or the transcriber
// Kleia builds from settings with no choice).

func init() {
	laterSendSteps = append(laterSendSteps, dictationSteps)
}

// webmRecording is a recording as the webview's MediaRecorder writes it:
// the EBML header of a WebM file, then sound.
var webmRecording = []byte("\x1a\x45\xdf\xa3\x01\x00\x00\x00webm kleia dictation")

type dictationWorld struct {
	recording []byte
	text      string
	err       error
	// ready is what asking whether a dictation can be transcribed answered.
	ready error
}

func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// sessionPort is the transcriber the session manager is wired with: the
// dictation uses the same one (cmd/assistant).
func sessionPort(w *sendWorld) (ports.Transcriber, error) {
	var deps session.Deps
	for _, wire := range w.wire {
		wire(&deps)
	}
	if deps.Transcriber == nil {
		return nil, errors.New("no transcriber: the Background chooses a transcription provider")
	}
	return deps.Transcriber, nil
}

// sessionTranscriber is the transcribertest double standing for the chosen
// provider.
func sessionTranscriber(w *sendWorld) (*transcribertest.Fake, error) {
	t, err := sessionPort(w)
	if err != nil {
		return nil, err
	}
	fake, ok := t.(*transcribertest.Fake)
	if !ok {
		return nil, errors.New("no transcription double: no provider is chosen")
	}
	return fake, nil
}

// dictation is the interface's DictationService, over the settings of the
// scenario.
func dictation(w *sendWorld) (*wails.DictationService, error) {
	t, err := sessionPort(w)
	if err != nil {
		return nil, err
	}
	settings := func() ports.Settings { return ports.Settings{Attachments: w.limits, Transcription: w.transcription} }
	return wails.NewDictationService(t, settings), nil
}

// unquoted reads a table cell written between double quotes, so that its
// spaces show.
func unquoted(cell string) string {
	if s, err := strconv.Unquote(cell); err == nil {
		return s
	}
	return cell
}

func dictationSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	var d *dictationWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		d = &dictationWorld{}
		return ctx, nil
	})

	step(sc, `^the transcriber answers the segments:$`, func(table *godog.Table) error {
		fake, err := sessionTranscriber(world())
		if err != nil {
			return err
		}
		t := ports.Transcript{Language: "en", Decoder: "ffmpeg-system"}
		for _, row := range table.Rows[1:] {
			start, err := strconv.ParseFloat(row.Cells[0].Value, 64)
			if err != nil {
				return err
			}
			end, err := strconv.ParseFloat(row.Cells[1].Value, 64)
			if err != nil {
				return err
			}
			t.Segments = append(t.Segments, ports.TranscriptSegment{
				Start: seconds(start), End: seconds(end), Text: unquoted(row.Cells[2].Value),
			})
			t.Duration = seconds(end)
		}
		fake.Answer(t)
		return nil
	})
	step(sc, `^the user recorded a WebM recording$`, func() {
		d.recording = append([]byte(nil), webmRecording...)
	})
	step(sc, `^the recording is empty$`, func() {
		d.recording = nil
	})
	step(sc, `^the recording lasts longer than the (\d+) minutes the settings allow$`, func(minutes int) error {
		fake, err := sessionTranscriber(world())
		if err != nil {
			return err
		}
		world().limits.MaxAudioDuration = time.Duration(minutes) * time.Minute
		fake.Fail(fmt.Errorf("decoded past the limit: %w", ports.ErrAudioTooLong))
		return nil
	})
	step(sc, `^the recording is larger than the (\d+) MB the settings allow per file$`, func(mb int) {
		world().limits.MaxFileBytes = int64(mb) << 20
		d.recording = append(append([]byte(nil), webmRecording...), bytes.Repeat([]byte{7}, mb<<20)...)
	})

	step(sc, `^the user dictates the recording$`, func(ctx context.Context) error {
		svc, err := dictation(world())
		if err != nil {
			return err
		}
		d.text, d.err = svc.Transcribe(ctx, d.recording)
		return nil
	})
	step(sc, `^the interface asks whether a dictation can be transcribed$`, func() error {
		svc, err := dictation(world())
		if err != nil {
			return err
		}
		d.ready = svc.Ready()
		return nil
	})
	step(sc, `^it is told the dictation can be transcribed$`, func() error {
		if d.ready != nil {
			return fmt.Errorf("told %w, want ready", d.ready)
		}
		return nil
	})
	step(sc, `^it is told the code "([^"]+)"$`, func(code string) error {
		if c, ok := errcode.As(d.ready); !ok || string(c.Code) != code {
			return fmt.Errorf("told %w, want the code %s", d.ready, code)
		}
		return nil
	})
	step(sc, `^the user dictates the recording and the interface cancels the call once it runs$`, func(ctx context.Context) error {
		svc, err := dictation(world())
		if err != nil {
			return err
		}
		fake, err := sessionTranscriber(world())
		if err != nil {
			return err
		}
		asked := len(fake.Requests())
		call, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan struct{})
		go func() {
			defer close(done)
			d.text, d.err = svc.Transcribe(call, d.recording)
		}()
		deadline := time.Now().Add(10 * time.Second)
		for len(fake.Requests()) == asked {
			if time.Now().After(deadline) {
				return errors.New("the transcription never ran")
			}
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
		select {
		case <-done:
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("the dictation did not stop")
		}
	})

	step(sc, `^the dictation answers "([^"]*)"$`, func(text string) error {
		if d.err != nil {
			return fmt.Errorf("the dictation failed: %w", d.err)
		}
		if d.text != text {
			return fmt.Errorf("the dictation answered %q, want %q", d.text, text)
		}
		return nil
	})
	step(sc, `^the dictation fails with the code "([^"]+)" and the parameters "([^"]*)"$`, func(code, params string) error {
		c, ok := errcode.As(d.err)
		if !ok || string(c.Code) != code {
			return fmt.Errorf("the dictation answered %q with the error %w, want the code %s", d.text, d.err, code)
		}
		if want := parameters(params); fmt.Sprint(c.Params) != fmt.Sprint(want) && len(c.Params)+len(want) > 0 {
			return fmt.Errorf("parameters %v, want %v", c.Params, want)
		}
		if d.text != "" {
			return fmt.Errorf("a failed dictation answered %q", d.text)
		}
		return nil
	})
	step(sc, `^the transcriber was given the recording, within (\d+) minutes$`, func(minutes int) error {
		fake, err := sessionTranscriber(world())
		if err != nil {
			return err
		}
		reqs := fake.Requests()
		if len(reqs) != 1 {
			return fmt.Errorf("the transcriber was asked %d times, want 1", len(reqs))
		}
		if !bytes.Equal(reqs[0].Data, d.recording) {
			return fmt.Errorf("the transcriber was given %d bytes, not the %d of the recording", len(reqs[0].Data), len(d.recording))
		}
		if want := time.Duration(minutes) * time.Minute; reqs[0].MaxDuration != want {
			return fmt.Errorf("the transcriber was given the limit %s, want %s", reqs[0].MaxDuration, want)
		}
		return nil
	})
	step(sc, `^nothing of the dictation is stored$`, func(ctx context.Context) error {
		w := world()
		blobs, err := w.blobs.List(ctx)
		if err != nil {
			return err
		}
		if len(blobs) != 0 {
			return fmt.Errorf("stored %+v, want nothing", blobs)
		}
		conv, err := w.db.Load(ctx, sendConv)
		if err != nil {
			return err
		}
		if len(conv.Messages) != 0 {
			return fmt.Errorf("the conversation holds %d messages, want none", len(conv.Messages))
		}
		list, err := w.db.List(ctx)
		if err != nil {
			return err
		}
		if len(list) != 1 {
			return fmt.Errorf("%d conversations, want only the one of the scenario", len(list))
		}
		return nil
	})
}
