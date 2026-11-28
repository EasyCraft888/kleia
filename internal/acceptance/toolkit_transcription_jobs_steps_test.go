package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// Toolkit transcription job steps (E45-4): the recording's upload and job
// as the toolkit's gateway saw them (its calls, its upload folder), and
// what speaches received, on the transcription world (tsw, rmw, tkt).

func toolkitTranscriptionJobSteps(sc *godog.ScenarioContext, world func() (*transcriptionSettingsWorld, error)) {
	toolkit := func() (*transcriptionToolkit, error) {
		if _, err := world(); err != nil {
			return nil, err
		}
		return transcriptionToolkitOf()
	}

	// The gateway.
	step(sc, `^the toolkit gateway takes recordings of at most (\d+) KiB$`, func(kib int64) error {
		k, err := toolkit()
		if err != nil {
			return err
		}
		k.jobs.limits.AudioBytes = kib << 10
		return nil
	})
	step(sc, `^the toolkit's speaches never answers$`, func() error {
		if _, err := toolkit(); err != nil {
			return err
		}
		rmw.queue.blockAt = 1
		return nil
	})
	step(sc, `^the toolkit address is an old Kleia toolkit of API revision (\d+)$`, func(ctx context.Context, revision int) error {
		w, err := world()
		if err != nil {
			return err
		}
		k, err := toolkit()
		if err != nil {
			return err
		}
		k.down = true
		oldToolkitOf = startOldToolkit(uint32(revision)) //nolint:gosec // a small revision of the scenario
		w.toolkit["url"] = strconv.Quote(oldToolkitOf.url)
		return w.write(ctx)
	})

	// Transcribing.
	step(sc, `^Kleia transcribes the recording "([^"]+)" attached next, limited to (\d+) (seconds?|minutes)$`, func(ctx context.Context, name string, n int, unit string) error {
		w, err := world()
		if err != nil {
			return err
		}
		t, err := w.transcriber()
		if err != nil {
			return err
		}
		data, ok := rmw.files[name]
		if !ok {
			return fmt.Errorf("no recording %q", name)
		}
		limit := time.Duration(n) * time.Second
		if unit == "minutes" {
			limit = time.Duration(n) * time.Minute
		}
		rmw.transcript, rmw.err = t.Transcribe(ctx, ports.TranscribeRequest{Data: data, MaxDuration: limit}, nil)
		return nil
	})
	step(sc, `^the transcription fails as audio too long, with no code of its own: an attachment says "attachment\.too_long"$`, func() error {
		if _, err := world(); err != nil {
			return err
		}
		if !errors.Is(rmw.err, ports.ErrAudioTooLong) {
			return fmt.Errorf("the transcription ended with %s, want audio too long", endedWith(rmw.err))
		}
		// A code of its own would pass through the session instead of
		// attachment.too_long (session.transcriptionFailure).
		if c, ok := errcode.As(rmw.err); ok {
			return fmt.Errorf("audio too long carries the code %s", c.Code)
		}
		return nil
	})

	// What the gateway received.
	step(sc, `^the toolkit gateway received ((?:"[^"]+"(?:, | and )?)+), in that order, without credential$`, func(list string) error {
		k, err := toolkit()
		if err != nil {
			return err
		}
		rest, err := after(k.calls(), "kleia.toolkit.v1.Toolkit/Info")
		if err != nil {
			return fmt.Errorf("%w (error: %s)", err, endedWith(rmw.err))
		}
		var got []string
		for _, c := range rest {
			if name := shortName(c.method); len(got) == 0 || got[len(got)-1] != name {
				got = append(got, name) // the chunks of one upload, once
			}
		}
		var want []string
		for _, m := range quoted.FindAllStringSubmatch(list, -1) {
			want = append(want, m[1])
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("the gateway received %v, want %v (error: %s)", got, want, endedWith(rmw.err))
		}
		return withoutCredential(rest)
	})
	step(sc, `^the upload was begun for a recording of (\d+) (KiB|bytes)$`, func(n int, unit string) error {
		k, err := toolkit()
		if err != nil {
			return err
		}
		if unit == "KiB" {
			n <<= 10
		}
		for _, c := range k.calls() {
			if req, ok := c.req.(*toolkitpb.BeginRequest); ok {
				if req.GetPurpose() != toolkitpb.UploadPurpose_UPLOAD_PURPOSE_AUDIO || req.GetSize() != uint64(n) { //nolint:gosec // a test size
					return fmt.Errorf("Begin for %s, %d bytes; want a recording of %d bytes", req.GetPurpose(), req.GetSize(), n)
				}
				return nil
			}
		}
		return errors.New("no upload was begun")
	})
	step(sc, `^the toolkit gateway received no "([^"]+)"$`, func(method string) error {
		k, err := toolkit()
		if err != nil {
			return err
		}
		for _, c := range k.calls() {
			if shortName(c.method) == method {
				return fmt.Errorf("the gateway received %s", method)
			}
		}
		return nil
	})
	step(sc, `^the toolkit gateway received no call$`, func() error {
		k, err := toolkit()
		if err != nil {
			return err
		}
		if calls := k.calls(); len(calls) > 0 {
			return fmt.Errorf("the gateway received %d calls", len(calls))
		}
		return nil
	})
	step(sc, `^the toolkit gateway was asked to cancel the job, and keeps no recording$`, func() error {
		k, err := toolkit()
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(k.calls(), func(c gatewayCall) bool { return shortName(c.method) == "Jobs/Cancel" }) {
			return errors.New("the gateway was not asked to cancel the job")
		}
		return eventually(func() error { return keepsNoRecording(k) })
	})
	step(sc, `^the toolkit gateway keeps no recording$`, func() error {
		k, err := toolkit()
		if err != nil {
			return err
		}
		return keepsNoRecording(k)
	})
	step(sc, `^the uploads were FLAC files of 16 kHz mono, lasting in order:$`, func(table *godog.Table) error {
		if _, err := world(); err != nil {
			return err
		}
		ups := rmw.queue.uploads()
		rows := table.Rows[1:]
		if len(ups) != len(rows) {
			return fmt.Errorf("%d uploads, want %d (error: %s)", len(ups), len(rows), endedWith(rmw.err))
		}
		for i, row := range rows {
			want, err := strconv.ParseFloat(row.Cells[0].Value, 64)
			if err != nil {
				return fmt.Errorf("seconds: %w", err)
			}
			u := ups[i]
			if !u.isFLAC || u.flacRate != 16000 || u.flacChans != 1 || !strings.HasSuffix(u.fileName, ".flac") {
				return fmt.Errorf("upload %d (%q) is not a 16 kHz mono FLAC: flac %v, %d Hz, %d channels", i+1, u.fileName, u.isFLAC, u.flacRate, u.flacChans)
			}
			if math.Abs(u.flacSeconds-want) > 0.01 {
				return fmt.Errorf("upload %d lasts %.3f s, want %.0f s", i+1, u.flacSeconds, want)
			}
		}
		return nil
	})
}

// keepsNoRecording checks the gateway's upload folder and upload sessions
// are empty.
func keepsNoRecording(k *transcriptionToolkit) error {
	files, err := k.jobs.uploads()
	if err != nil {
		return err
	}
	if len(files) > 0 || len(k.jobs.keys("upload:*")) > 0 {
		return fmt.Errorf("the gateway keeps %d upload files and the sessions %v", len(files), k.jobs.keys("upload:*"))
	}
	return nil
}
