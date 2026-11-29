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
func (g *Gateway) BeginUpload(ctx context.Context, size int64, sum []byte) (string, error) {
	return g.BeginUploadFor(ctx, PurposeDocument, size, sum)
}

// BeginUploadFor opens an upload of size bytes whose SHA-256 is sum, for
// the caller and purpose, and returns its id. A purpose whose capability
// the gateway does not serve is ErrNotConfigured; a document over
// Limits.DocumentBytes is document_analysis.too_large, a recording over
// Limits.AudioBytes transcription.file_too_large {limit (MiB), source:
// provider}; an upload the disk budget cannot hold is ErrUploadBudget,
// coded settings.provider_busy. The budget check and the file's
// preallocation hold one lock: two Begins never both fit in the same room.
func (g *Gateway) BeginUploadFor(ctx context.Context, purpose UploadPurpose, size int64, sum []byte) (string, error) {
	j, err := g.jobsFor()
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
	if err := j.fits(purpose, size); err != nil {
		return "", err
	}
	j.upMu.Lock()
	defer j.upMu.Unlock()
	usage, err := j.files.Usage()
	if err != nil {
		return "", fmt.Errorf("gateway: upload usage: %w", err)
	}
	if usage+size > j.limits.BudgetBytes {
		j.log.Warn("toolkit upload: budget spent", "identity", string(owner), "size", size, "usage", usage)
		return "", fmt.Errorf("gateway: %d bytes over %d used: %w", size, usage, busy(ErrUploadBudget))
	}
	id := j.newID()
	if err := j.files.Create(id, size); err != nil {
		return "", fmt.Errorf("gateway: create the upload: %w", err)
	}
	u := Upload{ID: id, Owner: owner, Purpose: purpose, Size: size, SHA256: bytes.Clone(sum), State: UploadReceiving}
	if err := j.uploads.Begin(ctx, u, uploadTTL); err != nil {
		_ = j.files.Remove(id)
		return "", fmt.Errorf("gateway: record the upload: %w", err)
	}
	j.log.Info("toolkit upload: begun", "upload", id, "identity", string(owner), "purpose", string(purpose), "size", size)
	return id, nil
}

// AppendUpload writes chunk at offset into the caller's upload id and
// returns the upload as it stands. An offset below the confirmed one
// rewrites nothing; one above it is ErrUploadOffset; a chunk over
// Limits.ChunkBytes or past the size is ErrChunkTooLarge. The Append that
// completes the size checks the SHA-256: a mismatch removes the upload
// (ErrUploadChecksum).
func (g *Gateway) AppendUpload(ctx context.Context, id string, offset int64, chunk []byte) (Upload, error) {
	j, err := g.jobsFor()
	if err != nil {
		return Upload{}, err
	}
	if int64(len(chunk)) > j.limits.ChunkBytes {
		return Upload{}, fmt.Errorf("gateway: %d bytes: %w", len(chunk), ErrChunkTooLarge)
	}
	j.upMu.Lock()
	defer j.upMu.Unlock()
	u, err := j.upload(ctx, id)
	if err != nil {
		return Upload{}, err
	}
	switch {
	case u.State == UploadVerified, offset < u.Offset:
		return u, nil
	case offset > u.Offset:
		return u, fmt.Errorf("gateway: offset %d, confirmed %d: %w", offset, u.Offset, ErrUploadOffset)
	case offset+int64(len(chunk)) > u.Size:
		return u, fmt.Errorf("gateway: past the size %d: %w", u.Size, ErrChunkTooLarge)
	}
	if err := j.files.WriteAt(id, offset, chunk); err != nil {
		return u, fmt.Errorf("gateway: write the chunk: %w", err)
	}
	end := offset + int64(len(chunk))
	if err := j.uploads.Confirm(ctx, id, end, uploadTTL); err != nil {
		return u, fmt.Errorf("gateway: confirm the chunk: %w", err)
	}
	u.Offset = end
	if end < u.Size {
		return u, nil
	}
	return j.verify(ctx, u)
}

// fits checks an upload's purpose and its size against the purpose's
// limit.
func (j *jobs) fits(purpose UploadPurpose, size int64) error {
	switch purpose {
	case PurposeDocument:
		if j.queues[upstreamDocling] == nil && j.queues[upstreamPandoc] == nil {
			return notConfigured(ports.CapabilityDocumentAnalysis)
		}
		if size > j.limits.DocumentBytes {
			return fmt.Errorf("gateway: %d bytes: %w", size, tooLarge(j.limits.DocumentBytes))
		}
	case PurposeAudio:
		if j.queues[upstreamSpeaches] == nil {
			return notConfigured(ports.CapabilityTranscription)
		}
		if size > j.limits.AudioBytes {
			return fmt.Errorf("gateway: %d bytes: %w", size, errcode.Wrap(errcode.TranscriptionFileTooLarge, errAudioTooLarge,
				"limit", strconv.FormatInt((j.limits.AudioBytes+mib-1)/mib, 10), "source", "provider"))
		}
	default:
		return fmt.Errorf("gateway: purpose %q: %w", purpose, ErrInvalidUpload)
	}
	return nil
}

// verify checks a complete upload's SHA-256.
func (j *jobs) verify(ctx context.Context, u Upload) (Upload, error) {
	data, err := j.files.Read(u.ID)
	if err != nil {
		return u, fmt.Errorf("gateway: read the upload: %w", err)
	}
	if sum := sha256.Sum256(data); !bytes.Equal(sum[:], u.SHA256) {
		j.dropUpload(ctx, u.ID)
		j.log.Warn("toolkit upload: checksum mismatch", "upload", u.ID, "identity", string(u.Owner), "size", u.Size)
		return Upload{}, fmt.Errorf("gateway: upload %s: %w", u.ID, ErrUploadChecksum)
	}
	if err := j.uploads.MarkVerified(ctx, u.ID); err != nil {
		return u, fmt.Errorf("gateway: verify the upload: %w", err)
	}
	u.State = UploadVerified
	j.log.Info("toolkit upload: complete", "upload", u.ID, "identity", string(u.Owner), "size", u.Size)
	return u, nil
}

// UploadStatus returns the caller's upload id as it stands.
func (g *Gateway) UploadStatus(ctx context.Context, id string) (Upload, error) {
	j, err := g.jobsFor()
	if err != nil {
		return Upload{}, err
	}
	return j.upload(ctx, id)
}

// upload is the caller's session id: another identity's is
// ErrUploadNotFound.
func (j *jobs) upload(ctx context.Context, id string) (Upload, error) {
	owner, err := ownerOf(ctx)
	if err != nil {
		return Upload{}, err
	}
	u, err := j.uploads.Get(ctx, id)
	if err != nil {
		return Upload{}, fmt.Errorf("gateway: upload: %w", err)
	}
	if u.Owner != owner {
		return Upload{}, fmt.Errorf("gateway: upload %s: %w", id, ErrUploadNotFound)
	}
	return u, nil
}

// AbortUpload deletes the caller's upload id, given up before its job was
// submitted: its file and its session, at once, out of the disk budget. An
// upload a queued or running job reads is kept (a Submit whose answer the
// client never got).
func (g *Gateway) AbortUpload(ctx context.Context, id string) error {
	j, err := g.jobsFor()
	if err != nil {
		return err
	}
	j.upMu.Lock()
	defer j.upMu.Unlock()
	u, err := j.upload(ctx, id)
	if err != nil {
		return err
	}
	unfinished, err := j.store.Unfinished(ctx)
	if err != nil {
		return fmt.Errorf("gateway: abort: %w", err)
	}
	for _, job := range unfinished {
		if job.UploadID == id {
			return nil
		}
	}
	j.dropUpload(ctx, id)
	j.log.Info("toolkit upload: aborted", "upload", id, "identity", string(u.Owner), "size", u.Size)
	return nil
}
