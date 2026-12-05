package wire

import (
	"math"
	"strings"

	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// LightRequestToProto converts a light model request of the desktop: the
// system prompt, and the text of each user or assistant message (its text
// parts joined by a line end). A message of another role, or with no text,
// is dropped; no tool is ever sent.
func LightRequestToProto(request ports.Request) *toolkitpb.LightModelCompleteRequest {
	out := &toolkitpb.LightModelCompleteRequest{System: request.System, MaxTokens: clampInt32(request.MaxTokens)}
	for _, message := range request.Messages {
		role := lightRoleToProto(message.Role)
		if role == toolkitpb.LightModelRole_LIGHT_MODEL_ROLE_UNSPECIFIED {
			continue
		}
		var texts []string
		for _, part := range message.Parts {
			if text, ok := part.(ports.TextPart); ok && text.Text != "" {
				texts = append(texts, text.Text)
			}
		}
		if len(texts) == 0 {
			continue
		}
		out.Messages = append(out.Messages, &toolkitpb.LightModelMessage{Role: role, Text: strings.Join(texts, "\n")})
	}
	return out
}

// LightRequestFromProto converts a light model request for the gateway's
// core; a message of an unspecified role (or a newer client's) is dropped.
func LightRequestFromProto(message *toolkitpb.LightModelCompleteRequest) gateway.LightRequest {
	out := gateway.LightRequest{System: message.GetSystem(), MaxTokens: int(message.GetMaxTokens())}
	for _, wireMessage := range message.GetMessages() {
		var role ports.Role
		switch wireMessage.GetRole() { //nolint:exhaustive // the others are dropped
		case toolkitpb.LightModelRole_LIGHT_MODEL_ROLE_USER:
			role = ports.RoleUser
		case toolkitpb.LightModelRole_LIGHT_MODEL_ROLE_ASSISTANT:
			role = ports.RoleAssistant
		default:
			continue
		}
		out.Messages = append(out.Messages, gateway.LightMessage{Role: role, Text: wireMessage.GetText()})
	}
	return out
}

// LightAnswerToProto converts the light model's answer.
func LightAnswerToProto(answer gateway.LightAnswer) *toolkitpb.LightModelCompleteResponse {
	return &toolkitpb.LightModelCompleteResponse{
		Text: answer.Text, InputTokens: clampInt32(answer.InputTokens), OutputTokens: clampInt32(answer.OutputTokens),
	}
}

func lightRoleToProto(role ports.Role) toolkitpb.LightModelRole {
	switch role { //nolint:exhaustive // tool messages are never sent
	case ports.RoleUser:
		return toolkitpb.LightModelRole_LIGHT_MODEL_ROLE_USER
	case ports.RoleAssistant:
		return toolkitpb.LightModelRole_LIGHT_MODEL_ROLE_ASSISTANT
	}
	return toolkitpb.LightModelRole_LIGHT_MODEL_ROLE_UNSPECIFIED
}

// clampInt32 is value within int32's range, negatives as 0.
func clampInt32(value int) int32 {
	return int32(min(max(value, 0), math.MaxInt32)) //nolint:gosec // clamped
}
