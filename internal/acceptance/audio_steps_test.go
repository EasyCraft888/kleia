package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/transcribertest"
)

// Audio and video steps (E17-13), on the world of the send steps: the
// interface's ChatService starts the transcription of a registered audio or
// video, as the composer does once it is attached. The chosen provider is
// the transcribertest double; with no provider chosen (E38-16), the
// session manager gets the transcriber Kleia builds from the settings.

func init() {
	laterSendSteps = append(laterSendSteps, audioSteps)
	laterAttachSteps = append(laterAttachSteps, audioSettingSteps)
}

// transcriptionEvent is the event the interface listens to, by its name on
// the wire.
const transcriptionEvent = "attachments:transcription"

// wireError is an error code and its parameters, as the interface reads it.
type wireError struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params"`
}

// transcriptionProgress is the data of the transcription event, as the
// interface reads it.
type transcriptionProgress struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	State           string     `json:"state"` // running, done, failed, cancelled
	Percent         int        `json:"percent"`
	DurationSeconds float64    `json:"durationSeconds"`
	Error           *wireError `json:"error"`
}

// transcriptView is a stored transcript, as the "Show transcript" dialog
// reads it: times in seconds.
type transcriptView struct {
	DurationSeconds float64 `json:"durationSeconds"`
	Segments        []struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	} `json:"segments"`
}

// wire decodes data as the interface receives it, through JSON.
func wire(data, into any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

type audioWorld struct {
	fake  *transcribertest.Fake
	block chan struct{} // closed when the scenario ends

	mu     sync.Mutex
	events []transcriptionProgress
	err    error
}

func (a *audioWorld) listen(name string, data any) {
	if name != transcriptionEvent {
		return
	}
	var p transcriptionProgress
	err := wire(data, &p)
	a.mu.Lock()
	if err != nil {
		a.err = err
	} else {
		a.events = append(a.events, p)
	}
	a.mu.Unlock()
}

// failure is an event the interface could not read.
func (a *audioWorld) failure() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.err
}

// of are the transcription events of the file name, from the index from.
func (a *audioWorld) of(name string, from int) []transcriptionProgress {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []transcriptionProgress
	for _, p := range a.events[min(from, len(a.events)):] {
		if p.Name == name {
			out = append(out, p)
		}
	}
	return out
}

// end is the last event of the transcription of name, once it ended.
func (a *audioWorld) end(name string) (transcriptionProgress, bool) {
	events := a.of(name, 0)
	if n := len(events); n > 0 && events[n-1].State != "running" {
		return events[n-1], true
	}
	return transcriptionProgress{}, false
}

// transcribe starts the transcription of the registered file name, as the
// composer does once it is attached, and waits for its end; during, if
// set, is what the user does once the transcriber runs.
func (a *audioWorld) transcribe(ctx context.Context, w *sendWorld, name string, during func() error) error {
	if err := w.services(); err != nil {
		return err
	}
	info, ok := w.registered[name]
	if !ok {
		return fmt.Errorf("%s is not registered", name)
	}
	a.mu.Lock()
	a.events = nil
	a.mu.Unlock()
	asked := len(a.fake.Requests())
	if err := w.chat.Transcribe(ctx, string(sendConv), info.ID, name); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if during != nil && len(a.fake.Requests()) > asked {
			if err := during(); err != nil {
				return err
			}
			during = nil
		}
		if _, ok := a.end(name); ok {
			return a.failure()
		}
		time.Sleep(5 * time.Millisecond)
	}
	return fmt.Errorf("the transcription of %s did not end", name)
}

// transcribed transcribes name, which must succeed.
func (a *audioWorld) transcribed(ctx context.Context, w *sendWorld, name string) error {
	if err := a.transcribe(ctx, w, name, nil); err != nil {
		return err
	}
	if end, _ := a.end(name); end.State != "done" {
		return fmt.Errorf("transcription %+v (error %+v)", end, end.Error)
	}
	return nil
}

// failedWith checks the transcription of name failed with code and params.
func (a *audioWorld) failedWith(name, code string, params map[string]string) error {
	end, ok := a.end(name)
	if !ok || end.State != "failed" || end.Error == nil {
		return fmt.Errorf("transcription %+v, want failed with %s", end, code)
	}
	if end.Error.Code != code {
		return fmt.Errorf("transcription failed with %+v, want %s", end.Error, code)
	}
	if len(params) == 0 && len(end.Error.Params) == 0 {
		return nil
	}
	if fmt.Sprint(end.Error.Params) != fmt.Sprint(params) {
		return fmt.Errorf("parameters %v, want %v", end.Error.Params, params)
	}
	return nil
}

// clock is a time in a transcript as the model reads it: [hh:mm:ss].
func clock(d time.Duration) string {
	s := int(d / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60)
}

// transcriptBlock is a transcript as the model reads it, written by hand.
func transcriptBlock(name string, t ports.Transcript) string {
	var b strings.Builder
	b.WriteString("<file name=\"" + name + "\" transcript=\"true\">\n")
	for _, s := range t.Segments {
		b.WriteString("[" + clock(s.Start) + "] " + s.Text + "\n")
	}
	b.WriteString("</file>")
	return b.String()
}

// transcriptID is the blob of the transcript the saved conversation keeps
// with the attachment name.
func transcriptID(ctx context.Context, w *sendWorld, name string) (string, error) {
	conv, err := w.db.Load(ctx, sendConv)
	if err != nil {
		return "", err
	}
	for _, m := range conv.Messages {
		for _, p := range m.Parts {
			if att, ok := p.(ports.AttachmentPart); ok && att.Name == name {
				if att.Transcript == nil || att.Transcript.ID == "" {
					return "", fmt.Errorf("the attachment %s keeps no transcript: %+v", name, att)
				}
				return att.Transcript.ID, nil
			}
		}
	}
	return "", fmt.Errorf("no attachment %s in the saved conversation", name)
}

// parameters reads "key=value; key=value" (empty: none).
func parameters(s string) map[string]string {
	out := map[string]string{}
	for _, pair := range strings.Split(s, ";") {
		if k, v, ok := strings.Cut(strings.TrimSpace(pair), "="); ok {
			out[k] = v
		}
	}
	return out
}

func percents(ps []int) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = strconv.Itoa(p) + "%"
	}
	return strings.Join(out, ", ")
}

func audioSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	var a *audioWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		a = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if a != nil && a.block != nil {
			close(a.block)
		}
		return ctx, nil
	})
	step(sc, `^a transcription provider is chosen$`, func() {
		w := world()
		a = &audioWorld{fake: &transcribertest.Fake{}}
		w.transcription.CapabilityChoice = ports.CapabilityChoice{Provider: "openai", Model: "whisper-1"}
		w.wire = append(w.wire, func(d *session.Deps) { d.Transcriber = a.fake })
		w.listen = append(w.listen, a.listen)
	})
	step(sc, `^no transcription provider is chosen$`, func() {
		// The transcriber Kleia builds from settings with no choice, in
		// place of the double: the session and the dictation share it.
		w := world()
		w.transcription.CapabilityChoice = ports.CapabilityChoice{}
		t := remotetranscriber.NewFollowing(remotetranscriber.Options{})
		_ = t.Apply(ports.Settings{Transcription: w.transcription}) // transcription.not_configured, every call
		w.wire = append(w.wire, func(d *session.Deps) { d.Transcriber = t })
	})
	step(sc, `^the transcriber is unavailable$`, func() {
		a.fake.Fail(fmt.Errorf("provider failed: %w", ports.ErrTranscriberUnavailable))
	})
	step(sc, `^the transcription provider "([^"]+)" refuses its API key$`, func(id string) {
		// What the remote transcriber (E38-2) fails with on a 401: the
		// settings code of the provider, over the port's sentinel.
		a.fake.Fail(errcode.Wrap(errcode.SettingsProviderUnauthorized,
			fmt.Errorf("status 401: %w", ports.ErrTranscriberUnavailable), "id", id))
	})
	step(sc, `^the transcriber cannot read the audio of the file$`, func() {
		a.fake.Fail(fmt.Errorf("decoder exited 1: %w", ports.ErrAudioUnreadable))
	})
	step(sc, `^the transcription language is "([^"]+)", which the transcription provider does not support$`, func(lang string) {
		world().transcription.Language = lang
		a.fake.Fail(fmt.Errorf("provider: %w", ports.ErrLanguageUnsupported))
	})
	step(sc, `^the transcriber finds the audio longer than the limit it is given$`, func() {
		a.fake.Fail(fmt.Errorf("decoded past the limit: %w", ports.ErrAudioTooLong))
	})
	step(sc, `^the transcriber takes a long time$`, func() {
		a.block = make(chan struct{})
		a.fake.Block = a.block
	})
	step(sc, `^the transcriber answers (\d+) segments of speech$`, func(n int) {
		t := ports.Transcript{Language: "en", Duration: time.Duration(n) * 5 * time.Second, Decoder: "ffmpeg-system"}
		for i := range n {
			start := time.Duration(i) * 5 * time.Second
			t.Segments = append(t.Segments, ports.TranscriptSegment{
				Start: start, End: start + 5*time.Second, Text: fmt.Sprintf("This is sentence number %d of the meeting.", i+1),
			})
		}
		a.fake.Answer(t)
	})
	step(sc, `^the attachment settings allow (\d+) minutes of audio$`, func(minutes int) {
		world().limits.MaxAudioDuration = time.Duration(minutes) * time.Minute
	})

	// Transcribing, as the composer does once a file is attached.
	step(sc, `^the composer starts the transcription of "([^"]+)"$`, func(ctx context.Context, name string) error {
		return a.transcribe(ctx, world(), name, nil)
	})
	step(sc, `^the composer starts the transcription of "([^"]+)" and the user cancels it once it runs$`, func(ctx context.Context, name string) error {
		w := world()
		return a.transcribe(ctx, w, name, func() error {
			w.chat.CancelTranscription(w.registered[name].ID, name)
			return nil
		})
	})
	step(sc, `^the composer starts the transcription of "([^"]+)" and the user removes it from the composer once it runs$`, func(ctx context.Context, name string) error {
		w := world()
		return a.transcribe(ctx, w, name, func() error {
			return w.chat.RemoveAttachment(ctx, w.registered[name].ID, name)
		})
	})
	step(sc, `^"([^"]+)" was transcribed$`, func(ctx context.Context, name string) error {
		return a.transcribed(ctx, world(), name)
	})
	step(sc, `^"([^"]+)" was transcribed and the user sent "([^"]*)" with it$`, func(ctx context.Context, name, text string) error {
		w := world()
		if err := a.transcribed(ctx, w, name); err != nil {
			return err
		}
		if err := w.sendNames(ctx, sendConv, text, name); err != nil {
			return err
		}
		return w.sendErr
	})
	step(sc, `^the user registers "([^"]+)" again and the composer starts its transcription$`, func(ctx context.Context, name string) error {
		w := world()
		if err := w.registerPaths(ctx, name); err != nil {
			return err
		}
		if w.regErr != nil {
			return w.regErr
		}
		return a.transcribe(ctx, w, name, nil)
	})

	// What the interface is told.
	step(sc, `^the interface is told the transcription of "([^"]+)" ran at (.+), then is done, lasting (\d+) seconds$`, func(name, steps string, seconds int) error {
		events := a.of(name, 0)
		var running []int
		for _, p := range events {
			if p.ID != world().registered[name].ID {
				return fmt.Errorf("event %+v, for another file", p)
			}
			if p.State == "running" {
				running = append(running, p.Percent)
			}
		}
		if got := percents(running); got != steps {
			return fmt.Errorf("progress %s, want %s", got, steps)
		}
		end, ok := a.end(name)
		if !ok || end.State != "done" || end.DurationSeconds != float64(seconds) {
			return fmt.Errorf("end %+v (error %+v), want done lasting %d seconds", end, end.Error, seconds)
		}
		return nil
	})
	step(sc, `^the interface is told the transcription of "([^"]+)" is done, lasting (\d+) seconds$`, func(name string, seconds int) error {
		end, ok := a.end(name)
		if !ok || end.State != "done" || end.DurationSeconds != float64(seconds) {
			return fmt.Errorf("end %+v (error %+v), want done lasting %d seconds", end, end.Error, seconds)
		}
		return nil
	})
	step(sc, `^the interface is told the transcription of "([^"]+)" was cancelled$`, func(name string) error {
		if end, ok := a.end(name); !ok || end.State != "cancelled" {
			return fmt.Errorf("end %+v (error %+v), want cancelled", end, end.Error)
		}
		return nil
	})
	step(sc, `^the interface is told the transcription of "([^"]+)" failed with the code "([^"]+)" and the parameters:$`, func(name, code string, table *godog.Table) error {
		want := map[string]string{}
		for _, row := range table.Rows {
			want[row.Cells[0].Value] = row.Cells[1].Value
		}
		return a.failedWith(name, code, want)
	})
	step(sc, `^the interface is told the transcription of "([^"]+)" failed with the code "([^"]+)" and the parameters "([^"]*)"$`, func(name, code, params string) error {
		return a.failedWith(name, code, parameters(params))
	})

	// What the transcriber was asked.
	step(sc, `^the transcriber was given the bytes of "([^"]+)", within (\d+) minutes$`, func(name string, minutes int) error {
		reqs := a.fake.Requests()
		if len(reqs) == 0 {
			return errors.New("the transcriber was asked nothing")
		}
		last := reqs[len(reqs)-1]
		if !bytes.Equal(last.Data, world().contents[name]) {
			return fmt.Errorf("the transcriber was given %d bytes, not the %d of %s", len(last.Data), len(world().contents[name]), name)
		}
		if want := time.Duration(minutes) * time.Minute; last.MaxDuration != want {
			return fmt.Errorf("the transcriber was given the limit %s, want %s", last.MaxDuration, want)
		}
		return nil
	})
	step(sc, `^the transcriber was asked (\d+) times?$`, func(n int) error {
		if got := len(a.fake.Requests()); got != n {
			return fmt.Errorf("the transcriber was asked %d times, want %d", got, n)
		}
		return nil
	})

	// The stored transcript.
	step(sc, `^the transcript of "([^"]+)" and the blob of "([^"]+)" were stored 2 hours ago$`, func(ctx context.Context, name, original string) error {
		w := world()
		id, err := transcriptID(ctx, w, name)
		if err != nil {
			return err
		}
		at := time.Now().Add(-2 * time.Hour)
		for _, blob := range []string{id, w.registered[original].ID} {
			if err := os.Chtimes(w.blobPath(blob), at, at); err != nil {
				return err
			}
		}
		return nil
	})
	step(sc, `^the transcript of "([^"]+)" is still stored$`, func(ctx context.Context, name string) error {
		w := world()
		id, err := transcriptID(ctx, w, name)
		if err != nil {
			return err
		}
		ok, err := w.stored(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("the transcript of %s is gone", name)
		}
		return nil
	})
	step(sc, `^only the blob of "([^"]+)" is stored$`, func(ctx context.Context, name string) error {
		w := world()
		blobs, err := w.blobs.List(ctx)
		if err != nil {
			return err
		}
		if len(blobs) != 1 || blobs[0].ID != w.registered[name].ID {
			return fmt.Errorf("stored %+v, want the blob of %s only", blobs, name)
		}
		return nil
	})
	step(sc, `^the attachment "([^"]+)" of the conversation lasts (\d+) seconds$`, func(name string, seconds int) error {
		att, err := world().openedAttachment(name)
		if err != nil {
			return err
		}
		if att.Kind != string(ports.AttachmentAudio) && att.Kind != string(ports.AttachmentVideo) || att.DurationSeconds != float64(seconds) {
			return fmt.Errorf("attachment %+v, want an audio or video of %d seconds", att, seconds)
		}
		return nil
	})
	step(sc, `^the interface shows the transcript of "([^"]+)" of the conversation, lasting (\d+) seconds, with the segments:$`, func(ctx context.Context, name string, seconds int, table *godog.Table) error {
		w := world()
		att, err := w.openedAttachment(name)
		if err != nil {
			return err
		}
		shown, err := w.chat.AttachmentTranscript(ctx, string(sendConv), att.ID)
		if err != nil {
			return err
		}
		var view transcriptView
		if err := wire(shown, &view); err != nil {
			return err
		}
		if view.DurationSeconds != float64(seconds) {
			return fmt.Errorf("transcript of %g seconds, want %d", view.DurationSeconds, seconds)
		}
		rows := table.Rows[1:]
		if len(view.Segments) != len(rows) {
			return fmt.Errorf("transcript %+v, want %d segments", view.Segments, len(rows))
		}
		for i, row := range rows {
			got := view.Segments[i]
			if want := fmt.Sprintf("%s %s %s", row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value); fmt.Sprintf("%.1f %.1f %s", got.Start, got.End, got.Text) != want {
				return fmt.Errorf("segment %d: %+v, want %s", i, got, want)
			}
		}
		return nil
	})
	step(sc, `^the model reads in the earlier message "([^"]+)", then the transcript of "([^"]+)"$`, func(text, name string) error {
		return world().readsEarlier(text, transcriptBlock(name, transcribertest.DefaultTranscript))
	})

}

// audioSettingSteps are the steps of the duration limit setting, on the
// attachments world.
func audioSettingSteps(sc *godog.ScenarioContext, world func() *attachWorld) {
	step(sc, `^the settings file sets the duration limit of audio and video to (\d+) minutes$`, func(minutes int) error {
		return world().parseSettings(fmt.Sprintf("version: 1\nattachments:\n  max_audio_minutes: %d\n", minutes))
	})
	step(sc, `^the duration limit of audio and video is (\d+) minutes$`, func(minutes int) error {
		if got, want := world().limits.MaxAudioDuration, time.Duration(minutes)*time.Minute; got != want {
			return fmt.Errorf("duration limit %s, want %s", got, want)
		}
		return nil
	})
}
