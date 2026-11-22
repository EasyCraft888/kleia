package sdk_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easycraft/kleia/pkg/sdk"
)

func TestServeListsTools(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)
	respond := sdk.Serve([]sdk.Tool{{
		Name:        "echo",
		Description: "Echo text",
		InputSchema: schema,
		Handler: func(context.Context, json.RawMessage) (string, error) {
			return "", nil
		},
	}})

	result := rpcResult(t, respond(context.Background(), rpcRequest(t, "tools/list", map[string]any{})))
	var listed struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(result, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Tools) != 1 {
		t.Fatalf("tools = %d, want 1", len(listed.Tools))
	}
	got := listed.Tools[0]
	if got.Name != "echo" || got.Description != "Echo text" || !bytes.Equal(got.InputSchema, schema) {
		t.Fatalf("tool = %+v", got)
	}
}

func TestServeListUsesEmptySchema(t *testing.T) {
	respond := sdk.Serve([]sdk.Tool{{Name: "bare"}})
	result := rpcResult(t, respond(context.Background(), rpcRequest(t, "tools/list", nil)))
	var listed struct {
		Tools []struct {
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(result, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Tools) != 1 || string(listed.Tools[0].InputSchema) != "{}" {
		t.Fatalf("schema = %s", listed.Tools[0].InputSchema)
	}
}

func TestServeListEmptyIsAnArray(t *testing.T) {
	result := rpcResult(t, sdk.Serve(nil)(context.Background(), rpcRequest(t, "tools/list", nil)))
	var listed struct {
		Tools []any `json:"tools"`
	}
	if err := json.Unmarshal(result, &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Tools == nil {
		t.Fatal("tools is null, want an empty array")
	}
}

func TestServeCallReturnsText(t *testing.T) {
	var gotArgs json.RawMessage
	respond := sdk.Serve([]sdk.Tool{{
		Name: "echo",
		Handler: func(_ context.Context, args json.RawMessage) (string, error) {
			gotArgs = args
			return "pong", nil
		},
	}})
	raw := respond(context.Background(), rpcRequest(t, "tools/call", map[string]any{
		"name":      "echo",
		"arguments": map[string]any{"text": "ping"},
	}))
	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(rpcResult(t, raw), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Content) != 1 || result.Content[0].Type != "text" || result.Content[0].Text != "pong" {
		t.Fatalf("content = %+v", result.Content)
	}
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(gotArgs, &args); err != nil {
		t.Fatal(err)
	}
	if args.Text != "ping" {
		t.Fatalf("arguments text = %q", args.Text)
	}
}

func TestServeCallWithoutArgumentsPassesEmptyObject(t *testing.T) {
	var gotArgs json.RawMessage
	respond := sdk.Serve([]sdk.Tool{{
		Name: "echo",
		Handler: func(_ context.Context, args json.RawMessage) (string, error) {
			gotArgs = args
			return "ok", nil
		},
	}})
	raw := respond(context.Background(), []byte(
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo"}}`,
	))
	_ = rpcResult(t, raw)
	if string(gotArgs) != "{}" {
		t.Fatalf("arguments = %s", gotArgs)
	}
}

func TestServeUnknownToolIsAnError(t *testing.T) {
	respond := sdk.Serve([]sdk.Tool{{
		Name: "echo",
		Handler: func(context.Context, json.RawMessage) (string, error) {
			t.Fatal("handler ran for an unknown tool")
			return "", nil
		},
	}})
	code, msg := rpcFailure(t, respond(context.Background(), rpcRequest(t, "tools/call", map[string]any{
		"name": "missing",
	})))
	if code != -32602 || msg != "unknown tool" {
		t.Fatalf("code = %d, message = %q", code, msg)
	}
}

func TestServeMissingHandlerIsAnError(t *testing.T) {
	respond := sdk.Serve([]sdk.Tool{{Name: "echo"}})
	code, msg := rpcFailure(t, respond(context.Background(), rpcRequest(t, "tools/call", map[string]any{
		"name": "echo",
	})))
	if code != -32603 || msg != "missing handler" {
		t.Fatalf("code = %d, message = %q", code, msg)
	}
}

func TestServeHandlerError(t *testing.T) {
	respond := sdk.Serve([]sdk.Tool{{
		Name: "echo",
		Handler: func(context.Context, json.RawMessage) (string, error) {
			return "", errors.New("nope")
		},
	}})
	code, msg := rpcFailure(t, respond(context.Background(), rpcRequest(t, "tools/call", map[string]any{
		"name": "echo",
	})))
	if code != -32000 || msg != "nope" {
		t.Fatalf("code = %d, message = %q", code, msg)
	}
}

func TestServeInvalidSchemaDoesNotPanic(t *testing.T) {
	respond := sdk.Serve([]sdk.Tool{{
		Name:        "echo",
		InputSchema: json.RawMessage(`{`),
	}})
	code, msg := rpcFailure(t, respond(context.Background(), rpcRequest(t, "tools/list", nil)))
	if code != -32603 || msg != "internal error" {
		t.Fatalf("code = %d, message = %q", code, msg)
	}
}

func TestServeInitialize(t *testing.T) {
	result := rpcResult(t, sdk.Serve(nil)(context.Background(), rpcRequest(t, "initialize", map[string]any{})))
	if string(bytes.TrimSpace(result)) != "{}" {
		t.Fatalf("initialize = %s", result)
	}
}

func TestServeRejectsUnknownMethod(t *testing.T) {
	code, msg := rpcFailure(t, sdk.Serve(nil)(context.Background(), rpcRequest(t, "resources/list", nil)))
	if code != -32601 || msg != "method not found" {
		t.Fatalf("code = %d, message = %q", code, msg)
	}
}

func TestServeRejectsBadRequests(t *testing.T) {
	cases := []struct {
		name string
		body string
		code int
	}{
		{name: "parse", body: `{`, code: -32700},
		{name: "version", body: `{"jsonrpc":"1.0","id":1,"method":"initialize"}`, code: -32600},
		{name: "method", body: `{"jsonrpc":"2.0","id":1}`, code: -32600},
		{name: "params", body: `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":[]}`, code: -32602},
	}
	respond := sdk.Serve(nil)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _ := rpcFailure(t, respond(context.Background(), []byte(tc.body)))
			if code != tc.code {
				t.Fatalf("code = %d, want %d", code, tc.code)
			}
		})
	}
}

func TestServeEchoesID(t *testing.T) {
	raw := sdk.Serve(nil)(context.Background(), []byte(`{"jsonrpc":"2.0","id":"abc","method":"initialize"}`))
	var resp struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.JSONRPC != "2.0" || string(resp.ID) != `"abc"` {
		t.Fatalf("response = %s", raw)
	}
}

func TestServeMissingIDIsNull(t *testing.T) {
	raw := sdk.Serve(nil)(context.Background(), []byte(`{"jsonrpc":"2.0","method":"initialize"}`))
	var resp struct {
		ID json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if string(resp.ID) != "null" {
		t.Fatalf("id = %s", resp.ID)
	}
}

func TestServeCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code, msg := rpcFailure(t, sdk.Serve(nil)(ctx, rpcRequest(t, "tools/list", nil)))
	if code != -32603 || msg != context.Canceled.Error() {
		t.Fatalf("code = %d, message = %q", code, msg)
	}
}

func TestCallerRoundTrip(t *testing.T) {
	fake := &recordingCaller{text: "back"}
	ctx := sdk.WithCaller(context.Background(), fake)
	caller, ok := sdk.CallerFrom(ctx)
	if !ok {
		t.Fatal("caller missing")
	}
	got, err := caller.Call(ctx, "standin.echo", json.RawMessage(`{"text":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got != "back" || fake.name != "standin.echo" {
		t.Fatalf("got %q name %q", got, fake.name)
	}
	if _, ok := sdk.CallerFrom(context.Background()); ok {
		t.Fatal("empty context has a caller")
	}
}

type recordingCaller struct {
	name string
	text string
}

func (c *recordingCaller) Call(_ context.Context, name string, _ json.RawMessage) (string, error) {
	c.name = name
	return c.text, nil
}

func rpcRequest(t *testing.T, method string, params any) []byte {
	t.Helper()
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		body["params"] = params
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func rpcResult(t *testing.T, raw []byte) json.RawMessage {
	t.Helper()
	resp := decodeRPC(t, raw)
	if resp.Error != nil {
		t.Fatalf("error %d %s", resp.Error.Code, resp.Error.Message)
	}
	if resp.JSONRPC != "2.0" || string(resp.ID) != "1" {
		t.Fatalf("envelope = %s", raw)
	}
	return resp.Result
}

func rpcFailure(t *testing.T, raw []byte) (int, string) {
	t.Helper()
	resp := decodeRPC(t, raw)
	if resp.Error == nil {
		t.Fatalf("want error, got %s", raw)
	}
	return resp.Error.Code, resp.Error.Message
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func decodeRPC(t *testing.T, raw []byte) rpcEnvelope {
	t.Helper()
	var resp rpcEnvelope
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return resp
}
