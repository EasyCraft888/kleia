package lightmodel_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

type models struct {
	mu    sync.Mutex
	llm   ports.LLM
	err   error
	asked []string
}

func (fake *models) LLM(provider, model string) (ports.LLM, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.asked = append(fake.asked, provider+"/"+model)
	return fake.llm, fake.err
}

type record struct {
	conversation    ports.ConversationID
	provider, model string
	usage           ports.Usage
}

type usage struct {
	mu      sync.Mutex
	records []record
	err     error
}

func (fake *usage) Price(string, string, ports.Usage) (float64, bool, bool) { return 0, true, false }

func (fake *usage) Record(_ context.Context, conversation ports.ConversationID, provider, model string, used ports.Usage) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.records = append(fake.records, record{conversation, provider, model, used})
	return fake.err
}

func on() *bool  { value := true; return &value }
func off() *bool { value := false; return &value }

func withProvider(provider, model string) ports.Settings {
	return ports.Settings{
		Providers:  []ports.ProviderConfig{{ID: "lmstudio", Kind: "openai"}},
		LightModel: ports.LightModelSettings{CapabilityChoice: ports.CapabilityChoice{Provider: provider, Model: model}},
	}
}

func withToolkit() ports.Settings {
	return ports.Settings{Transcription: ports.TranscriptionSettings{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}}}
}

func advertising(advertises bool) *lightmodel.Offer {
	offer := lightmodel.NewOffer(func(context.Context, ports.ToolkitSettings) ([]ports.Capability, error) {
		if advertises {
			return []ports.Capability{ports.CapabilityTranscription, ports.CapabilityLightModel}, nil
		}
		return []ports.Capability{ports.CapabilityTranscription}, nil
	})
	offer.Refresh(context.Background(), ports.ToolkitSettings{})
	return offer
}

func message(role ports.Role, text string) ports.Message {
	return ports.Message{Role: role, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: text}}}
}

func helperOver(settings ports.Settings, deps lightmodel.Deps) *lightmodel.Helper {
	deps.Settings = func() ports.Settings { return settings }
	return lightmodel.New(deps)
}

func TestTheSituationDecidesAnUnsetChoiceAndAbsentSwitches(t *testing.T) {
	cases := map[string]struct {
		settings  ports.Settings
		offers    bool
		effective string
		enabled   bool
	}{
		"nothing":                        {ports.Settings{}, false, "", false},
		"toolkit offers":                 {withToolkit(), true, ports.KleiaToolkit, true},
		"provider, toolkit offers":       {withProvider("lmstudio", "qwen"), true, "lmstudio", false},
		"provider, no toolkit":           {withProvider("lmstudio", "qwen"), false, "lmstudio", false},
		"chosen toolkit, does not offer": {withProvider(ports.KleiaToolkit, ""), false, ports.KleiaToolkit, false},
		"chosen toolkit, offers it":      {withProvider(ports.KleiaToolkit, ""), true, ports.KleiaToolkit, true},
		"a switch with no model is off":  {ports.Settings{LightModel: ports.LightModelSettings{Titles: on()}}, false, "", false},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			if got := lightmodel.Effective(test.settings, test.offers).Provider; got != test.effective {
				t.Fatalf("effective %q, want %q", got, test.effective)
			}
			if got := lightmodel.Enabled(test.settings, test.offers, lightmodel.Titles); got != test.enabled {
				t.Fatalf("enabled %v, want %v", got, test.enabled)
			}
		})
	}
}

func TestAnExplicitSwitchWinsOverTheDefault(t *testing.T) {
	settings := withToolkit()
	settings.LightModel.Suggestions = off()
	if lightmodel.Enabled(settings, true, lightmodel.Suggestions) {
		t.Fatal("an explicit off must win over the toolkit's default")
	}
	settings = withProvider("lmstudio", "qwen")
	settings.LightModel.Titles = on()
	if !lightmodel.Enabled(settings, false, lightmodel.Titles) {
		t.Fatal("an explicit on must win over the provider's default")
	}
}

func TestOnlyAValueThatDiffersFromTheDefaultIsWritten(t *testing.T) {
	var lightModel ports.LightModelSettings
	for _, feature := range lightmodel.Features() {
		lightModel = lightmodel.WithSwitch(lightModel, feature, false, true)
		if stored := lightmodel.Stored(lightModel, feature); stored == nil || *stored {
			t.Fatalf("%s: off against an on default must be written false, got %v", feature, stored)
		}
		lightModel = lightmodel.WithSwitch(lightModel, feature, true, true)
		if stored := lightmodel.Stored(lightModel, feature); stored != nil {
			t.Fatalf("%s: the default must be written as absent, got %v", feature, *stored)
		}
	}
	if lightmodel.Stored(lightModel, "other") != nil || lightmodel.Feature("other").Valid() {
		t.Fatal("an unknown feature has no switch")
	}
}

func TestTheOfferHoldsForTheAddressAsked(t *testing.T) {
	offer := advertising(true)
	if !offer.Advertises(ports.ToolkitSettings{}) {
		t.Fatal("the toolkit advertised the light model")
	}
	if offer.Advertises(ports.ToolkitSettings{URL: "https://toolkit.example.com"}) {
		t.Fatal("an answer holds for the address asked only")
	}
	if !lightmodel.ToolkitOffers(withToolkit(), offer.Advertises(ports.ToolkitSettings{})) {
		t.Fatal("a toolkit in use that advertises it offers it")
	}
	if lightmodel.ToolkitOffers(ports.Settings{}, true) {
		t.Fatal("a toolkit no capability uses offers nothing")
	}
	var none *lightmodel.Offer
	none.Refresh(context.Background(), ports.ToolkitSettings{})
	if none.Advertises(ports.ToolkitSettings{}) {
		t.Fatal("no offer advertises nothing")
	}
}

func TestAFailedInfoDoesNotAdvertise(t *testing.T) {
	offer := lightmodel.NewOffer(func(context.Context, ports.ToolkitSettings) ([]ports.Capability, error) {
		return []ports.Capability{ports.CapabilityLightModel}, errcode.New(errcode.ModelUnreachable, "provider", ports.KleiaToolkit)
	})
	offer.Refresh(context.Background(), ports.ToolkitSettings{})
	if offer.Advertises(ports.ToolkitSettings{}) {
		t.Fatal("a failed Info advertises nothing")
	}
	offer = lightmodel.NewOffer(func(context.Context, ports.ToolkitSettings) ([]ports.Capability, error) {
		return nil, errors.New("down")
	})
	offer.Refresh(context.Background(), ports.ToolkitSettings{})
	if offer.Advertises(ports.ToolkitSettings{}) {
		t.Fatal("an unreachable toolkit advertises nothing")
	}
}

func TestALaterRefreshWins(t *testing.T) {
	release := make(chan struct{})
	first := true
	var mu sync.Mutex
	offer := lightmodel.NewOffer(func(context.Context, ports.ToolkitSettings) ([]ports.Capability, error) {
		mu.Lock()
		slow := first
		first = false
		mu.Unlock()
		if slow {
			<-release
			return []ports.Capability{ports.CapabilityLightModel}, nil
		}
		return nil, nil
	})
	done := make(chan struct{})
	go func() {
		offer.Refresh(context.Background(), ports.ToolkitSettings{})
		close(done)
	}()
	for {
		mu.Lock()
		started := !first
		mu.Unlock()
		if started {
			break
		}
		time.Sleep(time.Millisecond)
	}
	offer.Refresh(context.Background(), ports.ToolkitSettings{})
	close(release)
	<-done
	if offer.Advertises(ports.ToolkitSettings{}) {
		t.Fatal("the answer of an older refresh must not overwrite a newer one")
	}
}

func TestCompleteAnswersPlainTextAndRecordsUsageWithNoConversation(t *testing.T) {
	llm := llmtest.New(llmtest.Text("```\nA  short\n", "`title`\n```"))
	fakeModels := &models{llm: llm}
	fakeUsage := &usage{}
	settings := withProvider("lmstudio", "qwen")
	settings.LightModel.Titles = on()
	helper := helperOver(settings, lightmodel.Deps{Models: fakeModels, Usage: fakeUsage})
	if !helper.Enabled(lightmodel.Titles) || helper.Enabled(lightmodel.Suggestions) {
		t.Fatal("titles on, suggestions off by the provider's default")
	}
	answer, ok := helper.Complete(context.Background(), lightmodel.Titles, "Write a title.", []ports.Message{message(ports.RoleUser, "Hello")})
	if !ok || answer != "A short title" {
		t.Fatalf("answer %q, %v", answer, ok)
	}
	requests := llm.Requests()
	if len(requests) != 1 || requests[0].MaxTokens != lightmodel.MaxAnswerTokens || requests[0].Model != "qwen" || requests[0].System != "Write a title." {
		t.Fatalf("requests %+v", requests)
	}
	if len(fakeUsage.records) != 1 || fakeUsage.records[0].conversation != "" || fakeUsage.records[0].provider != "lmstudio" || fakeUsage.records[0].model != "qwen" {
		t.Fatalf("usage %+v", fakeUsage.records)
	}
}

func TestCompleteAnswersNothingWhenOffOrWithNoModel(t *testing.T) {
	llm := llmtest.New()
	fakeModels := &models{llm: llm}
	for name, settings := range map[string]ports.Settings{
		"no model":   {LightModel: ports.LightModelSettings{Suggestions: on()}},
		"switch off": withProvider("lmstudio", "qwen"),
	} {
		helper := helperOver(settings, lightmodel.Deps{Models: fakeModels})
		if answer, ok := helper.Complete(context.Background(), lightmodel.Suggestions, "", []ports.Message{message(ports.RoleUser, "Hi")}); ok || answer != "" {
			t.Fatalf("%s: answer %q", name, answer)
		}
	}
	if len(fakeModels.asked) != 0 || len(llm.Requests()) != 0 {
		t.Fatalf("no model may be asked: %v", fakeModels.asked)
	}
}

func TestTheToolkitWithNoFactoryIsNoLightModel(t *testing.T) {
	fakeModels := &models{}
	helper := helperOver(withToolkit(), lightmodel.Deps{Offer: advertising(true), Models: fakeModels})
	if !helper.Enabled(lightmodel.Suggestions) {
		t.Fatal("the toolkit's default turns the switch on")
	}
	if _, ok := helper.Complete(context.Background(), lightmodel.Suggestions, "", []ports.Message{message(ports.RoleUser, "Hi")}); ok {
		t.Fatal("no toolkit factory: no answer")
	}
	if len(fakeModels.asked) != 0 {
		t.Fatalf("no provider may stand in for the toolkit: %v", fakeModels.asked)
	}
}

func TestTheToolkitFactoryServesTheToolkitChoice(t *testing.T) {
	llm := llmtest.New(llmtest.Text("Next?"))
	fakeUsage := &usage{}
	var given ports.ToolkitSettings
	settings := withToolkit()
	settings.Toolkit = ports.ToolkitSettings{URL: "http://127.0.0.1:8765"}
	helper := helperOver(settings, lightmodel.Deps{Offer: advertising(true), Usage: fakeUsage, Toolkit: func(toolkit ports.ToolkitSettings) ports.LLM {
		given = toolkit
		return llm
	}})
	answer, ok := helper.Complete(context.Background(), lightmodel.Suggestions, "", []ports.Message{message(ports.RoleUser, "Hi")})
	if !ok || answer != "Next?" || given.URL != "http://127.0.0.1:8765" {
		t.Fatalf("answer %q, %v, toolkit %+v", answer, ok, given)
	}
	if len(fakeUsage.records) != 1 || fakeUsage.records[0].provider != ports.KleiaToolkit || fakeUsage.records[0].model != ports.ToolkitLightModel {
		t.Fatalf("usage %+v", fakeUsage.records)
	}
}

func TestAFailureAnswersNothingAndIsNeverRetried(t *testing.T) {
	for name, turn := range map[string]llmtest.Turn{
		"refused": llmtest.Refuse(errcode.New(errcode.ModelUnreachable, "provider", "lmstudio")),
		"failed":  llmtest.Fail(errors.New("broken"), true),
	} {
		t.Run(name, func(t *testing.T) {
			llm := llmtest.New(turn, llmtest.Text("never"))
			fakeModels := &models{llm: llm}
			settings := withProvider("lmstudio", "qwen")
			settings.LightModel.Suggestions = on()
			settings.DefaultModel = "anthropic/claude"
			helper := helperOver(settings, lightmodel.Deps{Models: fakeModels, Usage: &usage{err: errors.New("ledger")}})
			if answer, ok := helper.Complete(context.Background(), lightmodel.Suggestions, "", []ports.Message{message(ports.RoleUser, "Hi")}); ok || answer != "" {
				t.Fatalf("answer %q", answer)
			}
			if len(fakeModels.asked) != 1 || len(llm.Requests()) != 1 {
				t.Fatalf("one call to one model, got %v and %d requests", fakeModels.asked, len(llm.Requests()))
			}
		})
	}
}

func TestAModelThatCannotBeBuiltAnswersNothing(t *testing.T) {
	settings := withProvider("lmstudio", "qwen")
	settings.LightModel.Suggestions = on()
	helper := helperOver(settings, lightmodel.Deps{Models: &models{err: errcode.New(errcode.SettingsUnknownProvider, "id", "lmstudio")}})
	if _, ok := helper.Complete(context.Background(), lightmodel.Suggestions, "", []ports.Message{message(ports.RoleUser, "Hi")}); ok {
		t.Fatal("no model: no answer")
	}
	helper = helperOver(settings, lightmodel.Deps{})
	if _, ok := helper.Complete(context.Background(), lightmodel.Suggestions, "", []ports.Message{message(ports.RoleUser, "Hi")}); ok {
		t.Fatal("no models: no answer")
	}
}

func TestATimeoutAnswersNothing(t *testing.T) {
	llm := llmtest.New(llmtest.Hang())
	settings := withProvider("lmstudio", "qwen")
	settings.LightModel.Suggestions = on()
	helper := helperOver(settings, lightmodel.Deps{Models: &models{llm: llm}})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, ok := helper.Complete(ctx, lightmodel.Suggestions, "", []ports.Message{message(ports.RoleUser, "Hi")}); ok {
		t.Fatal("past the caller's deadline: no answer")
	}
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if _, ok := helper.Complete(cancelled, lightmodel.Suggestions, "", []ports.Message{message(ports.RoleUser, "Hi")}); ok {
		t.Fatal("a cancelled caller: no answer")
	}
}

func TestAnEmptyAnswerOrInputIsNothing(t *testing.T) {
	llm := llmtest.New(llmtest.Text("  ``` "))
	settings := withProvider("lmstudio", "qwen")
	settings.LightModel.Suggestions = on()
	helper := helperOver(settings, lightmodel.Deps{Models: &models{llm: llm}})
	if _, ok := helper.Complete(context.Background(), lightmodel.Suggestions, "", nil); ok || len(llm.Requests()) != 0 {
		t.Fatal("no text to send: no call")
	}
	if _, ok := helper.Complete(context.Background(), lightmodel.Suggestions, "", []ports.Message{message(ports.RoleUser, "Hi")}); ok {
		t.Fatal("an empty answer is no answer")
	}
}

func TestCompleteRawKeepsTheLines(t *testing.T) {
	llm := llmtest.New(llmtest.Text("Trip to Lisbon\n", "Second line"), llmtest.Text(" \n "))
	settings := withProvider("lmstudio", "qwen")
	settings.LightModel.Titles = on()
	helper := helperOver(settings, lightmodel.Deps{Models: &models{llm: llm}})
	answer, ok := helper.CompleteRaw(context.Background(), lightmodel.Titles, "", []ports.Message{message(ports.RoleUser, "Hi")})
	if !ok || answer != "Trip to Lisbon\nSecond line" {
		t.Fatalf("answer %q, %v", answer, ok)
	}
	if _, ok := helper.CompleteRaw(context.Background(), lightmodel.Titles, "", []ports.Message{message(ports.RoleUser, "Hi")}); ok {
		t.Fatal("a blank answer is no answer")
	}
}

func TestCutKeepsTheMostRecentTextWithinTheCap(t *testing.T) {
	old := strings.Repeat("o", 6000)
	middle := "é" + strings.Repeat("m", 8000)
	recent := strings.Repeat("r", 400)
	system := strings.Repeat("s", 400)
	kept := lightmodel.Cut(system, []ports.Message{
		message(ports.RoleUser, old),
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.ImagePart{}}},
		message(ports.RoleAssistant, middle),
		message(ports.RoleUser, recent),
	})
	if len(kept) != 2 {
		t.Fatalf("kept %d messages, want the two most recent", len(kept))
	}
	total := attachment.TextTokens(int64(len(system)))
	for _, kept := range kept {
		total += attachment.TextTokens(int64(len(kept.Parts[0].(ports.TextPart).Text)))
	}
	if total > lightmodel.MaxInputTokens {
		t.Fatalf("%d tokens sent, over the cap", total)
	}
	if kept[1].Parts[0].(ports.TextPart).Text != recent || kept[0].Role != ports.RoleAssistant {
		t.Fatal("the most recent message is kept whole, the one before cut")
	}
	if cut := kept[0].Parts[0].(ports.TextPart).Text; !strings.HasSuffix(middle, cut) || strings.HasPrefix(cut, "é") {
		t.Fatalf("the cut message keeps its end: %d bytes", len(cut))
	}
}

func TestPlainFoldsTheAnswer(t *testing.T) {
	if got := lightmodel.Plain(" ```go\n`a`\n\tb ``` "); got != "go a b" {
		t.Fatalf("plain %q", got)
	}
}
