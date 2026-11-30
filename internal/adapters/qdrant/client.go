package qdrant

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// providerID is the id of Qdrant in the settings codes
// (settings.provider_key_missing {id: qdrant}).
const providerID = "qdrant"

// maxResponse bounds the size of an answer.
const maxResponse = 32 << 20

// callTimeout bounds one call to the server.
const callTimeout = 30 * time.Second

// apiKeyHeader is the metadata the key is sent in.
const apiKeyHeader = "api-key"

// errNotFound is a NotFound status: the collection does not exist. Every
// caller turns it into an empty answer; it never leaves the package.
var errNotFound = errors.New("qdrant: not found")

// errClosing is a Canceled status while the caller's context is not done:
// the connection was closed under the call, the index replaced by another
// store's. The store is unreachable, but nothing is wrong with it.
var errClosing = errors.New("qdrant: connection closing")

// invoke runs one call to the server and returns its answer. kind names the
// call in the log, never its content.
func invoke[T any](ctx context.Context, index *Index, kind string, rpc func(context.Context) (T, error)) (T, error) {
	out, err := send(ctx, index, rpc)
	switch {
	case err == nil || errors.Is(err, errNotFound):
	case ctx.Err() != nil:
		// The caller stopped: not a failure of the store.
		return out, fmt.Errorf("qdrant: %w", ctx.Err())
	case ctx.Value(quiet{}) != nil:
		// A connection test logs its own outcome, once.
	case errors.Is(err, errClosing):
		slog.Debug("qdrant: request cut by the closing connection", "endpoint", kind)
	default:
		slog.Warn("qdrant: request failed", "endpoint", kind, "code", codeOf(err))
	}
	return out, err
}

// send runs rpc within the call's deadline. The key is read from the
// keychain at each call and sent in the api-key metadata only.
func send[T any](ctx context.Context, index *Index, rpc func(context.Context) (T, error)) (T, error) {
	var zero T
	key, err := index.key(ctx)
	if err != nil {
		return zero, err
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if key != "" {
		callCtx = metadata.AppendToOutgoingContext(callCtx, apiKeyHeader, key)
	}
	out, err := rpc(callCtx)
	if err != nil {
		return zero, fromStatus(err)
	}
	return out, nil
}

// fromStatus turns the status of a failed call into its code. Only the
// status code is kept: the server's message may quote what was sent.
func fromStatus(err error) error {
	code := status.Code(err)
	switch code {
	case codes.Unauthenticated, codes.PermissionDenied:
		return errcode.Wrap(errcode.KnowledgeStoreUnauthorized,
			fmt.Errorf("qdrant: %s: %w", code, ports.ErrKnowledgeStoreUnauthorized))
	case codes.NotFound:
		return errNotFound
	case codes.InvalidArgument, codes.FailedPrecondition:
		return rejected(fmt.Errorf("qdrant: %s", code))
	case codes.Canceled:
		// The caller's cancellation is told apart by invoke, before this
		// error is read: here, the connection closed.
		return unreachable(errClosing)
	default:
		// Unavailable, DeadlineExceeded, and anything else: a server
		// that cannot be used, an answer that cannot be read included.
		return unreachable(fmt.Errorf("qdrant: %s", code))
	}
}

// quiet marks the context of a connection test: its requests are not
// logged one by one.
type quiet struct{}

// key reads the server's key from the keychain; "" for a server without
// one.
func (index *Index) key(ctx context.Context) (string, error) {
	if index.apiKey == "" {
		return "", nil
	}
	// A key that cannot be read is a failure of the store, with the code
	// of its cause: the settings show it with the store.
	key, err := index.secrets.Get(ctx, index.apiKey)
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

// found turns a NotFound where none is expected into an unreachable store.
func found(err error) error {
	if errors.Is(err, errNotFound) {
		return unreachable(err)
	}
	return err
}

// rejected is a request the server refused (InvalidArgument,
// FailedPrecondition): an older Qdrant, or a collection of another shape.
func rejected(cause error) error {
	return errcode.Wrap(errcode.KnowledgeStoreRejected, cause)
}

// heal drops the cached model when the server refused a request: the
// collection may have been recreated for another model, by another machine
// writing to it, so the next call reads the meta point again.
func (index *Index) heal(err error) error {
	if coded, ok := errcode.As(err); ok && coded.Code == errcode.KnowledgeStoreRejected {
		index.mu.Lock()
		index.model = nil
		index.mu.Unlock()
	}
	return err
}

func unreachable(cause error) error {
	return errcode.Wrap(errcode.KnowledgeStoreUnreachable, fmt.Errorf("%w: %w", ports.ErrKnowledgeStoreUnreachable, cause))
}

// codeOf is the code of a failure, for the log.
func codeOf(err error) string {
	if coded, ok := errcode.As(err); ok {
		return string(coded.Code)
	}
	return string(errcode.Internal)
}
