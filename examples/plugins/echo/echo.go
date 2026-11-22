// Package echo is the sample plugin: one tool handler and one module call.
// It is not installed with the application.
package echo

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/pkg/sdk/modules"
)

// Handle returns the text the stand-in module returned for the text argument.
func Handle(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("echo: arguments: %w", err)
	}
	text, err := modules.Echo(ctx, in.Text)
	if err != nil {
		return "", fmt.Errorf("echo: %w", err)
	}
	return text, nil
}
