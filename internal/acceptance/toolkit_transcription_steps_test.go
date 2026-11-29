package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// Toolkit transcription steps (E38-13, E45-4, ADR 0065, 0084): the
// transcription chosen on the Kleia toolkit, on the configuration file and
// the transcriber of the transcription settings steps (tsw). The toolkit is
// the real gateway on an in-memory listener at the toolkit's address
// (startJobsGateway), its jobs in miniredis, its speaches upstream the
// remote transcriber on the in-order queue of the remote transcription
// steps (rmw), which keeps what each request carried. Kleia reaches it
// through its gateway client, retrying within milliseconds.

// speachesURL is the address of the gateway's speaches upstream: only the
// queue answers it.
const speachesURL = "http://speaches.replay.invalid"

// transcriptionToolkit is the toolkit of a transcription scenario.
type transcriptionToolkit struct {
	jobs *gatewayJobs
	// gw is the gateway, started when Kleia builds its sender; nil before,
	// or when nothing (or an old toolkit) answers at the address.
	gw *fakeGateway
	// down: the gateway is not started at the toolkit's address.
	down   bool
	client *toolkitgrpc.Client
}

var tkt *transcriptionToolkit

// transcriptionToolkitSender is the Kleia toolkit's sender of the
// scenario's transcriber (transcriberRuntime.Toolkit): the gateway is
// started at t's address first, unless nothing is to answer there.
func transcriptionToolkitSender(t ports.ToolkitSettings, model string) remotetranscriber.Sender {
	k, err := transcriptionToolkitOf()
	if err == nil && k.gw == nil && !k.down {
		err = k.start(t)
	}
	if err != nil {
		return refusedSender{err}
	}
	return k.client.TranscriptionSender(t, model)
}

// refusedSender is a toolkit the scenario could not start: every
// transcription fails with why.
type refusedSender struct{ err error }

func (r refusedSender) Send(context.Context, []remotetranscriber.Piece, ports.TranscribeRequest, func(int)) (ports.Transcript, error) {
	return ports.Transcript{}, fmt.Errorf("the scenario's toolkit: %w", r.err)
}

// transcriptionToolkitOf is the scenario's toolkit, made on first use.
func transcriptionToolkitOf() (*transcriptionToolkit, error) {
	if tkt != nil {
		return tkt, nil
	}
	jobs, err := newGatewayJobs()
	if err != nil {
		return nil, err
	}
	tkt = &transcriptionToolkit{jobs: jobs, client: toolkitgrpc.New(toolkitgrpc.Options{
		Dialer: gatewayDialer, Jobs: toolkitgrpc.JobOptions{Silence: 10 * time.Second, Backoff: 5 * time.Millisecond, MaxBackoff: 50 * time.Millisecond},
	})}
	return tkt, nil
}

// start starts the gateway at t's address, its speaches upstream on the
// queue of the remote transcription steps.
func (k *transcriptionToolkit) start(t ports.ToolkitSettings) error {
	if rmw == nil {
		return errors.New("no transcription provider: the Background declares it")
	}
	up, err := remotetranscriber.New(remotetranscriber.Options{
		Provider: ports.ProviderConfig{ID: ports.KleiaToolkit, Kind: "openai", BaseURL: speachesURL + "/v1", Local: true},
		Model:    gateway.DefaultTranscriptionModel, HTTP: rmw.client,
	})
	if err != nil {
		return err
	}
	k.jobs.transcriber = up
	addr, err := gatewayAddress(t.BaseURL())
	if err != nil {
		return err
	}
	k.gw, err = startJobsGateway(addr, k.jobs, "")
	return err
}

func (k *transcriptionToolkit) close() {
	_ = k.client.Close()
	if k.gw != nil {
		k.gw.Close()
	} else {
		k.jobs.close()
	}
}

// calls are the calls the gateway received; none when it never started.
func (k *transcriptionToolkit) calls() []gatewayCall {
	if k.gw == nil {
		return nil
	}
	return k.gw.received()
}

func initToolkitTranscription(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		tkt = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if tkt != nil {
			tkt.close()
			tkt = nil
		}
		return ctx, nil
	})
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
		k, err := transcriptionToolkitOf()
		if err != nil {
			return err
		}
		addr, err := closedAddress()
		if err != nil {
			return err
		}
		k.down = true
		w.toolkit["url"] = strconv.Quote("http://" + addr)
		return w.write(ctx)
	})
	step(sc, `^the toolkit's gateway at "([^"]+)" transcribed it, its speaches receiving (\d+) requests? for the model "([^"]+)", with no credential$`, func(addr string, n int, model string) error {
		if _, err := world(); err != nil {
			return err
		}
		k, err := transcriptionToolkitOf()
		if err != nil {
			return err
		}
		if k.gw == nil || k.gw.addr != addr {
			return fmt.Errorf("no gateway was reached at %s (error: %s)", addr, endedWith(rmw.err))
		}
		calls := k.calls()
		if !slices.ContainsFunc(calls, func(c gatewayCall) bool { return shortName(c.method) == "Transcription/Submit" }) {
			return fmt.Errorf("the gateway received no transcription job: %v", calls)
		}
		if err := withoutCredential(calls); err != nil {
			return err
		}
		ups := rmw.queue.uploads()
		if len(ups) != n {
			return fmt.Errorf("speaches received %d requests, want %d (error: %s)", len(ups), n, endedWith(rmw.err))
		}
		for i, u := range ups {
			if u.method != http.MethodPost || u.address != speachesURL+"/v1/audio/transcriptions" || u.auth != "" || u.model != model {
				return fmt.Errorf("request %d: %s %s, authorised %q, model %q", i+1, u.method, u.address, u.auth, u.model)
			}
		}
		return nil
	})

	toolkitTranscriptionJobSteps(sc, world)

	// The attachment that fails.	// The attachment that fails.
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
