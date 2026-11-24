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

func (h *toolHandler) Spec() command.Spec { return h.spec }

// Effects: nothing coming from an MCP server, local or remote, can be
// verified (specifications: "always a side effect and an untrusted
// output").
func (h *toolHandler) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Untrusted, Source: ports.SourceMCP}
}

// Run calls the tool. The context carries the Command's time limit and the
// user's cancellation: the SDK sends notifications/cancelled to the server
// when it ends before the answer.
func (h *toolHandler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	res, err := h.session.CallTool(ctx, &mcp.CallToolParams{Name: h.tool, Arguments: args})
	if err != nil {
		if ctx.Err() != nil {
			return command.Output{}, fmt.Errorf("mcp: %s: %w", h.tool, ctx.Err())
		}
		return command.Output{}, fmt.Errorf("mcp: %s: %w", h.tool, err)
	}
	return output(res)
}

// output turns a tool result into the Command's output: the text contents
// joined, the other contents summarised ("[image]"…), the structured
// content as the data of the view. A result flagged isError fails with the
// server's text.
func output(res *mcp.CallToolResult) (command.Output, error) {
	parts := make([]string, 0, len(res.Content))
	for _, c := range res.Content {
		parts = append(parts, contentText(c))
	}
	text := strings.Join(parts, "\n")
	if res.IsError {
		if text == "" {
			text = "the server reported an error"
		}
		return command.Output{}, errors.New(text)
	}
	out := command.Output{Text: text}
	if res.StructuredContent != nil {
		data, err := json.Marshal(res.StructuredContent)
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

func contentText(c mcp.Content) string {
	switch c := c.(type) {
	case *mcp.TextContent:
		return c.Text
	case *mcp.ImageContent:
		return "[image]"
	case *mcp.AudioContent:
		return "[audio]"
	case *mcp.ResourceLink:
		return "[resource " + c.URI + "]"
	case *mcp.EmbeddedResource:
		if c.Resource != nil && c.Resource.Text != "" {
			return c.Resource.Text
		}
		return "[resource]"
	default:
		return "[content]"
	}
}
