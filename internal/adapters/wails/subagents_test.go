package wails_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// cancels records the cancels it is asked, and accepts the call "d1".
type cancels struct{ asked []string }

func (c *cancels) Cancel(conv ports.ConversationID, callID string) bool {
	c.asked = append(c.asked, string(conv)+"/"+callID)
	return callID == "d1"
}

// The chat service cancels a sub-agent by its delegate call; without the
// sub-agents, it cancels nothing.
func TestCancelSubAgent(t *testing.T) {
	if wails.NewChatService(nil, nil, nil, nil, nil).CancelSubAgent("c", "d1") {
		t.Fatal("cancelled without sub-agents")
	}
	c := &cancels{}
	svc := wails.NewChatService(nil, nil, nil, nil, nil, wails.WithSubAgents(c))
	if !svc.CancelSubAgent("c", "d1") || svc.CancelSubAgent("c", "d2") {
		t.Fatal("cancel")
	}
	if len(c.asked) != 2 || c.asked[0] != "c/d1" || c.asked[1] != "c/d2" {
		t.Fatalf("asked %q", c.asked)
	}
}
