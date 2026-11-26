package qdrant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// providerID is the id of Qdrant in the settings codes
// (settings.provider_key_missing {id: qdrant}).
const providerID = "qdrant"

// maxResponse bounds what is read of a response.
const maxResponse = 32 << 20

// errNotFound is a 404: the collection or the point does not exist. Every
// caller turns it into an empty answer; it never leaves the package.
var errNotFound = errors.New("qdrant: not found")

// envelope is the shape of every Qdrant answer.
type envelope struct {
	Result json.RawMessage `json:"result"`
}

// call sends one request to the collection's endpoint and decodes its
// result into out (nil: the result is ignored).
func (x *Index) call(ctx context.Context, kind, method, path string, in, out any) error {
	return x.send(ctx, kind, method, x.base+path, in, func(body []byte) error {
		var env envelope
		if err := json.Unmarshal(body, &env); err != nil {
			return unreachable(fmt.Errorf("qdrant: response: %w", err))
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(env.Result, out); err != nil {
			return unreachable(fmt.Errorf("qdrant: result: %w", err))
		}
		return nil
	})
}

// send sends one request to url and hands the answer's body to decode.
// kind names the endpoint in the log, never its content. The key is read
// from the keychain at each call and sent in the api-key header only.
func (x *Index) send(ctx context.Context, kind, method, url string, in any, decode func([]byte) error) error {
	body, err := x.do(ctx, method, url, in)
	if err == nil {
		err = decode(body)
	}
	switch {
	case err == nil || errors.Is(err, errNotFound):
	case ctx.Err() != nil:
		// The caller stopped: not a failure of the store.
		return fmt.Errorf("qdrant: %w", ctx.Err())
	case ctx.Value(quiet{}) != nil:
		// A connection test logs its own outcome, once.
	default:
		slog.Warn("qdrant: request failed", "endpoint", kind, "code", codeOf(err))
	}
	return err
}

// quiet marks the context of a connection test: its requests are not
// logged one by one.
type quiet struct{}

func (x *Index) do(ctx context.Context, method, url string, in any) ([]byte, error) {
	key, err := x.key(ctx)
	if err != nil {
		return nil, err
	}
	var body io.Reader = http.NoBody
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, fmt.Errorf("qdrant: request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, unreachable(fmt.Errorf("qdrant: request: %w", err))
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("api-key", key)
	}
	resp, err := x.http.Do(req)
	if err != nil {
		return nil, unreachable(fmt.Errorf("qdrant: %w", err))
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, errcode.Wrap(errcode.KnowledgeStoreUnauthorized,
			fmt.Errorf("qdrant: %s: %w", resp.Status, ports.ErrKnowledgeStoreUnauthorized))
	case resp.StatusCode == http.StatusNotFound:
		return nil, errNotFound
	case resp.StatusCode == http.StatusBadRequest:
		return nil, rejected(fmt.Errorf("qdrant: %s", resp.Status))
	case resp.StatusCode/100 != 2:
		// A redirect lands here too: it is never followed (noRedirect).
		return nil, unreachable(fmt.Errorf("qdrant: %s", resp.Status))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, unreachable(fmt.Errorf("qdrant: response: %w", err))
	}
	return b, nil
}

// noRedirect returns a shallow copy of client that follows no redirect: the
// key never goes to another address than the one the user gave.
func noRedirect(client *http.Client) *http.Client {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// key reads the server's key from the keychain; "" for a server without
// one.
func (x *Index) key(ctx context.Context) (string, error) {
	if x.apiKey == "" {
		return "", nil
	}
	// A key that cannot be read is a failure of the store, with the code
	// of its cause: the settings show it with the store.
	key, err := x.secrets.Get(ctx, x.apiKey)
	switch {
	case errors.Is(err, ports.ErrSecretNotFound):
		return "", errcode.Wrap(errcode.SettingsProviderKeyMissing,
			fmt.Errorf("qdrant: key: %w: %w", ports.ErrKnowledgeStoreKey, err), "id", providerID)
	case err != nil:
		return "", errcode.Wrap(errcode.SettingsKeychainUnavailable, fmt.Errorf("qdrant: key: %w: %w", ports.ErrKnowledgeStoreKey, err))
	case key == "":
		return "", errcode.Wrap(errcode.SettingsProviderKeyMissing, fmt.Errorf("qdrant: empty key: %w", ports.ErrKnowledgeStoreKey), "id", providerID)
	}
	return key, nil
}

// found turns a 404 where none is expected into an unreachable store.
func found(err error) error {
	if errors.Is(err, errNotFound) {
		return unreachable(err)
	}
	return err
}

// rejected is a request the server refused (400): an older Qdrant, or a
// collection of another shape.
func rejected(cause error) error {
	return errcode.Wrap(errcode.KnowledgeStoreRejected, cause)
}

// heal drops the cached model when the server refused a request: the
// collection may have been recreated for another model, by another machine
// writing to it, so the next call reads the meta point again.
func (x *Index) heal(err error) error {
	if c, ok := errcode.As(err); ok && c.Code == errcode.KnowledgeStoreRejected {
		x.mu.Lock()
		x.model = nil
		x.mu.Unlock()
	}
	return err
}

func unreachable(cause error) error {
	return errcode.Wrap(errcode.KnowledgeStoreUnreachable, fmt.Errorf("%w: %w", ports.ErrKnowledgeStoreUnreachable, cause))
}

// codeOf is the code of a failure, for the log.
func codeOf(err error) string {
	if c, ok := errcode.As(err); ok {
		return string(c.Code)
	}
	return string(errcode.Internal)
}
