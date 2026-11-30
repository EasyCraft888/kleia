package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// toolHandler relays the calls of one tool to its server's session. It is
// registered while the session lives and removed with it.
type toolHandler struct {
	session *mcp.ClientSession
	tool    string // name on the server
	spec    command.Spec
}

func (handler *toolHandler) Spec() command.Spec { return handler.spec }

// Effects: nothing coming from an MCP server, local or remote, can be
// verified (specifications: "always a side effect and an untrusted
// output").
func (handler *toolHandler) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Untrusted, Source: ports.SourceMCP}
}

// Run calls the tool. The context carries the Command's time limit and the
// user's cancellation: the SDK sends notifications/cancelled to the server
// when it ends before the answer.
func (handler *toolHandler) Run(ctx context.Context, arguments json.RawMessage) (command.Output, error) {
	result, err := handler.session.CallTool(ctx, &mcp.CallToolParams{Name: handler.tool, Arguments: arguments})
	if err != nil {
		if ctx.Err() != nil {
			return command.Output{}, fmt.Errorf("mcp: %s: %w", handler.tool, ctx.Err())
		}
		return command.Output{}, fmt.Errorf("mcp: %s: %w", handler.tool, err)
	}
	return output(result)
}

// output turns a tool result into the Command's output: the text contents
// joined, the other contents summarised ("[image]"…), the structured
// content as the data of the view. A result flagged isError fails with the
// server's text.
func output(result *mcp.CallToolResult) (command.Output, error) {
	parts := make([]string, 0, len(result.Content))
	for _, content := range result.Content {
		parts = append(parts, contentText(content))
	}
	text := strings.Join(parts, "\n")
	if result.IsError {
		if text == "" {
			text = "the server reported an error"
		}
		return command.Output{}, errors.New(text)
	}
	out := command.Output{Text: text}
	if result.StructuredContent != nil {
		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			return command.Output{}, fmt.Errorf("mcp: structured content: %w", err)
		}
		out.Data = data
		if out.Text == "" {
			out.Text = string(data)
		}
	}
	return out, nil
}

func contentText(content mcp.Content) string {
	switch typed := content.(type) {
	case *mcp.TextContent:
		return typed.Text
	case *mcp.ImageContent:
		return "[image]"
	case *mcp.AudioContent:
		return "[audio]"
	case *mcp.ResourceLink:
		return "[resource " + typed.URI + "]"
	case *mcp.EmbeddedResource:
		if typed.Resource != nil && typed.Resource.Text != "" {
			return typed.Resource.Text
		}
		return "[resource]"
	default:
		return "[content]"
	}
}
