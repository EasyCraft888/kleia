package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
)

const rpcVersion = "2.0"

const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
	codeApplication    = -32000
	msgParse           = "parse error"
	msgInvalidRequest  = "invalid request"
	msgMethodNotFound  = "method not found"
	msgInvalidParams   = "invalid params"
	msgInternal        = "internal error"
	msgUnknownTool     = "unknown tool"
	msgMissingHandler  = "missing handler"
)

// Tool is one plugin tool. InputSchema is a JSON Schema object; whether it
// stays inside the ADR 0009 subset is the caller's problem.
type Tool struct {
	// Name is the tool name published by tools/list and selected by tools/call.
	Name string
	// Description is the text published by tools/list.
	Description string
	// InputSchema is the JSON Schema object for the tool arguments.
	InputSchema json.RawMessage
	// Handler runs the tool. args is the arguments object from tools/call.
	Handler func(ctx context.Context, args json.RawMessage) (string, error)
}

// Responder answers one JSON-RPC 2.0 request from the host.
type Responder func(ctx context.Context, request []byte) []byte

// Serve returns the dispatcher for tools.
// It answers initialize, tools/list and tools/call. An unknown tool name is
// a JSON-RPC error and does not panic.
func Serve(tools []Tool) Responder {
	return func(ctx context.Context, request []byte) []byte {
		return dispatch(ctx, tools, request)
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type listedTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type toolList struct {
	Tools []listedTool `json:"tools"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type toolContent struct {
	Content []textContent `json:"content"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func dispatch(ctx context.Context, tools []Tool, request []byte) []byte {
	req, err := decodeRequest(request)
	if errors.Is(err, errParse) {
		return encodeError(nil, codeParse, msgParse)
	}
	if err != nil {
		return encodeError(req.ID, codeInvalidRequest, msgInvalidRequest)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return encodeError(req.ID, codeInternal, ctxErr.Error())
	}
	switch req.Method {
	case "initialize":
		return encodeResult(req.ID, struct{}{})
	case "tools/list":
		return encodeResult(req.ID, toolList{Tools: listTools(tools)})
	case "tools/call":
		return callTool(ctx, tools, req)
	default:
		return encodeError(req.ID, codeMethodNotFound, msgMethodNotFound)
	}
}

var errParse = errors.New(msgParse)

func decodeRequest(request []byte) (rpcRequest, error) {
	var req rpcRequest
	if err := json.Unmarshal(request, &req); err != nil {
		return rpcRequest{}, errParse
	}
	if req.JSONRPC != rpcVersion || req.Method == "" {
		return req, errors.New(msgInvalidRequest)
	}
	return req, nil
}

func listTools(tools []Tool) []listedTool {
	out := make([]listedTool, 0, len(tools))
	for _, tool := range tools {
		schema := tool.InputSchema
		if len(bytes.TrimSpace(schema)) == 0 {
			schema = json.RawMessage(`{}`)
		}
		out = append(out, listedTool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: schema,
		})
	}
	return out
}

func callTool(ctx context.Context, tools []Tool, req rpcRequest) []byte {
	params, ok := callParams(req.Params)
	if !ok {
		return encodeError(req.ID, codeInvalidParams, msgInvalidParams)
	}
	tool, found := findTool(tools, params.Name)
	if !found {
		return encodeError(req.ID, codeInvalidParams, msgUnknownTool)
	}
	if tool.Handler == nil {
		return encodeError(req.ID, codeInternal, msgMissingHandler)
	}
	text, err := tool.Handler(ctx, params.Arguments)
	if err != nil {
		return encodeError(req.ID, codeApplication, err.Error())
	}
	return encodeResult(req.ID, toolContent{
		Content: []textContent{{Type: "text", Text: text}},
	})
}

func callParams(raw json.RawMessage) (toolCallParams, bool) {
	var params toolCallParams
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		params.Arguments = json.RawMessage(`{}`)
		return params, true
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return toolCallParams{}, false
	}
	params.Arguments = objectOrEmpty(params.Arguments)
	return params, true
}

func objectOrEmpty(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage(`{}`)
	}
	return raw
}

func findTool(tools []Tool, name string) (Tool, bool) {
	for _, tool := range tools {
		if tool.Name == name {
			return tool, true
		}
	}
	return Tool{}, false
}

func encodeResult(id json.RawMessage, result any) []byte {
	raw, err := json.Marshal(result)
	if err != nil {
		return encodeError(id, codeInternal, msgInternal)
	}
	return marshalResponse(rpcResponse{JSONRPC: rpcVersion, ID: idOrNull(id), Result: raw})
}

func encodeError(id json.RawMessage, code int, message string) []byte {
	return marshalResponse(rpcResponse{
		JSONRPC: rpcVersion,
		ID:      idOrNull(id),
		Error:   &rpcError{Code: code, Message: message},
	})
}

func marshalResponse(resp rpcResponse) []byte {
	body, err := json.Marshal(resp)
	if err != nil {
		return []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"internal error"}}`)
	}
	return body
}

func idOrNull(id json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(id)) == 0 {
		return json.RawMessage("null")
	}
	return id
}
