package gateway

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// ParseJobID checks that id is a canonical UUID (8-4-4-4-12 hexadecimal
// digits) and returns it in lower case; anything else is ErrInvalidJobID.
func ParseJobID(id string) (string, error) {
	if len(id) != 36 {
		return "", fmt.Errorf("gateway: job id of %d characters: %w", len(id), ErrInvalidJobID)
	}
	for i, character := range id {
		switch i {
		case 8, 13, 18, 23:
			if character != '-' {
				return "", fmt.Errorf("gateway: job id: %w", ErrInvalidJobID)
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", character) {
				return "", fmt.Errorf("gateway: job id: %w", ErrInvalidJobID)
			}
		}
	}
	return strings.ToLower(id), nil
}

// newUUID is a random (version 4) UUID.
func newUUID() string {
	var random [16]byte
	_, _ = rand.Read(random[:]) // crypto/rand.Read never fails
	random[6] = random[6]&0x0f | 0x40
	random[8] = random[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", random[0:4], random[4:6], random[6:8], random[8:10], random[10:])
}

// SubmitDocument queues the conversion job jobID of the caller's complete
// upload uploadID, begun for PurposeDocument: an EPUB book
// (ports.EPUBMediaType) on the Books upstream, any other document on
// Documents. Submitting a known job id over the same upload returns the
// job as it stands, or queues it again when it is lost; over another
// upload it is ErrJobExists. A full queue is ErrQueueFull, coded
// settings.provider_busy, and deletes the upload.
func (gateway *Gateway) SubmitDocument(ctx context.Context, jobID, uploadID, mediaType string) (Job, error) {
	upstream := upstreamDocling
	if base, _, _ := strings.Cut(mediaType, ";"); strings.EqualFold(strings.TrimSpace(base), ports.EPUBMediaType) {
		upstream = upstreamPandoc
	}
	return gateway.submit(ctx, PurposeDocument, Job{ID: jobID, Upstream: upstream, UploadID: uploadID, MediaType: mediaType})
}

// submit queues the caller's job fresh (its id, upstream, upload and
// request) over a complete upload of purpose, the rules every capability
// shares: a known job id over the same upload is returned as it stands,
// or queued again when it is lost, and over another upload is
// ErrJobExists; an upload of another purpose is ErrUploadPurpose; a full
// queue is ErrQueueFull and deletes the upload, which the client does not
// send again.
func (gateway *Gateway) submit(ctx context.Context, purpose UploadPurpose, fresh Job) (Job, error) {
	engine, err := gateway.jobsFor()
	if err != nil {
		return Job{}, err
	}
	owner, err := ownerOf(ctx)
	if err != nil {
		return Job{}, err
	}
	jobID, err := ParseJobID(fresh.ID)
	if err != nil {
		return Job{}, err
	}
	engine.submitMu.Lock()
	defer engine.submitMu.Unlock()
	job, err := engine.store.Get(ctx, owner, jobID)
	switch {
	case err == nil:
		if job.UploadID != fresh.UploadID {
			return Job{}, fmt.Errorf("gateway: job %s: %w", jobID, ErrJobExists)
		}
		if job.State != JobLost {
			return job, nil
		}
	case errors.Is(err, ErrJobNotFound):
		job = fresh
		job.ID, job.Owner = jobID, owner
	default:
		return Job{}, fmt.Errorf("gateway: read the job: %w", err)
	}
	queue, ok := engine.queues[job.Upstream]
	if !ok {
		return Job{}, notConfigured(capabilityOf(purpose))
	}
	upload, err := engine.upload(ctx, job.UploadID)
	if err != nil {
		return Job{}, err
	}
	if upload.Purpose != purpose && (upload.Purpose != "" || purpose != PurposeDocument) {
		return Job{}, fmt.Errorf("gateway: upload %s: %w", job.UploadID, ErrUploadPurpose)
	}
	if upload.State != UploadVerified {
		return Job{}, fmt.Errorf("gateway: upload %s: %w", job.UploadID, ErrUploadIncomplete)
	}
	queued, err := engine.enqueue(ctx, queue, job)
	if errors.Is(err, ErrQueueFull) {
		// The client does not retry a busy toolkit: its upload goes now,
		// out of the disk budget.
		engine.dropUpload(ctx, job.UploadID)
	}
	return queued, err
}

// capabilityOf is the capability an upload's purpose feeds.
func capabilityOf(purpose UploadPurpose) ports.Capability {
	if purpose == PurposeAudio {
		return ports.CapabilityTranscription
	}
	return ports.CapabilityDocumentAnalysis
}

// enqueue records job queued, new or lost, and appends it to queue; a full queue
// is ErrQueueFull and records nothing.
func (engine *jobEngine) enqueue(ctx context.Context, queue *queue, job Job) (Job, error) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	if queue.full() {
		engine.log.Warn("toolkit job: queue full", "job", job.ID, "identity", string(job.Owner), "upstream", queue.name)
		return Job{}, fmt.Errorf("gateway: %s queue: %w", queue.name, busy(ErrQueueFull))
	}
	key := jobKey{job.Owner, job.ID}
	now := engine.now()
	if job.State == JobLost {
		var err error
		job, err = engine.change(ctx, key, JobQueued, func(updated *Job) {
			updated.QueuedAt, updated.StartedAt, updated.FinishedAt = now, time.Time{}, time.Time{}
		})
		if err != nil {
			return Job{}, err
		}
	} else {
		job.State, job.QueuedAt = JobQueued, now
		engine.stateMu.Lock()
		err := engine.record(ctx, job)
		engine.stateMu.Unlock()
		if err != nil {
			return Job{}, err
		}
		engine.log.Info("toolkit job", "job", job.ID, "identity", string(job.Owner), "upstream", job.Upstream, "to", string(JobQueued))
	}
	queue.push(key)
	return job, nil
}
