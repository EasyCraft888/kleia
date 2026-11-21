package anthropic_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
)

func TestModelCapabilities(t *testing.T) {
	if c := anthropic.ModelCapabilities("claude-opus-5-5"); !c.Tools || !c.Images || c.ContextWindow != 1_000_000 {
		t.Errorf("opus : %+v", c)
	}
	if c := anthropic.ModelCapabilities("claude-haiku-4-5"); c.ContextWindow != 200_000 {
		t.Errorf("haiku 4.5 : %+v", c)
	}
	a, _ := anthropic.New(secrets{"k": "v"}, anthropic.Config{APIKey: "k"})
	if c := a.Capabilities(); c != anthropic.ModelCapabilities(anthropic.DefaultModel) {
		t.Errorf("adaptateur : %+v", c)
	}
}
