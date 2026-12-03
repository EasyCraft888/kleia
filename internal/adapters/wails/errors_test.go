package wails_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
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

// A model failure without a named cause is logged on the Go side; one whose
// cause is named reaches the interface with its params, and is not logged
// (F1-2).
func TestClassifyLogsOnlyUnnamedModelFailures(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	modelFailure := func(sentinel error) error {
		cause := errors.New("HTTP 503 upstream")
		if sentinel != nil {
			cause = fmt.Errorf("%w: %w", sentinel, errors.New("HTTP 401"))
		}
		failed, _ := agent.New(llmtest.New(llmtest.Fail(&ports.ModelError{Provider: "openrouter", Err: cause}, false)), nil, agent.Config{})
		return failed.Send(context.Background(), &ports.Conversation{}, "?")
	}

	named := wails.Classify(modelFailure(ports.ErrModelUnauthorized))
	if named.Code != errcode.ModelUnauthorized || named.Params["provider"] != "openrouter" {
		t.Errorf("refused key: %s %v", named.Code, named.Params)
	}
	if logs.Len() != 0 {
		t.Errorf("a named cause is logged: %s", logs.String())
	}
	if unnamed := wails.Classify(modelFailure(nil)); unnamed.Code != errcode.ModelFailed || len(unnamed.Params) != 0 {
		t.Errorf("unnamed failure: %s %v", unnamed.Code, unnamed.Params)
	}
	if !strings.Contains(logs.String(), "model error") || !strings.Contains(logs.String(), "HTTP 503 upstream") {
		t.Errorf("the unnamed failure is not logged: %q", logs.String())
	}
}
