package wire_test

import (
	"math"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

func TestLightRequestFromProtoDropsUnknownRoles(t *testing.T) {
	got := wire.LightRequestFromProto(&toolkitpb.LightModelCompleteRequest{System: "s", MaxTokens: 20, Messages: []*toolkitpb.LightModelMessage{
		{Role: toolkitpb.LightModelRole_LIGHT_MODEL_ROLE_USER, Text: "question"},
		{Role: toolkitpb.LightModelRole_LIGHT_MODEL_ROLE_UNSPECIFIED, Text: "dropped"},
		{Role: toolkitpb.LightModelRole(42), Text: "a newer role"},
		{Role: toolkitpb.LightModelRole_LIGHT_MODEL_ROLE_ASSISTANT, Text: "answer"},
	}})
	if got.System != "s" || got.MaxTokens != 20 || len(got.Messages) != 2 ||
		got.Messages[0] != (gateway.LightMessage{Role: ports.RoleUser, Text: "question"}) ||
		got.Messages[1] != (gateway.LightMessage{Role: ports.RoleAssistant, Text: "answer"}) {
		t.Errorf("request %+v", got)
	}
}

func TestLightProtoClampsItsCounts(t *testing.T) {
	answer := wire.LightAnswerToProto(gateway.LightAnswer{Text: "t", InputTokens: math.MaxInt64, OutputTokens: -1})
	if answer.GetInputTokens() != math.MaxInt32 || answer.GetOutputTokens() != 0 {
		t.Errorf("answer %+v", answer)
	}
	if request := wire.LightRequestToProto(ports.Request{MaxTokens: -4}); request.GetMaxTokens() != 0 {
		t.Errorf("max tokens %d", request.GetMaxTokens())
	}
}
