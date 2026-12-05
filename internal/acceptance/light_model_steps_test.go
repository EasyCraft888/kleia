package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Light model steps (F15-2, ADR 0098): the "Light model" section (its Wails
// service) and the helper of the core, on a real configuration file. The
// toolkit's Toolkit.Info answer is a fake given to lightmodel.Offer, the
// providers' models a fake of lightmodel.Models over llmtest.

type lightModelWorld struct {
	dir   string
	store *yamlconfig.Store
	offer *lightmodel.Offer
	// advertises is the toolkit's answer to Toolkit.Info.
	advertises bool

	service *wails.LightModelService
	helper  *lightmodel.Helper
	models  *lightModelModels
	usage   *lightModelUsage

	view     wails.LightModelView
	problems []string
	parsed   ports.Settings
	answer   string
	answered bool
	sent     []ports.Message
}

// lightModelModels serves one scripted model for every provider and
// records which were asked.
type lightModelModels struct {
	mu    sync.Mutex
	llm   *llmtest.LLM
	asked []string
}

func (models *lightModelModels) LLM(provider, model string) (ports.LLM, error) {
	models.mu.Lock()
	defer models.mu.Unlock()
	models.asked = append(models.asked, provider+"/"+model)
	if models.llm == nil {
		return nil, errcode.New(errcode.SettingsUnknownProvider, "id", provider)
	}
	return models.llm, nil
}

type lightModelRecord struct {
	conversation    ports.ConversationID
	provider, model string
}

type lightModelUsage struct {
	mu      sync.Mutex
	records []lightModelRecord
}

func (usage *lightModelUsage) Price(string, string, ports.Usage) (float64, bool, bool) {
	return 0, true, false
}

func (usage *lightModelUsage) Record(_ context.Context, conversation ports.ConversationID, provider, model string, _ ports.Usage) error {
	usage.mu.Lock()
	defer usage.mu.Unlock()
	usage.records = append(usage.records, lightModelRecord{conversation, provider, model})
	return nil
}

var lmw *lightModelWorld

// change saves a change of the settings, as another section would.
func (world *lightModelWorld) change(change func(*ports.Settings)) error {
	settings := world.store.Current()
	change(&settings)
	if err := world.store.Save(settings); err != nil {
		return fmt.Errorf("saving the settings: %w", err)
	}
	return nil
}

// refresh asks the fake toolkit again, as the composition root does after
// a save of the toolkit section.
func (world *lightModelWorld) refresh(ctx context.Context) {
	world.offer.Refresh(ctx, world.store.Current().Toolkit)
}

func (world *lightModelWorld) llm() *llmtest.LLM {
	if world.models.llm == nil {
		world.models.llm = llmtest.New()
	}
	return world.models.llm
}

func initLightModel(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		lmw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if lmw != nil {
			_ = os.RemoveAll(lmw.dir)
		}
		return ctx, nil
	})
	world := func() (*lightModelWorld, error) {
		if lmw == nil {
			return nil, errors.New("no configuration file: the Background declares it")
		}
		return lmw, nil
	}

	step(sc, `^a configuration file with the provider "([^"]+)"$`, func(ctx context.Context, provider string) error {
		dir, err := os.MkdirTemp("", "kleia-light-model-")
		if err != nil {
			return fmt.Errorf("temporary folder: %w", err)
		}
		path := filepath.Join(dir, "config.yaml")
		content := fmt.Sprintf("version: 1\nproviders:\n  - id: %s\n    kind: openai\n    base_url: http://localhost:1234/v1\n", provider)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return fmt.Errorf("configuration file: %w", err)
		}
		store := yamlconfig.New(path)
		if _, err := store.Load(ctx); err != nil {
			return fmt.Errorf("loading: %w", err)
		}
		if _, ok := store.Pending(); ok {
			if _, err := store.Approve(); err != nil {
				return fmt.Errorf("approving the configuration file: %w", err)
			}
		}
		w := &lightModelWorld{dir: dir, store: store, models: &lightModelModels{}, usage: &lightModelUsage{}}
		w.offer = lightmodel.NewOffer(func(context.Context, ports.ToolkitSettings) ([]ports.Capability, error) {
			if w.advertises {
				return []ports.Capability{ports.CapabilityTranscription, ports.CapabilityLightModel}, nil
			}
			return []ports.Capability{ports.CapabilityTranscription}, nil
		})
		w.helper = lightmodel.New(lightmodel.Deps{Settings: store.Current, Offer: w.offer, Models: w.models, Usage: w.usage})
		w.service = wails.NewLightModelService(wails.LightModelDeps{Store: store, Offer: w.helper})
		lmw = w
		return nil
	})

	// Loading.
	step(sc, `^the configuration file names the light model provider "([^"]+)" with the model "([^"]+)"$`, func(provider, model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(w.store.Path())
		if err != nil {
			return fmt.Errorf("reading the file: %w", err)
		}
		data = append(data, fmt.Sprintf("light_model:\n  provider: %s\n  model: %s\n", provider, model)...)
		w.parsed, w.problems = yamlconfig.Parse(data)
		return nil
	})
	step(sc, `^loading the file reports a problem on "([^"]+)"$`, func(key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if len(w.problems) != 1 || !strings.HasPrefix(w.problems[0], key+":") {
			return fmt.Errorf("problems %v, want one on %s", w.problems, key)
		}
		return nil
	})
	step(sc, `^no light model is chosen$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.parsed.LightModel.Chosen() {
			return fmt.Errorf("light model %+v, want none", w.parsed.LightModel)
		}
		return nil
	})

	// The situation.
	step(sc, `^transcription uses the Kleia toolkit$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.change(func(settings *ports.Settings) {
			settings.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: ports.KleiaToolkit}
		})
	})
	step(sc, `^transcription no longer uses the Kleia toolkit$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.change(func(settings *ports.Settings) { settings.Transcription.CapabilityChoice = ports.CapabilityChoice{} })
	})
	step(sc, `^the toolkit (advertises|does not advertise) a light model$`, func(ctx context.Context, answer string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.advertises = answer == "advertises"
		w.refresh(ctx)
		return nil
	})

	// The section.
	step(sc, `^the user opens the light model section$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.view = w.service.View()
		return nil
	})
	step(sc, `^the section shows no choice, the light model in force being "([^"]+)"$`, func(provider string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.view.Provider != "" || w.view.EffectiveProvider != provider || !w.view.ToolkitOffers {
			return fmt.Errorf("view %+v, want no choice and %s in force", w.view, provider)
		}
		return nil
	})
	step(sc, `^the section shows no choice and no light model in force$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.view.Provider != "" || w.view.EffectiveProvider != "" || w.view.ToolkitOffers {
			return fmt.Errorf("view %+v, want no light model", w.view)
		}
		return nil
	})
	switchOf := func(view wails.LightModelView, feature string) (wails.LightModelSwitchView, error) {
		switch lightmodel.Feature(feature) {
		case lightmodel.Suggestions:
			return view.Switches.Suggestions, nil
		case lightmodel.Titles:
			return view.Switches.Titles, nil
		case lightmodel.CommandSummaries:
			return view.Switches.CommandSummaries, nil
		}
		return wails.LightModelSwitchView{}, fmt.Errorf("no switch %q", feature)
	}
	expectSwitch := func(feature, state, why string) error {
		w, err := world()
		if err != nil {
			return err
		}
		got, err := switchOf(w.view, feature)
		if err != nil {
			return err
		}
		want := wails.LightModelSwitchView{On: state == "on", Explicit: why == "by the user's choice"}
		if got != want {
			return fmt.Errorf("switch %s %+v, want %+v", feature, got, want)
		}
		return nil
	}
	step(sc, `^the switches "([^"]+)", "([^"]+)" and "([^"]+)" are (on|off), (following the situation)$`, func(first, second, third, state, why string) error {
		for _, feature := range []string{first, second, third} {
			if err := expectSwitch(feature, state, why); err != nil {
				return err
			}
		}
		return nil
	})
	step(sc, `^the switch "([^"]+)" is (on|off), (following the situation|by the user's choice)$`, expectSwitch)
	step(sc, `^the user turns the switch "([^"]+)" (on|off)$`, func(feature, state string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.service.SetSwitch(feature, state == "on")
	})
	step(sc, `^the user chooses the light model "([^"]+)" with the model "([^"]+)"$`, func(provider, model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.service.SetChoice(wails.LightModelChoiceView{Provider: provider, Model: model})
	})

	// The file.
	reload := func(ctx context.Context) (ports.LightModelSettings, error) {
		w, err := world()
		if err != nil {
			return ports.LightModelSettings{}, err
		}
		settings, err := yamlconfig.New(w.store.Path()).Load(ctx)
		if err != nil {
			return ports.LightModelSettings{}, fmt.Errorf("loading the file: %w", err)
		}
		return settings.LightModel, nil
	}
	step(sc, `^the configuration file holds the light model switch "([^"]+)" set to (true|false)$`, func(ctx context.Context, feature, value string) error {
		lightModel, err := reload(ctx)
		if err != nil {
			return err
		}
		stored := lightmodel.Stored(lightModel, lightmodel.Feature(feature))
		if stored == nil || *stored != (value == "true") {
			return fmt.Errorf("switch %s stored %v, want %s", feature, stored, value)
		}
		return nil
	})
	step(sc, `^the configuration file holds no light model switch "([^"]+)"$`, func(ctx context.Context, feature string) error {
		lightModel, err := reload(ctx)
		if err != nil {
			return err
		}
		if stored := lightmodel.Stored(lightModel, lightmodel.Feature(feature)); stored != nil {
			return fmt.Errorf("switch %s stored %v, want absent", feature, *stored)
		}
		return nil
	})
	step(sc, `^the configuration file holds the light model "([^"]+)" with the model "([^"]+)"$`, func(ctx context.Context, provider, model string) error {
		lightModel, err := reload(ctx)
		if err != nil {
			return err
		}
		if lightModel.Provider != provider || lightModel.Model != model {
			return fmt.Errorf("light model %+v, want %s %s", lightModel.CapabilityChoice, provider, model)
		}
		return nil
	})

	// The helper.
	step(sc, `^the light model "([^"]+)" answers "([^"]+)"$`, func(_, answer string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.llm().Push(llmtest.Text(answer))
		return nil
	})
	step(sc, `^the light model "([^"]+)" fails with the code "([^"]+)"$`, func(provider, code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.llm().Push(llmtest.Refuse(errcode.New(errcode.Code(code), "provider", provider)), llmtest.Text("never"))
		return nil
	})
	step(sc, `^the default model is "([^"]+)"$`, func(model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.change(func(settings *ports.Settings) { settings.DefaultModel = model })
	})
	ask := func(ctx context.Context, feature string, messages []ports.Message) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.sent = messages
		w.answer, w.answered = w.helper.Complete(ctx, lightmodel.Feature(feature), "Suggest the user's next message.", messages)
		return nil
	}
	step(sc, `^a micro-feature asks the light model for "([^"]+)"$`, func(ctx context.Context, feature string) error {
		return ask(ctx, feature, []ports.Message{
			{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Hello"}}},
		})
	})
	step(sc, `^a micro-feature asks the light model for "([^"]+)" with (\d+) messages of (\d+) words$`, func(ctx context.Context, feature string, count, words int) error {
		messages := make([]ports.Message, count)
		for index := range messages {
			text := strings.Repeat(fmt.Sprintf("word%d ", index), words) + fmt.Sprintf("end of message %d", index)
			messages[index] = ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: text}}}
		}
		return ask(ctx, feature, messages)
	})
	step(sc, `^the micro-feature gets no answer$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.answered || w.answer != "" {
			return fmt.Errorf("answered %q, want nothing", w.answer)
		}
		return nil
	})
	step(sc, `^the micro-feature gets the answer "([^"]+)"$`, func(answer string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if !w.answered || w.answer != answer {
			return fmt.Errorf("answered %q (%v), want %q", w.answer, w.answered, answer)
		}
		return nil
	})
	step(sc, `^the light model received no request$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if requests := w.llm().Requests(); len(requests) != 0 || len(w.models.asked) != 0 {
			return fmt.Errorf("%d requests, models asked %v, want none", len(requests), w.models.asked)
		}
		return nil
	})
	step(sc, `^the light model received 1 request, for the model "([^"]+)", capped at (\d+) tokens$`, func(model string, tokens int) error {
		w, err := world()
		if err != nil {
			return err
		}
		requests := w.llm().Requests()
		if len(requests) != 1 || requests[0].Model != model || requests[0].MaxTokens != tokens || len(requests[0].Tools) != 0 {
			return fmt.Errorf("requests %+v, want one for %s capped at %d", requests, model, tokens)
		}
		return nil
	})
	step(sc, `^the request holds at most (\d+) tokens, the end of the last message whole$`, func(limit int) error {
		w, err := world()
		if err != nil {
			return err
		}
		request := w.llm().Requests()[0]
		total := attachment.TextTokens(int64(len(request.System)))
		var texts []string
		for _, message := range request.Messages {
			for _, part := range message.Parts {
				text, _ := part.(ports.TextPart)
				texts = append(texts, text.Text)
				total += attachment.TextTokens(int64(len(text.Text)))
			}
		}
		if total > limit {
			return fmt.Errorf("%d tokens sent, over %d", total, limit)
		}
		last := w.sent[len(w.sent)-1].Parts[0].(ports.TextPart).Text
		if len(texts) == 0 || !strings.HasSuffix(last, texts[len(texts)-1]) || !strings.HasSuffix(texts[len(texts)-1], fmt.Sprintf("end of message %d", len(w.sent)-1)) {
			return errors.New("the most recent text is not what is sent last")
		}
		if strings.Contains(strings.Join(texts, ""), "end of message 0") {
			return errors.New("the oldest message was sent whole")
		}
		return nil
	})
	step(sc, `^the usage of "([^"]+)" "([^"]+)" is recorded with no conversation$`, func(provider, model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		records := w.usage.records
		if len(records) != 1 || records[0] != (lightModelRecord{"", provider, model}) {
			return fmt.Errorf("usage %+v, want one record of %s %s with no conversation", records, provider, model)
		}
		return nil
	})
	step(sc, `^only the model "([^"]+)" was asked$`, func(model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if len(w.models.asked) != 1 || w.models.asked[0] != model || len(w.llm().Requests()) != 1 {
			return fmt.Errorf("models asked %v, %d requests, want %s once", w.models.asked, len(w.llm().Requests()), model)
		}
		return nil
	})
}
