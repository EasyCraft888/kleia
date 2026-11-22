package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

const rpcVersion = "2.0"

// rpcID is reused because one exchange is in flight at a time.
var rpcID = json.RawMessage("1")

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

type toolCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func encodeRequest(method string, params json.RawMessage) ([]byte, error) {
	if len(bytes.TrimSpace(params)) == 0 {
		params = json.RawMessage(`{}`)
	}
	body, err := json.Marshal(rpcRequest{
		JSONRPC: rpcVersion,
		ID:      rpcID,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, fmt.Errorf("host: %w", err)
	}
	return body, nil
}

func encodeResult(id json.RawMessage, result any) []byte {
	raw, err := json.Marshal(result)
	if err != nil {
		return encodeError(id, -32603, "internal error")
	}
	body, err := json.Marshal(rpcResponse{JSONRPC: rpcVersion, ID: idOrNull(id), Result: raw})
	if err != nil {
		return encodeError(id, -32603, "internal error")
	}
	return body
}

func encodeError(id json.RawMessage, code int, message string) []byte {
	body, err := json.Marshal(rpcResponse{
		JSONRPC: rpcVersion,
		ID:      idOrNull(id),
		Error:   &rpcError{Code: code, Message: message},
	})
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

func requestOf(raw []byte) (rpcRequest, bool) {
	req, err := decodeRequest(raw)
	if err != nil {
		return rpcRequest{}, false
	}
	return req, true
}

func callParams(raw json.RawMessage) (toolCall, bool) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return toolCall{Arguments: json.RawMessage(`{}`)}, true
	}
	var params toolCall
	if err := json.Unmarshal(raw, &params); err != nil {
		return toolCall{}, false
	}
	if len(bytes.TrimSpace(params.Arguments)) == 0 {
		params.Arguments = json.RawMessage(`{}`)
	}
	return params, true
}

func decodeRequest(raw []byte) (rpcRequest, error) {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return rpcRequest{}, fmt.Errorf("host: %w", err)
	}
	if req.JSONRPC != rpcVersion || req.Method == "" {
		return rpcRequest{}, errors.New("host: invalid request")
	}
	return req, nil
}

func decodeResponse(raw []byte) (rpcResponse, error) {
	var resp rpcResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return rpcResponse{}, fmt.Errorf("host: %w", err)
	}
	if resp.JSONRPC != rpcVersion {
		return rpcResponse{}, errors.New("host: response is not json-rpc 2.0")
	}
	if string(bytes.TrimSpace(resp.ID)) != string(rpcID) {
		return rpcResponse{}, errors.New("host: response id mismatch")
	}
	return resp, nil
}

func textContent(result json.RawMessage) (string, error) {
	var body struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(result, &body); err != nil {
		return "", fmt.Errorf("host: tools/call: %w", err)
	}
	for _, item := range body.Content {
		if item.Type == "text" {
			return item.Text, nil
		}
	}
	return "", errors.New("host: tools/call: no text content")
}
