package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		err    error
		code   errcode.Code
		params map[string]string
	}{
		{fmt.Errorf("agent : %w", context.Canceled), errcode.Cancelled, nil},
		{&agent.TurnLimitError{Max: 7}, errcode.AgentTurnLimit, map[string]string{"max": "7"}},
		{fmt.Errorf("x : %w", agent.ErrModel), errcode.ModelFailed, nil},
		{fmt.Errorf("load : %w", ports.ErrConversationNotFound), errcode.ConversationNotFound, nil},
		{fmt.Errorf("delete: %w", ports.ErrMemoryNotFound), errcode.MemoryNotFound, nil},
		{fmt.Errorf("embed: %w", ports.ErrEmbeddingUnauthorized), errcode.KnowledgeEmbedderUnauthorized, nil},
		{fmt.Errorf("embed: %w", ports.ErrEmbeddingMismatch), errcode.KnowledgeEmbedderUnavailable, nil},
		{errcode.New(errcode.SettingsUnsupportedLanguage, "language", "de"), errcode.SettingsUnsupportedLanguage, map[string]string{"language": "de"}},
		{errors.New("texte humain"), errcode.Internal, nil},
	}
	for _, c := range cases {
		got := wails.Classify(c.err)
		if got.Code != c.code || fmt.Sprint(got.Params) != fmt.Sprint(c.params) {
			t.Errorf("%v: %s %v, want %s %v", c.err, got.Code, got.Params, c.code, c.params)
		}
		// What reaches the interface is the code, never the Go text.
		if b, _ := json.Marshal(got.Params); got.Error() != string(c.code) && len(c.params) == 0 {
			t.Errorf("%v: text %q leaks (%s)", c.err, got.Error(), b)
		}
	}
	if wails.Classify(nil) != nil {
		t.Error("nil error classified")
	}
}
