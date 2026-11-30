package gateway

import (
	"context"
	"errors"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The failures of the jobs and uploads. Each crosses the wire by its name
// in the registry of internal/adapters/toolkitgrpc/wire.
var (
	// ErrQueueFull: the upstream's queue holds as many jobs as it may.
	// Coded settings.provider_busy.
	ErrQueueFull = errors.New("gateway: queue full")
	// ErrUploadBudget: the uploads on disk plus this one would exceed
	// KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES. Coded settings.provider_busy.
	ErrUploadBudget = errors.New("gateway: upload budget spent")
	// ErrUploadChecksum: the bytes received do not have the SHA-256 Begin
	// announced; the upload is removed.
	ErrUploadChecksum = errors.New("gateway: upload checksum mismatch")
	// ErrUploadNotFound: no upload of the caller has this id (never begun,
	// expired, consumed by a job, or another identity's).
	ErrUploadNotFound = errors.New("gateway: upload not found")
	// ErrUploadIncomplete: the upload has not received all its bytes.
	ErrUploadIncomplete = errors.New("gateway: upload incomplete")
	// ErrUploadOffset: an Append past the confirmed offset; the client asks
	// Status and resumes from there.
	ErrUploadOffset = errors.New("gateway: offset past the confirmed one")
	// ErrChunkTooLarge: an Append over Limits.ChunkBytes, or past the size.
	ErrChunkTooLarge = errors.New("gateway: chunk too large")
	// ErrJobNotFound: no job of the caller has this id.
	ErrJobNotFound = errors.New("gateway: job not found")
	// ErrJobExists: a job of this id exists over another upload.
	ErrJobExists = errors.New("gateway: job exists over another upload")
	// ErrJobLost: the gateway restarted while the job was queued or
	// running; submitting it again queues it while its upload is there.
	ErrJobLost = errors.New("gateway: job lost")
	// ErrInvalidJobID: a job id that is not a canonical UUID.
	ErrInvalidJobID = errors.New("gateway: invalid job id")
	// ErrInvalidTransition: a state change the state machine does not
	// allow. It is logged.
	ErrInvalidTransition = errors.New("gateway: invalid job transition")
	// ErrUploadPurpose: a Submit over an upload begun for another purpose
	// (a document's upload submitted for a transcription).
	ErrUploadPurpose = errors.New("gateway: upload of another purpose")
	// errAudioTooLarge is the cause of a recording over Limits.AudioBytes,
	// coded transcription.file_too_large.
	errAudioTooLarge = errors.New("gateway: recording too large")
)

// JobState is where a job is in its state machine (transition).
type JobState string

// The states of a job.
const (
	JobQueued    JobState = "queued"
	JobRunning   JobState = "running"
	JobSucceeded JobState = "succeeded"
	JobFailed    JobState = "failed"
	JobCanceled  JobState = "canceled"
	// JobLost: the gateway restarted while the job was queued or running.
	JobLost JobState = "lost"
)

// Terminal tells a state a job never leaves except to be deleted.
func (state JobState) Terminal() bool {
	return state == JobSucceeded || state == JobFailed || state == JobCanceled
}

// transitions are the state changes allowed, from → to. A terminal job
// is deleted (Acknowledge or its TTL), never changed.
var transitions = map[JobState][]JobState{
	JobQueued:  {JobRunning, JobCanceled, JobLost},
	JobRunning: {JobSucceeded, JobFailed, JobCanceled, JobLost},
	JobLost:    {JobQueued},
}

// transition checks the change from → to: ErrInvalidTransition otherwise.
func transition(from, to JobState) error {
	for _, allowed := range transitions[from] {
		if allowed == to {
			return nil
		}
	}
	return errors.Join(ErrInvalidTransition, errors.New(string(from)+" → "+string(to)))
}

// Job is a job's record (JobStore). Its queue position and elapsed time
// are computed on read, never stored.
type Job struct {
	ID       string
	Owner    Identity
	Upstream string
	UploadID string
	// MediaType is the document's media type.
	MediaType string
	// Language and MaxDuration are a transcription's request (E45-4).
	Language    string
	MaxDuration time.Duration
	State       JobState
	QueuedAt    time.Time
	StartedAt   time.Time
	FinishedAt  time.Time
	// Error is the failure of a failed job.
	Error *JobError
	// Result is the text of a succeeded document job, kept until Acknowledge.
	Result *ports.ExtractedText
	// Transcript is the transcript of a succeeded transcription job, kept
	// until Acknowledge; its Provider is empty.
	Transcript *ports.Transcript
}

// JobError is a job's failure as it is stored: the error code and its
// params, and the registry name of the port sentinel it wraps, so the
// failure Watch rebuilds wraps the same sentinel.
type JobError struct {
	Code     errcode.Code
	Params   map[string]string
	Sentinel string
}

// JobEvent is a change of a job's state, at a cursor of its event stream.
type JobEvent struct {
	Cursor string
	State  JobState
}

// UploadState is where an upload is.
type UploadState string

// The states of an upload.
const (
	UploadReceiving UploadState = "receiving"
	// UploadVerified: every byte arrived and the SHA-256 matched.
	UploadVerified UploadState = "verified"
)

// UploadPurpose is what an upload is for: the job it feeds and the limit
// that applies to it (E45-4).
type UploadPurpose string

// The purposes of an upload.
const (
	PurposeDocument UploadPurpose = "document"
	PurposeAudio    UploadPurpose = "audio"
)

// Upload is an upload's session (Uploads); its bytes are UploadFiles'.
type Upload struct {
	ID    string
	Owner Identity
	// Purpose is set at Begin; empty is PurposeDocument.
	Purpose UploadPurpose
	Size    int64
	SHA256  []byte
	// Offset is the confirmed offset: the bytes received so far.
	Offset int64
	State  UploadState
}

// JobStore keeps the job records (Redis), keyed by owner and id.
type JobStore interface {
	// Get returns the job, or ErrJobNotFound.
	Get(ctx context.Context, owner Identity, id string) (Job, error)
	// Put writes the job, which expires after ttl.
	Put(ctx context.Context, job Job, ttl time.Duration) error
	// Delete removes the job; an absent one is no error.
	Delete(ctx context.Context, owner Identity, id string) error
	// Unfinished returns every queued or running job, of any owner.
	Unfinished(ctx context.Context) ([]Job, error)
}

// JobEvents keeps each job's state changes (Redis Streams).
type JobEvents interface {
	// Append records a change; the stream is capped and expires after ttl.
	Append(ctx context.Context, owner Identity, jobID string, state JobState, ttl time.Duration) (cursor string, err error)
	// Read returns the changes after the cursor after, oldest first; an
	// empty after reads them all.
	Read(ctx context.Context, owner Identity, jobID, after string) ([]JobEvent, error)
	// Delete removes the job's stream.
	Delete(ctx context.Context, owner Identity, jobID string) error
}

// Uploads keeps the upload sessions (Redis).
type Uploads interface {
	// Begin records a new session, which expires after ttl.
	Begin(ctx context.Context, upload Upload, ttl time.Duration) error
	// Get returns the session, or ErrUploadNotFound.
	Get(ctx context.Context, id string) (Upload, error)
	// Confirm records the confirmed offset and renews the ttl.
	Confirm(ctx context.Context, id string, offset int64, ttl time.Duration) error
	// MarkVerified records that every byte arrived and matched.
	MarkVerified(ctx context.Context, id string) error
	// Delete removes the session; an absent one is no error.
	Delete(ctx context.Context, id string) error
}

// UploadFiles holds the uploads' bytes (a directory), one file per upload
// id. The ids are the gateway's UUIDs, never a client's name.
type UploadFiles interface {
	// Create preallocates the file of id at size bytes.
	Create(id string, size int64) error
	// WriteAt writes p at offset in the file of id.
	WriteAt(id string, offset int64, data []byte) error
	// Read returns the file of id.
	Read(id string) ([]byte, error)
	// Remove deletes the file of id; an absent one is no error.
	Remove(id string) error
	// List returns the ids of the files.
	List() ([]string, error)
	// Usage is the sum of the files' sizes, computed, never stored.
	Usage() (int64, error)
}

// JobErrors names the port sentinels a job's failure wraps, both ways:
// the wire's registry (toolkitgrpc/wire.Registry).
type JobErrors interface {
	// Name is the registry name of the sentinel err wraps; "" for none.
	Name(err error) string
	// Sentinel is the sentinel of a name; false for an unknown one.
	Sentinel(name string) (error, bool)
}
