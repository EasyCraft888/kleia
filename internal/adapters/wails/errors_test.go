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
		err        error
		code       errcode.Code
		parameters map[string]string
	}{
		{fmt.Errorf("agent: %w", context.Canceled), errcode.Cancelled, nil},
		{&agent.TurnLimitError{Max: 7}, errcode.AgentTurnLimit, map[string]string{"max": "7"}},
		{fmt.Errorf("x: %w", agent.ErrModel), errcode.ModelFailed, nil},
		{fmt.Errorf("load: %w", ports.ErrConversationNotFound), errcode.ConversationNotFound, nil},
		{fmt.Errorf("delete: %w", ports.ErrMemoryNotFound), errcode.MemoryNotFound, nil},
		{fmt.Errorf("embed: %w", ports.ErrEmbeddingUnauthorized), errcode.KnowledgeEmbedderUnauthorized, nil},
		{fmt.Errorf("embed: %w", ports.ErrEmbeddingMismatch), errcode.KnowledgeEmbedderUnavailable, nil},
		{errcode.New(errcode.SettingsUnsupportedLanguage, "language", "de"), errcode.SettingsUnsupportedLanguage, map[string]string{"language": "de"}},
		{errors.New("texte humain"), errcode.Internal, nil},
	}
	for _, testCase := range cases {
		got := wails.Classify(testCase.err)
		if got.Code != testCase.code || fmt.Sprint(got.Params) != fmt.Sprint(testCase.parameters) {
			t.Errorf("%v: %s %v, want %s %v", testCase.err, got.Code, got.Params, testCase.code, testCase.parameters)
		}
		// What reaches the interface is the code, never the Go text.
		if encoded, _ := json.Marshal(got.Params); got.Error() != string(testCase.code) && len(testCase.parameters) == 0 {
			t.Errorf("%v: text %q leaks (%s)", testCase.err, got.Error(), encoded)
		}
	}
	if wails.Classify(nil) != nil {
		t.Error("nil error classified")
	}
}
