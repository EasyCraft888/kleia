package toolkitgrpc_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// collect reads a light model's stream: its text, its usage and its failure.
func collect(t *testing.T, model ports.LLM, request ports.Request) (string, ports.Usage, error) {
	t.Helper()
	events, err := model.Complete(context.Background(), request)
	if err != nil {
		return "", ports.Usage{}, err
	}
	var text strings.Builder
	var usage ports.Usage
	var failure error
	for event := range events {
		switch event := event.(type) {
		case ports.TextDelta:
			text.WriteString(event.Text)
		case ports.Done:
			usage = event.Usage
		case ports.Failure:
			failure = event.Err
		}
	}
	return text.String(), usage, failure
}

func textMessage(role ports.Role, parts ...ports.Part) ports.Message {
	return ports.Message{Role: role, Parts: parts}
}

func TestLightModelThroughTheGateway(t *testing.T) {
	upstream := llmtest.New(llmtest.Text("A title"))
	client, toolkit, _ := setup(t, gateway.Upstreams{LightModel: upstream})
	info, err := client.Info(context.Background(), toolkit)
	if err != nil || !slices.Contains(info.Capabilities, ports.CapabilityLightModel) {
		t.Fatalf("info %+v, %v", info, err)
	}
	model := client.LightModel(toolkit)
	if model.Capabilities().Tools {
		t.Error("the light model takes tools")
	}
	text, usage, err := collect(t, model, ports.Request{
		System: "Write a title.", MaxTokens: 999,
		Tools: []ports.ToolSpec{{Name: "never"}},
		Messages: []ports.Message{
			textMessage(ports.RoleUser, ports.TextPart{Text: "first"}, ports.ImagePart{MediaType: "image/png"}, ports.TextPart{Text: "second"}),
			textMessage(ports.RoleAssistant, ports.TextPart{Text: "answer"}),
			textMessage(ports.RoleTool, ports.ToolResultPart{Content: "tool output"}),
			textMessage(ports.RoleUser, ports.ImagePart{MediaType: "image/png"}),
		},
	})
	if err != nil || text != "A title" || usage != (ports.Usage{InputTokens: 10, OutputTokens: 5}) {
		t.Fatalf("answer %q, usage %+v, %v", text, usage, err)
	}
	sent := upstream.Requests()[0]
	if len(sent.Tools) != 0 || sent.MaxTokens != ports.LightModelMaxAnswerTokens || len(sent.Messages) != 2 {
		t.Fatalf("sent %+v", sent)
	}
	first, _ := sent.Messages[0].Parts[0].(ports.TextPart)
	second, _ := sent.Messages[1].Parts[0].(ports.TextPart)
	if first.Text != "first\nsecond" || sent.Messages[1].Role != ports.RoleAssistant || second.Text != "answer" {
		t.Errorf("messages %+v", sent.Messages)
	}
}

func TestLightModelFailuresComeBackCoded(t *testing.T) {
	upstream := llmtest.New(llmtest.Text("ok"))
	client, toolkit, _ := setup(t, gateway.Upstreams{LightModel: upstream})
	long := ports.Request{Messages: []ports.Message{
		textMessage(ports.RoleUser, ports.TextPart{Text: strings.Repeat("a", 4*ports.LightModelMaxInputTokens+1)}),
	}}
	_, _, err := collect(t, client.LightModel(toolkit), long)
	coded, ok := errcode.As(err)
	var modelError *ports.ModelError
	if !ok || coded.Code != errcode.LightModelInputTooLong || coded.Params["limit"] != "2000" ||
		!errors.Is(err, ports.ErrModelContextTooLong) || !errors.As(err, &modelError) || modelError.Provider != ports.KleiaToolkit {
		t.Errorf("too long: %v", err)
	}

	unconfigured, toolkit, _ := setup(t, gateway.Upstreams{})
	_, _, err = collect(t, unconfigured.LightModel(toolkit), ports.Request{})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnsupported || coded.Params["capability"] != "light_model" {
		t.Errorf("not configured: %v", err)
	}
}

func TestLightModelRateLimitedComesBackCoded(t *testing.T) {
	servers := &gateways{}
	servers.start(t, "127.0.0.1:8765", gateway.Upstreams{LightModel: llmtest.New(llmtest.Text("ok"))})
	client := toolkitgrpc.New(toolkitgrpc.Options{Dialer: servers.Dial})
	t.Cleanup(func() { _ = client.Close() })
	model := client.LightModel(ports.ToolkitSettings{})
	request := ports.Request{Messages: []ports.Message{textMessage(ports.RoleUser, ports.TextPart{Text: "hi"})}}
	var err error
	for range gateway.DefaultLightModelRate + 1 {
		_, _, err = collect(t, model, request)
	}
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.LightModelRateLimited || coded.Params["retry_after"] == "" ||
		!errors.Is(err, ports.ErrModelRateLimited) {
		t.Errorf("over the rate: %v", err)
	}
}

func TestLightModelOfAnUnreachableGateway(t *testing.T) {
	client := toolkitgrpc.New(toolkitgrpc.Options{Dialer: (&gateways{}).Dial})
	t.Cleanup(func() { _ = client.Close() })
	_, _, err := collect(t, client.LightModel(ports.ToolkitSettings{}), ports.Request{})
	if !errors.Is(err, ports.ErrModelUnreachable) {
		t.Errorf("unreachable: %v", err)
	}
	_, _, err = collect(t, client.LightModel(ports.ToolkitSettings{URL: "ftp://nowhere"}), ports.Request{})
	if err == nil {
		t.Error("an invalid address answered")
	}
}
