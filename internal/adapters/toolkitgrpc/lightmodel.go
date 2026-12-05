package toolkitgrpc

import (
	"context"
	"fmt"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// LightModel is the toolkit's light model for the toolkit's settings
// (LightModel.Complete, ADR 0098), as a ports.LLM: the system prompt and
// the text of the user and assistant messages are sent, nothing else (no
// tool, no image); the answer comes as one text delta, then Done with the
// gateway's counts. It matches lightmodel.ToolkitFactory.
func (client *Client) LightModel(toolkit ports.ToolkitSettings) ports.LLM {
	return &toolkitLightModel{client: client, toolkit: toolkit}
}

type toolkitLightModel struct {
	client  *Client
	toolkit ports.ToolkitSettings
}

// Capabilities are a text model's with no tool, its window the light
// model's caps.
func (*toolkitLightModel) Capabilities() ports.Capabilities {
	return ports.Capabilities{ContextWindow: ports.LightModelMaxInputTokens + ports.LightModelMaxAnswerTokens}
}

// Complete makes the call. A failure to resolve the toolkit's key, or to
// dial, is returned at once; the call's own failure ends the stream, its
// error the one the gateway sent (wire.FromStatus), naming the toolkit.
func (model *toolkitLightModel) Complete(ctx context.Context, request ports.Request) (<-chan ports.Event, error) {
	ctx, conn, release, err := model.client.keyed(ctx, model.toolkit)
	if err != nil {
		return nil, &ports.ModelError{Provider: ports.KleiaToolkit, Err: fmt.Errorf("toolkit: light model: %w", err)}
	}
	events := make(chan ports.Event, 2)
	go func() {
		defer close(events)
		defer release()
		response, err := toolkitpb.NewLightModelClient(conn).Complete(ctx, wire.LightRequestToProto(request))
		if err != nil {
			events <- ports.Failure{Err: &ports.ModelError{
				Provider: ports.KleiaToolkit,
				Err:      fmt.Errorf("toolkit: light model: %w", wire.FromStatus(ctx, ports.CapabilityLightModel, err)),
			}}
			return
		}
		events <- ports.TextDelta{Text: response.GetText()}
		events <- ports.Done{Reason: ports.StopEndTurn, Usage: ports.Usage{
			InputTokens: int(response.GetInputTokens()), OutputTokens: int(response.GetOutputTokens()),
		}}
	}()
	return events, nil
}
