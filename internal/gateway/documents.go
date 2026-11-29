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
	for i, r := range id {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return "", fmt.Errorf("gateway: job id: %w", ErrInvalidJobID)
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return "", fmt.Errorf("gateway: job id: %w", ErrInvalidJobID)
			}
		}
	}
	return strings.ToLower(id), nil
}

// newUUID is a random (version 4) UUID.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// SubmitDocument queues the conversion job jobID of the caller's complete
// upload uploadID, begun for PurposeDocument: an EPUB book
// (ports.EPUBMediaType) on the Books upstream, any other document on
// Documents. Submitting a known job id over the same upload returns the
// job as it stands, or queues it again when it is lost; over another
// upload it is ErrJobExists. A full queue is ErrQueueFull, coded
// settings.provider_busy, and deletes the upload.
func (g *Gateway) SubmitDocument(ctx context.Context, jobID, uploadID, mediaType string) (Job, error) {
	upstream := upstreamDocling
	if base, _, _ := strings.Cut(mediaType, ";"); strings.EqualFold(strings.TrimSpace(base), ports.EPUBMediaType) {
		upstream = upstreamPandoc
	}
	return g.submit(ctx, PurposeDocument, Job{ID: jobID, Upstream: upstream, UploadID: uploadID, MediaType: mediaType})
}

// submit queues the caller's job fresh (its id, upstream, upload and
// request) over a complete upload of purpose, the rules every capability
// shares: a known job id over the same upload is returned as it stands,
// or queued again when it is lost, and over another upload is
// ErrJobExists; an upload of another purpose is ErrUploadPurpose; a full
// queue is ErrQueueFull and deletes the upload, which the client does not
// send again.
func (g *Gateway) submit(ctx context.Context, purpose UploadPurpose, fresh Job) (Job, error) {
	j, err := g.jobsFor()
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
	j.subMu.Lock()
	defer j.subMu.Unlock()
	job, err := j.store.Get(ctx, owner, jobID)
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
	q, ok := j.queues[job.Upstream]
	if !ok {
		return Job{}, notConfigured(capabilityOf(purpose))
	}
	u, err := j.upload(ctx, job.UploadID)
	if err != nil {
		return Job{}, err
	}
	if u.Purpose != purpose && (u.Purpose != "" || purpose != PurposeDocument) {
		return Job{}, fmt.Errorf("gateway: upload %s: %w", job.UploadID, ErrUploadPurpose)
	}
	if u.State != UploadVerified {
		return Job{}, fmt.Errorf("gateway: upload %s: %w", job.UploadID, ErrUploadIncomplete)
	}
	queued, err := j.enqueue(ctx, q, job)
	if errors.Is(err, ErrQueueFull) {
		// The client does not retry a busy toolkit: its upload goes now,
		// out of the disk budget.
		j.dropUpload(ctx, job.UploadID)
	}
	return queued, err
}

// capabilityOf is the capability an upload's purpose feeds.
func capabilityOf(p UploadPurpose) ports.Capability {
	if p == PurposeAudio {
		return ports.CapabilityTranscription
	}
	return ports.CapabilityDocumentAnalysis
}

// enqueue records job queued, new or lost, and appends it to q; a full q
// is ErrQueueFull and records nothing.
func (j *jobs) enqueue(ctx context.Context, q *queue, job Job) (Job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.full() {
		j.log.Warn("toolkit job: queue full", "job", job.ID, "identity", string(job.Owner), "upstream", q.name)
		return Job{}, fmt.Errorf("gateway: %s queue: %w", q.name, busy(ErrQueueFull))
	}
	k := jobKey{job.Owner, job.ID}
	now := j.now()
	if job.State == JobLost {
		var err error
		job, err = j.change(ctx, k, JobQueued, func(r *Job) {
			r.QueuedAt, r.StartedAt, r.FinishedAt = now, time.Time{}, time.Time{}
		})
		if err != nil {
			return Job{}, err
		}
	} else {
		job.State, job.QueuedAt = JobQueued, now
		j.stateMu.Lock()
		err := j.record(ctx, job)
		j.stateMu.Unlock()
		if err != nil {
			return Job{}, err
		}
		j.log.Info("toolkit job", "job", job.ID, "identity", string(job.Owner), "upstream", job.Upstream, "to", string(JobQueued))
	}
	q.push(k)
	return job, nil
}
