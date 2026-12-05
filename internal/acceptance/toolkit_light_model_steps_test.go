package acceptance_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/cucumber/godog"
	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/server"
	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Light model on the toolkit gateway steps (F15-3, ADR 0098): the real
// gateway core and gRPC server on an in-memory listener at a loopback
// address of its own, its llama-server upstream a scripted fake model
// (llmtest), reached by the desktop's toolkitgrpc.Client through
// gatewayDialer.

// syncBuffer is a log destination safe for the server's goroutines.
type syncBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (log *syncBuffer) Write(data []byte) (int, error) {
	log.mu.Lock()
	defer log.mu.Unlock()
	return log.buffer.Write(data) //nolint:wrapcheck // a buffer never fails
}

func (log *syncBuffer) String() string {
	log.mu.Lock()
	defer log.mu.Unlock()
	return log.buffer.String()
}

type toolkitLightModelWorld struct {
	address  string
	server   *grpc.Server
	upstream *llmtest.LLM
	client   *toolkitgrpc.Client
	// log captures the gateway's log and the application's (slog's
	// default) once the scenario asks; previous is the default it replaced.
	log      *syncBuffer
	previous *slog.Logger

	answers []string
	errs    []error
	usage   *lightModelUsage
}

var tlm *toolkitLightModelWorld

func (world *toolkitLightModelWorld) toolkit() ports.ToolkitSettings {
	return ports.ToolkitSettings{URL: "http://" + world.address}
}

// start serves a gateway with the light model upstream (nil: none), at
// rate calls a minute (0: the default).
func (world *toolkitLightModelWorld) start(upstream *llmtest.LLM, rate int) {
	world.stop()
	world.address = fmt.Sprintf("127.0.0.1:%d", 40000+gatewayPorts.Add(1))
	world.upstream = upstream
	dependencies := gateway.Dependencies{Version: "acceptance", LightModelRate: rate}
	if upstream != nil {
		dependencies.Upstreams.LightModel = upstream
	}
	if world.log != nil {
		dependencies.Log = slog.New(slog.NewJSONHandler(world.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	listener := bufconn.Listen(1 << 20)
	world.server = server.New(gateway.New(dependencies), gateway.SingleKey(""))
	go func() { _ = world.server.Serve(listener) }()
	gatewaysMu.Lock()
	gateways[world.address] = listener
	gatewaysMu.Unlock()
}

func (world *toolkitLightModelWorld) stop() {
	if world.server == nil {
		return
	}
	gatewaysMu.Lock()
	delete(gateways, world.address)
	gatewaysMu.Unlock()
	world.server.Stop()
	world.server = nil
}

// ask sends request to the toolkit's light model through the desktop's
// client and keeps its answer or its failure.
func (world *toolkitLightModelWorld) ask(ctx context.Context, request ports.Request) {
	if request.System == "" {
		request.System = "Write a title."
	}
	text, err := lightmodel.Call(ctx, world.client.LightModel(world.toolkit()), request, nil)
	world.answers, world.errs = append(world.answers, text), append(world.errs, err)
}

func userText(text string) []ports.Message {
	return []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: text}}}}
}

// expectCode checks that err carries code, and param when it is given.
func expectCode(err error, code, param, value string) error {
	coded, ok := errcode.As(err)
	if !ok || string(coded.Code) != code {
		return fmt.Errorf("error %w, want the code %s", err, code)
	}
	if param != "" && (coded.Params[param] == "" || (value != "" && coded.Params[param] != value)) {
		return fmt.Errorf("error %w, want %s=%s", err, param, value)
	}
	return nil
}

func initToolkitLightModel(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		tlm = &toolkitLightModelWorld{client: newToolkitClient(), usage: &lightModelUsage{}}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if tlm != nil {
			tlm.stop()
			_ = tlm.client.Close()
			if tlm.previous != nil {
				slog.SetDefault(tlm.previous)
			}
		}
		tlm = nil
		return ctx, nil
	})

	step(sc, `^a toolkit gateway with no light model upstream$`, func() {
		tlm.start(nil, 0)
	})
	step(sc, `^a toolkit gateway with a light model upstream answering "([^"]+)"$`, func(answer string) {
		tlm.start(llmtest.New(llmtest.Text(answer), llmtest.Text(answer), llmtest.Text(answer)), 0)
	})
	step(sc, `^a toolkit gateway with a light model upstream answering "([^"]+)", at (\d+) calls a minute$`, func(answer string, rate int) {
		tlm.start(llmtest.New(llmtest.Text(answer), llmtest.Text(answer), llmtest.Text(answer)), rate)
	})
	step(sc, `^its Toolkit.Info (lists|does not list) the light model$`, func(ctx context.Context, answer string) error {
		info, err := tlm.client.Info(ctx, tlm.toolkit())
		if err != nil {
			return fmt.Errorf("Toolkit.Info: %w", err)
		}
		if slices.Contains(info.Capabilities, ports.CapabilityLightModel) != (answer == "lists") {
			return fmt.Errorf("capabilities %v", info.Capabilities)
		}
		return nil
	})

	step(sc, `^the desktop asks the toolkit's light model with a message of (\d+) characters$`, func(ctx context.Context, size int) {
		tlm.ask(ctx, ports.Request{Messages: userText(strings.Repeat("a", size))})
	})
	step(sc, `^the desktop asks the toolkit's light model for an answer of (\d+) tokens$`, func(ctx context.Context, tokens int) {
		tlm.ask(ctx, ports.Request{MaxTokens: tokens, Messages: userText("Hello"), Tools: []ports.ToolSpec{{Name: "never_sent"}}})
	})
	step(sc, `^the desktop asks the toolkit's light model (\d+) times$`, func(ctx context.Context, count int) {
		for range count {
			tlm.ask(ctx, ports.Request{Messages: userText("Hello")})
		}
	})
	step(sc, `^the desktop asks the toolkit's light model about "([^"]+)"$`, func(ctx context.Context, text string) {
		tlm.ask(ctx, ports.Request{Messages: userText(text)})
	})

	step(sc, `^the toolkit's light model answers "([^"]+)"$`, func(answer string) error {
		last := len(tlm.answers) - 1
		if last < 0 || tlm.errs[last] != nil || tlm.answers[last] != answer {
			return fmt.Errorf("answers %q, errors %v, want %q", tlm.answers, tlm.errs, answer)
		}
		return nil
	})
	step(sc, `^the toolkit's light model fails with the code "([^"]+)" and the limit (\d+)$`, func(code, limit string) error {
		if len(tlm.errs) == 0 {
			return errors.New("the light model was not asked")
		}
		return expectCode(tlm.errs[len(tlm.errs)-1], code, "limit", limit)
	})
	step(sc, `^the first (\d+) calls are answered$`, func(count int) error {
		for index := range count {
			if index >= len(tlm.errs) || tlm.errs[index] != nil {
				return fmt.Errorf("errors %v", tlm.errs)
			}
		}
		return nil
	})
	step(sc, `^the third fails with the code "([^"]+)" and a delay to wait$`, func(code string) error {
		if len(tlm.errs) < 3 {
			return fmt.Errorf("%d calls", len(tlm.errs))
		}
		if err := expectCode(tlm.errs[2], code, "retry_after", ""); err != nil {
			return err
		}
		if wait, err := strconv.Atoi(mustCode(tlm.errs[2]).Params["retry_after"]); err != nil || wait <= 0 || wait > 60 {
			return fmt.Errorf("retry_after %q", mustCode(tlm.errs[2]).Params["retry_after"])
		}
		return nil
	})
	step(sc, `^the light model upstream received no request$`, func() error {
		if requests := tlm.upstream.Requests(); len(requests) != 0 {
			return fmt.Errorf("%d requests", len(requests))
		}
		return nil
	})
	step(sc, `^the light model upstream received (\d+) requests?$`, func(count int) error {
		if requests := tlm.upstream.Requests(); len(requests) != count {
			return fmt.Errorf("%d requests, want %d", len(requests), count)
		}
		return nil
	})
	step(sc, `^the light model upstream received 1 request, capped at (\d+) tokens, with thinking off and no tools$`, func(tokens int) error {
		requests := tlm.upstream.Requests()
		if len(requests) != 1 || requests[0].MaxTokens != tokens || len(requests[0].Tools) != 0 ||
			!strings.HasPrefix(requests[0].System, "/no_think") {
			return fmt.Errorf("requests %+v", requests)
		}
		return nil
	})

	step(sc, `^the gateway's log is captured$`, func() {
		tlm.log = &syncBuffer{}
		tlm.previous = slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(tlm.log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	})
	step(sc, `^the gateway's log records the call's token counts$`, func() error {
		log := tlm.log.String()
		if !strings.Contains(log, `"input_tokens":10`) || !strings.Contains(log, `"output_tokens":5`) {
			return fmt.Errorf("log %s", log)
		}
		return nil
	})
	step(sc, `^the gateway's log holds neither "([^"]+)" nor "([^"]+)"$`, func(prompt, answer string) error {
		log := strings.ToLower(tlm.log.String())
		for _, content := range []string{prompt, answer} {
			if strings.Contains(log, strings.ToLower(content)) {
				return fmt.Errorf("the log holds %q: %s", content, log)
			}
		}
		return nil
	})

	step(sc, `^the desktop uses that toolkit for transcription, with no light model chosen$`, func() {})
	step(sc, `^a micro-feature asks the light model for "([^"]+)" through the desktop's helper$`, func(ctx context.Context, feature string) error {
		settings := ports.Settings{Toolkit: tlm.toolkit()}
		settings.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: ports.KleiaToolkit}
		offer := lightmodel.NewOffer(func(ctx context.Context, toolkit ports.ToolkitSettings) ([]ports.Capability, error) {
			info, err := tlm.client.Info(ctx, toolkit)
			return info.Capabilities, err //nolint:wrapcheck // the offer reads the code only
		})
		offer.Refresh(ctx, settings.Toolkit)
		helper := lightmodel.New(lightmodel.Deps{
			Settings: func() ports.Settings { return settings }, Offer: offer, Usage: tlm.usage, Toolkit: tlm.client.LightModel,
		})
		answer, ok := helper.Complete(ctx, lightmodel.Feature(feature), "Suggest the user's next message.", userText("Can you answer Paul?"))
		if !ok {
			answer = ""
		}
		tlm.answers, tlm.errs = append(tlm.answers, answer), append(tlm.errs, nil)
		return nil
	})
	step(sc, `^the micro-feature gets the toolkit's answer "([^"]+)"$`, func(answer string) error {
		if len(tlm.answers) != 1 || tlm.answers[0] != answer {
			return fmt.Errorf("answers %q, want %q", tlm.answers, answer)
		}
		return nil
	})
	step(sc, `^the usage of "([^"]+)" "([^"]+)" is recorded once with no conversation$`, func(provider, model string) error {
		tlm.usage.mu.Lock()
		defer tlm.usage.mu.Unlock()
		if len(tlm.usage.records) != 1 || tlm.usage.records[0] != (lightModelRecord{"", provider, model}) {
			return fmt.Errorf("usage %+v", tlm.usage.records)
		}
		return nil
	})
}

// mustCode is err's coded error, or an empty one.
func mustCode(err error) *errcode.Error {
	if coded, ok := errcode.As(err); ok {
		return coded
	}
	return &errcode.Error{}
}
