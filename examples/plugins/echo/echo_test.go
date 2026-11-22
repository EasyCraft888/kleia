package echo_test

import (
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/easycraft/kleia/examples/plugins/echo"
	"github.com/easycraft/kleia/pkg/sdk"
)

func TestHandleReturnsStandinText(t *testing.T) {
	fake := &standin{text: "from the stand-in"}
	ctx := sdk.WithCaller(context.Background(), fake)
	respond := sdk.Serve([]sdk.Tool{{
		Name:        "echo",
		Description: "Returns the text the stand-in module returned.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
		Handler:     echo.Handle,
	}})

	raw := respond(ctx, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"text":"ping"}}}`))
	var resp struct {
		Result struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error != nil {
		t.Fatal(resp.Error.Message)
	}
	if len(resp.Result.Content) != 1 || resp.Result.Content[0].Text != fake.text {
		t.Fatalf("content = %+v, want the stand-in text", resp.Result.Content)
	}
	if fake.name != "standin.echo" {
		t.Fatalf("module call = %q", fake.name)
	}
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(fake.args, &args); err != nil {
		t.Fatal(err)
	}
	if args.Text != "ping" {
		t.Fatalf("module arguments text = %q", args.Text)
	}
}

func TestHandleRejectsArguments(t *testing.T) {
	_, err := echo.Handle(context.Background(), json.RawMessage(`[`))
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestHandleReturnsModuleError(t *testing.T) {
	ctx := sdk.WithCaller(context.Background(), &standin{err: errors.New("down")})
	_, err := echo.Handle(ctx, json.RawMessage(`{"text":"ping"}`))
	if err == nil || !strings.Contains(err.Error(), "down") {
		t.Fatalf("err = %v", err)
	}
}

func TestExampleDoesNotImportTheHostRuntime(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range file.Imports {
			imported, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case imported == "github.com/tetratelabs/wazero" || strings.HasPrefix(imported, "github.com/tetratelabs/wazero/"):
				t.Errorf("%s imports %s", name, imported)
			case imported == "github.com/easycraft/kleia/internal" || strings.HasPrefix(imported, "github.com/easycraft/kleia/internal/"):
				t.Errorf("%s imports %s", name, imported)
			}
		}
	}
}

type standin struct {
	name string
	args json.RawMessage
	text string
	err  error
}

func (s *standin) Call(_ context.Context, name string, args json.RawMessage) (string, error) {
	s.name = name
	s.args = append(json.RawMessage(nil), args...)
	return s.text, s.err
}
