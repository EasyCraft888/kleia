package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

// Toolkit transcription steps (E38-13, ADR 0065): the transcription chosen
// on the Kleia toolkit, on the configuration file and the transcriber of
// the transcription settings steps (tsw), replayed by the in-order queue of
// the remote transcription steps (rmw), which serves the toolkit's address
// as any other.

// toolkitDown sends the requests for the unreachable toolkit's host to a
// real transport, which finds nothing listening there, and any other one
// to the queue, so that a request sent elsewhere is seen.
type toolkitDown struct {
	host  string
	queue *answerQueue
	real  http.RoundTripper
}

func (t toolkitDown) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == t.host {
		return t.real.RoundTrip(req) //nolint:wrapcheck // the transport's own failure, as net/http returns it
	}
	return t.queue.RoundTrip(req)
}

func initToolkitTranscription(sc *godog.ScenarioContext) {
	world := func() (*transcriptionSettingsWorld, error) {
		if tsw == nil || rmw == nil {
			return nil, errors.New("no configuration file: the Background declares it")
		}
		return tsw, nil
	}

	// The configuration file.
	step(sc, `^the configuration file sets the toolkit at "([^"]+)"(, marked trusted)?$`, func(ctx context.Context, address, trusted string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.toolkit["url"] = strconv.Quote(address)
		if trusted != "" {
			w.toolkit["trusted"] = "true"
		}
		return w.write(ctx)
	})
	step(sc, `^the configuration file chooses the Kleia toolkit for transcription$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.section["provider"] = ports.KleiaToolkit
		delete(w.section, "model")
		return w.write(ctx)
	})
	step(sc, `^the user gave no consent to send recordings$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		delete(w.section, "consented_at")
		delete(w.section, "consented_to")
		return w.write(ctx)
	})
	step(sc, `^the configuration file holds the consent to send recordings to "([^"]+)"$`, func(ctx context.Context, address string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.section["consented_at"] = strconv.Quote(w.now.Format(time.RFC3339))
		w.section["consented_to"] = strconv.Quote(address)
		return w.write(ctx)
	})

	// The toolkit.
	step(sc, `^the Kleia toolkit answers in order:$`, func(table *godog.Table) error {
		if _, err := world(); err != nil {
			return err
		}
		for _, row := range table.Rows[1:] {
			name := row.Cells[0].Value
			if _, err := os.Stat(filepath.Join(remoteCassettes, name+".cassette")); err != nil {
				return fmt.Errorf("cassette %s: %w", name, err)
			}
			rmw.queue.answers = append(rmw.queue.answers, name)
		}
		return nil
	})
	step(sc, `^the Kleia toolkit does not answer at its address$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		addr, err := closedAddress()
		if err != nil {
			return err
		}
		w.toolkit["url"] = strconv.Quote("http://" + addr)
		rmw.client = &http.Client{
			Timeout:   5 * time.Second,
			Transport: toolkitDown{host: addr, queue: rmw.queue, real: &http.Transport{}},
		}
		return w.write(ctx)
	})
	step(sc, `^the Kleia toolkit received (\d+) requests? at "([^"]+)", with no credential, for the model "([^"]+)"$`, func(n int, address, model string) error {
		if _, err := world(); err != nil {
			return err
		}
		ups := rmw.queue.uploads()
		if len(ups) != n {
			return fmt.Errorf("the toolkit received %d requests, want %d (error: %s)", len(ups), n, endedWith(rmw.err))
		}
		for i, u := range ups {
			if u.method != http.MethodPost || u.address != address || u.auth != "" || u.model != model {
				return fmt.Errorf("request %d: %s %s, authorised %q, model %q", i+1, u.method, u.address, u.auth, u.model)
			}
		}
		return nil
	})

	// The attachment that fails.
	step(sc, `^Kleia transcribes the recording "([^"]+)" attached next$`, func(ctx context.Context, name string) error {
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
		limits := attachment.EffectiveLimits(w.store.Current().Attachments)
		rmw.transcript, rmw.err = t.Transcribe(ctx, ports.TranscribeRequest{Data: data, MaxDuration: limits.MaxAudioDuration}, nil)
		return nil
	})
	step(sc, `^the application log records (\d+) failures? of the transcription provider "([^"]+)" with the code "([^"]+)"$`, func(n int, id, code string) error {
		if choiceLogs == nil {
			return errors.New("the application log is not captured")
		}
		records, err := choiceLogs.records()
		if err != nil {
			return err
		}
		var failures []map[string]any
		for _, r := range records {
			if r["msg"] == "transcription: remote provider failed" {
				failures = append(failures, r)
			}
		}
		if len(failures) != n {
			return fmt.Errorf("%d transcription failures logged, want %d: %v", len(failures), n, records)
		}
		for _, r := range failures {
			if r["provider"] != id || r["code"] != code {
				return fmt.Errorf("logged %v, want provider=%s code=%s", r, id, code)
			}
		}
		return nil
	})
}
