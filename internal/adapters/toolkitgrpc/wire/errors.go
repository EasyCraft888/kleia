// Package wire is what the toolkit gateway's server and the desktop's client
// share (ADR 0084): the proto <-> ports conversions, and how an error
// crosses the wire. A coded error and a port sentinel leave the gateway as a
// gRPC status carrying an ErrorInfo, and come back on the client as the
// same coded error wrapping the same sentinel, so errors.Is callers and
// embedder.Code keep working unchanged.
package wire

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// Domain is the ErrorInfo domain of the toolkit's errors.
const Domain = "kleia.toolkit"

// SentinelKey is the ErrorInfo metadata key naming a port sentinel.
const SentinelKey = "sentinel"

// ErrOutdated is a gateway older than the API revision the client needs
// (E45-6): coded settings.toolkit_outdated {id, required, found}.
var ErrOutdated = errors.New("toolkit: gateway outdated")

// sentinel is a port error that crosses the wire by name, with the gRPC
// code it travels with.
type sentinel struct {
	name string
	err  error
	code codes.Code
}

// sentinels is the fixed registry of the port errors that cross the wire.
// A name is never reused nor renamed: a client decodes it. Each capability
// the gateway serves adds its own (knowledge_store.unreachable…).
var sentinels = []sentinel{
	// An upstream refused the gateway's own credential: PermissionDenied,
	// never Unauthenticated, which is the gateway's key (E45-2).
	{"embedding.unauthorized", ports.ErrEmbeddingUnauthorized, codes.PermissionDenied},
	{"embedding.rate_limited", ports.ErrEmbeddingRateLimited, codes.ResourceExhausted},
	{"embedding.unavailable", ports.ErrEmbeddingUnavailable, codes.Unavailable},
	{"embedding.mismatch", ports.ErrEmbeddingMismatch, codes.Internal},
	{"knowledge.model_mismatch", ports.ErrKnowledgeModelMismatch, codes.FailedPrecondition},
	{"knowledge.unknown_kind", ports.ErrKnowledgeUnknownKind, codes.InvalidArgument},
	{"knowledge_store.unreachable", ports.ErrKnowledgeStoreUnreachable, codes.Unavailable},
	// Qdrant refused the gateway's own credential.
	{"knowledge_store.unauthorized", ports.ErrKnowledgeStoreUnauthorized, codes.PermissionDenied},
	{"toolkit.outdated", ErrOutdated, codes.FailedPrecondition},
	// Uploads and jobs (E45-3). A full queue and a spent budget travel
	// coded settings.provider_busy.
	{"toolkit.queue_full", gateway.ErrQueueFull, codes.ResourceExhausted},
	{"toolkit.upload_budget", gateway.ErrUploadBudget, codes.ResourceExhausted},
	{"toolkit.upload_checksum", gateway.ErrUploadChecksum, codes.InvalidArgument},
	{"toolkit.upload_not_found", gateway.ErrUploadNotFound, codes.NotFound},
	{"toolkit.upload_incomplete", gateway.ErrUploadIncomplete, codes.FailedPrecondition},
	{"toolkit.upload_offset", gateway.ErrUploadOffset, codes.FailedPrecondition},
	{"toolkit.invalid_upload", gateway.ErrInvalidUpload, codes.InvalidArgument},
	{"toolkit.chunk_too_large", gateway.ErrChunkTooLarge, codes.InvalidArgument},
	{"toolkit.job_not_found", gateway.ErrJobNotFound, codes.NotFound},
	{"toolkit.job_exists", gateway.ErrJobExists, codes.AlreadyExists},
	{"toolkit.job_lost", gateway.ErrJobLost, codes.Aborted},
	{"toolkit.invalid_job_id", gateway.ErrInvalidJobID, codes.InvalidArgument},
	{"toolkit.invalid_transition", gateway.ErrInvalidTransition, codes.FailedPrecondition},
	// A document's own failures, kept by a job's record (E45-3).
	{"document.encrypted", ports.ErrDocumentEncrypted, codes.FailedPrecondition},
	{"document.unreadable", ports.ErrDocumentUnreadable, codes.InvalidArgument},
	// A recording's failures, kept by a job's record (E45-4).
	{"transcription.unavailable", ports.ErrTranscriberUnavailable, codes.Unavailable},
	{"transcription.audio_unreadable", ports.ErrAudioUnreadable, codes.InvalidArgument},
	{"transcription.language_unsupported", ports.ErrLanguageUnsupported, codes.InvalidArgument},
	{"transcription.audio_too_long", ports.ErrAudioTooLong, codes.InvalidArgument},
	{"toolkit.upload_purpose", gateway.ErrUploadPurpose, codes.FailedPrecondition},
}

// Registry is the sentinels' registry as the gateway's core asks it
// (gateway.JobErrors): a job's stored failure keeps its sentinel's name.
type Registry struct{}

var _ gateway.JobErrors = Registry{}

// Name is the registry name of the sentinel err wraps; "" for none.
func (Registry) Name(err error) string {
	s, ok := sentinelOf(err)
	if !ok {
		return ""
	}
	return s.name
}

// Sentinel is the sentinel of a registry name.
func (Registry) Sentinel(name string) (error, bool) {
	s, ok := sentinelNamed(name)
	return s.err, ok
}

// unavailable is, per capability, the sentinel a transport failure without
// an ErrorInfo becomes on the client.
var unavailable = map[ports.Capability]error{
	ports.CapabilityEmbedding:     ports.ErrEmbeddingUnavailable,
	ports.CapabilityVectorStore:   ports.ErrKnowledgeStoreUnreachable,
	ports.CapabilityTranscription: ports.ErrTranscriberUnavailable,
}

func sentinelOf(err error) (sentinel, bool) {
	i := slices.IndexFunc(sentinels, func(s sentinel) bool { return errors.Is(err, s.err) })
	if i < 0 {
		return sentinel{}, false
	}
	return sentinels[i], true
}

func sentinelNamed(name string) (sentinel, bool) {
	i := slices.IndexFunc(sentinels, func(s sentinel) bool { return s.name == name })
	if i < 0 {
		return sentinel{}, false
	}
	return sentinels[i], true
}

// ToStatus is err as the gateway answers it. Its message names the code
// and the sentinel only: an upstream's error text never leaves the gateway.
// nil is nil.
func ToStatus(err error) *status.Status {
	if err == nil {
		return nil
	}
	s, known := sentinelOf(err)
	coded, isCoded := errcode.As(err)
	code := codeOf(err, s, known, isCoded)
	info := &errdetails.ErrorInfo{Domain: Domain, Metadata: map[string]string{}}
	if isCoded {
		info.Reason = string(coded.Code)
		for k, v := range coded.Params {
			info.Metadata[k] = v
		}
	}
	if known {
		info.Metadata[SentinelKey] = s.name
	}
	msg := fmt.Sprintf("kleia toolkit: %s", code)
	if info.Reason == "" && !known {
		return status.New(code, msg)
	}
	st, detailErr := status.New(code, fmt.Sprintf("%s: %s%s", msg, info.Reason, sentinelSuffix(s, known))).WithDetails(info)
	if detailErr != nil {
		return status.New(code, msg)
	}
	return st
}

func sentinelSuffix(s sentinel, known bool) string {
	if !known {
		return ""
	}
	return " (" + s.name + ")"
}

func codeOf(err error, s sentinel, known, coded bool) codes.Code {
	switch {
	case errors.Is(err, context.Canceled):
		return codes.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return codes.DeadlineExceeded
	case errors.Is(err, gateway.ErrUnauthenticated):
		return codes.Unauthenticated
	case errors.Is(err, gateway.ErrNotConfigured):
		return codes.Unimplemented
	case known:
		return s.code
	case coded:
		// A request the gateway refuses (a model it does not serve).
		return codes.InvalidArgument
	}
	return codes.Internal
}

// FromStatus is the error the client returns for err, the failure of a call
// for capability c: the coded error and the sentinel the gateway sent,
// rebuilt; the capability's unavailable sentinel for a transport failure
// without ErrorInfo; settings.provider_unsupported for a service the
// gateway does not know; settings.provider_unauthorized {id:
// kleia_toolkit} for the gateway's key refused (Unauthenticated). A
// cancelled call is context.Canceled only when ctx, the caller's, is done:
// grpc-go also reports a connection closed under the call as Canceled,
// which is the capability's unavailable sentinel, not a user's cancel.
// nil is nil.
func FromStatus(ctx context.Context, c ports.Capability, err error) error {
	if err == nil {
		return nil
	}
	if stored := storeStatus(c, err); stored != nil {
		return fmt.Errorf("toolkit: %w", stored)
	}
	st, ok := status.FromError(err)
	if !ok {
		return fmt.Errorf("toolkit: %w", unreachable(c, err))
	}
	switch st.Code() { //nolint:exhaustive // the other codes read their ErrorInfo below
	case codes.Canceled:
		if ctx.Err() != nil {
			return fmt.Errorf("toolkit: %w", context.Canceled)
		}
		return fmt.Errorf("toolkit: %w", unreachable(c, st.Err()))
	case codes.DeadlineExceeded:
		return fmt.Errorf("toolkit: %w", unreachable(c, context.DeadlineExceeded))
	case codes.Unauthenticated:
		// The gateway refused the toolkit's key, missing or wrong (E45-2).
		return fmt.Errorf("toolkit: %w", errcode.Wrap(errcode.SettingsProviderUnauthorized, st.Err(), "id", ports.KleiaToolkit))
	}
	if info := errorInfo(st); info != nil {
		return fmt.Errorf("toolkit: %w", decode(c, info, st.Err()))
	}
	if st.Code() == codes.Unimplemented {
		return fmt.Errorf("toolkit: %w", errcode.Wrap(errcode.SettingsProviderUnsupported, st.Err(),
			"id", ports.KleiaToolkit, "capability", string(c)))
	}
	return fmt.Errorf("toolkit: %w", unreachable(c, st.Err()))
}

// unreachable is cause wrapped in c's unavailable sentinel, or
// settings.provider_unreachable {id: kleia_toolkit} for a call that serves
// no capability (Toolkit.Info).
func unreachable(c ports.Capability, cause error) error {
	if s, ok := unavailable[c]; ok {
		return fmt.Errorf("%w: %w", s, cause)
	}
	return errcode.Wrap(errcode.SettingsProviderUnreachable, cause, "id", ports.KleiaToolkit)
}

// UnknownMethod tells whether err is a gateway's Unimplemented without an
// ErrorInfo: a service or method it does not know, as an older gateway
// answers, never a capability it does not configure (which carries
// settings.provider_unsupported).
func UnknownMethod(err error) bool {
	st, ok := status.FromError(err)
	return ok && st.Code() == codes.Unimplemented && errorInfo(st) == nil
}

func errorInfo(st *status.Status) *errdetails.ErrorInfo {
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetDomain() == Domain {
			return info
		}
	}
	return nil
}

// decode rebuilds the error an ErrorInfo describes.
func decode(c ports.Capability, info *errdetails.ErrorInfo, statusErr error) error {
	s, known := sentinelNamed(info.GetMetadata()[SentinelKey])
	if info.GetReason() == "" {
		if known {
			return s.err
		}
		return unreachable(c, statusErr)
	}
	cause := statusErr
	if known {
		cause = s.err
	}
	keys := make([]string, 0, len(info.GetMetadata()))
	for k := range info.GetMetadata() {
		if k != SentinelKey {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	params := make([]string, 0, 2*len(keys))
	for _, k := range keys {
		params = append(params, k, info.GetMetadata()[k])
	}
	return errcode.Wrap(errcode.Code(info.GetReason()), cause, params...)
}
