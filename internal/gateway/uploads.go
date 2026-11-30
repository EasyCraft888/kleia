package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ErrInvalidUpload is a Begin with no size, a SHA-256 that is not 32
// bytes, or no purpose.
var ErrInvalidUpload = errors.New("gateway: invalid upload")

// BeginUpload is BeginUploadFor a document.
func (gateway *Gateway) BeginUpload(ctx context.Context, size int64, sum []byte) (string, error) {
	return gateway.BeginUploadFor(ctx, PurposeDocument, size, sum)
}

// BeginUploadFor opens an upload of size bytes whose SHA-256 is sum, for
// the caller and purpose, and returns its id. A purpose whose capability
// the gateway does not serve is ErrNotConfigured; a document over
// Limits.DocumentBytes is document_analysis.too_large, a recording over
// Limits.AudioBytes transcription.file_too_large {limit (MiB), source:
// provider}; an upload the disk budget cannot hold is ErrUploadBudget,
// coded settings.provider_busy. The budget check and the file's
// preallocation hold one lock: two Begins never both fit in the same room.
func (gateway *Gateway) BeginUploadFor(ctx context.Context, purpose UploadPurpose, size int64, sum []byte) (string, error) {
	engine, err := gateway.jobsFor()
	if err != nil {
		return "", err
	}
	owner, err := ownerOf(ctx)
	if err != nil {
		return "", err
	}
	if size <= 0 || len(sum) != sha256.Size {
		return "", fmt.Errorf("gateway: %d bytes, a %d-byte digest: %w", size, len(sum), ErrInvalidUpload)
	}
	if err := engine.fits(purpose, size); err != nil {
		return "", err
	}
	engine.uploadMu.Lock()
	defer engine.uploadMu.Unlock()
	usage, err := engine.files.Usage()
	if err != nil {
		return "", fmt.Errorf("gateway: upload usage: %w", err)
	}
	if usage+size > engine.limits.BudgetBytes {
		engine.log.Warn("toolkit upload: budget spent", "identity", string(owner), "size", size, "usage", usage)
		return "", fmt.Errorf("gateway: %d bytes over %d used: %w", size, usage, busy(ErrUploadBudget))
	}
	id := engine.newID()
	if err := engine.files.Create(id, size); err != nil {
		return "", fmt.Errorf("gateway: create the upload: %w", err)
	}
	upload := Upload{ID: id, Owner: owner, Purpose: purpose, Size: size, SHA256: bytes.Clone(sum), State: UploadReceiving}
	if err := engine.uploads.Begin(ctx, upload, uploadTTL); err != nil {
		_ = engine.files.Remove(id)
		return "", fmt.Errorf("gateway: record the upload: %w", err)
	}
	engine.log.Info("toolkit upload: begun", "upload", id, "identity", string(owner), "purpose", string(purpose), "size", size)
	return id, nil
}

// AppendUpload writes chunk at offset into the caller's upload id and
// returns the upload as it stands. An offset below the confirmed one
// rewrites nothing; one above it is ErrUploadOffset; a chunk over
// Limits.ChunkBytes or past the size is ErrChunkTooLarge. The Append that
// completes the size checks the SHA-256: a mismatch removes the upload
// (ErrUploadChecksum).
func (gateway *Gateway) AppendUpload(ctx context.Context, id string, offset int64, chunk []byte) (Upload, error) {
	engine, err := gateway.jobsFor()
	if err != nil {
		return Upload{}, err
	}
	if int64(len(chunk)) > engine.limits.ChunkBytes {
		return Upload{}, fmt.Errorf("gateway: %d bytes: %w", len(chunk), ErrChunkTooLarge)
	}
	engine.uploadMu.Lock()
	defer engine.uploadMu.Unlock()
	upload, err := engine.upload(ctx, id)
	if err != nil {
		return Upload{}, err
	}
	switch {
	case upload.State == UploadVerified, offset < upload.Offset:
		return upload, nil
	case offset > upload.Offset:
		return upload, fmt.Errorf("gateway: offset %d, confirmed %d: %w", offset, upload.Offset, ErrUploadOffset)
	case offset+int64(len(chunk)) > upload.Size:
		return upload, fmt.Errorf("gateway: past the size %d: %w", upload.Size, ErrChunkTooLarge)
	}
	if err := engine.files.WriteAt(id, offset, chunk); err != nil {
		return upload, fmt.Errorf("gateway: write the chunk: %w", err)
	}
	end := offset + int64(len(chunk))
	if err := engine.uploads.Confirm(ctx, id, end, uploadTTL); err != nil {
		return upload, fmt.Errorf("gateway: confirm the chunk: %w", err)
	}
	upload.Offset = end
	if end < upload.Size {
		return upload, nil
	}
	return engine.verify(ctx, upload)
}

// fits checks an upload's purpose and its size against the purpose's
// limit.
func (engine *jobEngine) fits(purpose UploadPurpose, size int64) error {
	switch purpose {
	case PurposeDocument:
		if engine.queues[upstreamDocling] == nil && engine.queues[upstreamPandoc] == nil {
			return notConfigured(ports.CapabilityDocumentAnalysis)
		}
		if size > engine.limits.DocumentBytes {
			return fmt.Errorf("gateway: %d bytes: %w", size, tooLarge(engine.limits.DocumentBytes))
		}
	case PurposeAudio:
		if engine.queues[upstreamSpeaches] == nil {
			return notConfigured(ports.CapabilityTranscription)
		}
		if size > engine.limits.AudioBytes {
			return fmt.Errorf("gateway: %d bytes: %w", size, errcode.Wrap(errcode.TranscriptionFileTooLarge, errAudioTooLarge,
				"limit", strconv.FormatInt((engine.limits.AudioBytes+mebibyte-1)/mebibyte, 10), "source", "provider"))
		}
	default:
		return fmt.Errorf("gateway: purpose %q: %w", purpose, ErrInvalidUpload)
	}
	return nil
}

// verify checks a complete upload's SHA-256.
func (engine *jobEngine) verify(ctx context.Context, upload Upload) (Upload, error) {
	data, err := engine.files.Read(upload.ID)
	if err != nil {
		return upload, fmt.Errorf("gateway: read the upload: %w", err)
	}
	if sum := sha256.Sum256(data); !bytes.Equal(sum[:], upload.SHA256) {
		engine.dropUpload(ctx, upload.ID)
		engine.log.Warn("toolkit upload: checksum mismatch", "upload", upload.ID, "identity", string(upload.Owner), "size", upload.Size)
		return Upload{}, fmt.Errorf("gateway: upload %s: %w", upload.ID, ErrUploadChecksum)
	}
	if err := engine.uploads.MarkVerified(ctx, upload.ID); err != nil {
		return upload, fmt.Errorf("gateway: verify the upload: %w", err)
	}
	upload.State = UploadVerified
	engine.log.Info("toolkit upload: complete", "upload", upload.ID, "identity", string(upload.Owner), "size", upload.Size)
	return upload, nil
}

// UploadStatus returns the caller's upload id as it stands.
func (gateway *Gateway) UploadStatus(ctx context.Context, id string) (Upload, error) {
	engine, err := gateway.jobsFor()
	if err != nil {
		return Upload{}, err
	}
	return engine.upload(ctx, id)
}

// upload is the caller's session id: another identity's is
// ErrUploadNotFound.
func (engine *jobEngine) upload(ctx context.Context, id string) (Upload, error) {
	owner, err := ownerOf(ctx)
	if err != nil {
		return Upload{}, err
	}
	upload, err := engine.uploads.Get(ctx, id)
	if err != nil {
		return Upload{}, fmt.Errorf("gateway: upload: %w", err)
	}
	if upload.Owner != owner {
		return Upload{}, fmt.Errorf("gateway: upload %s: %w", id, ErrUploadNotFound)
	}
	return upload, nil
}

// AbortUpload deletes the caller's upload id, given up before its job was
// submitted: its file and its session, at once, out of the disk budget. An
// upload a queued or running job reads is kept (a Submit whose answer the
// client never got).
func (gateway *Gateway) AbortUpload(ctx context.Context, id string) error {
	engine, err := gateway.jobsFor()
	if err != nil {
		return err
	}
	engine.uploadMu.Lock()
	defer engine.uploadMu.Unlock()
	upload, err := engine.upload(ctx, id)
	if err != nil {
		return err
	}
	unfinished, err := engine.store.Unfinished(ctx)
	if err != nil {
		return fmt.Errorf("gateway: abort: %w", err)
	}
	for _, job := range unfinished {
		if job.UploadID == id {
			return nil
		}
	}
	engine.dropUpload(ctx, id)
	engine.log.Info("toolkit upload: aborted", "upload", id, "identity", string(upload.Owner), "size", upload.Size)
	return nil
}
