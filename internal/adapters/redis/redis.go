// Package redis keeps the toolkit gateway's jobs and uploads in Redis
// (ADR 0084): gateway.JobStore, gateway.JobEvents (Redis Streams) and
// gateway.Uploads. Every key it writes has a TTL, as the volatile-lru
// eviction policy requires. It holds the records only: an upload's bytes
// are the uploaddir adapter's.
//
// Keys:
//
//	job:{identity}:{job_id}     the job's record, JSON (its result or transcript included)
//	jobs:unfinished             the keys of the queued or running records
//	events:{identity}:{job_id}  the job's state changes, a capped stream
//	upload:{upload_id}          an upload's session, a hash
package redis

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// maxEvents caps a job's event stream: a job changes state a few times.
const maxEvents = 64

// Jobs is the gateway's JobStore.
type Jobs struct{ client goredis.UniversalClient }

// Events is the gateway's JobEvents, one stream per job.
type Events struct{ client goredis.UniversalClient }

// Uploads is the gateway's Uploads, one hash per session.
type Uploads struct{ client goredis.UniversalClient }

var (
	_ gateway.JobStore  = (*Jobs)(nil)
	_ gateway.JobEvents = (*Events)(nil)
	_ gateway.Uploads   = (*Uploads)(nil)
)

// NewJobs is the job store over client.
func NewJobs(client goredis.UniversalClient) *Jobs { return &Jobs{client: client} }

// NewEvents is the job events over client.
func NewEvents(client goredis.UniversalClient) *Events { return &Events{client: client} }

// NewUploads is the upload sessions over client.
func NewUploads(client goredis.UniversalClient) *Uploads { return &Uploads{client: client} }

// Open connects to the Redis of rawURL (redis:// or rediss://) and checks
// that it answers.
func Open(ctx context.Context, rawURL string) (goredis.UniversalClient, error) {
	options, err := goredis.ParseURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("redis: address: %w", err)
	}
	client := goredis.NewClient(options)
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("redis: ping: %w", err)
	}
	return client, nil
}

func jobKey(owner gateway.Identity, id string) string { return "job:" + string(owner) + ":" + id }

func eventsKey(owner gateway.Identity, id string) string {
	return "events:" + string(owner) + ":" + id
}

func uploadKey(id string) string { return "upload:" + id }

// unfinishedKey is the set of the keys of the queued or running records.
const unfinishedKey = "jobs:unfinished"

// jobRecord is a job as it is stored.
type jobRecord struct {
	ID         string               `json:"id"`
	Owner      string               `json:"owner"`
	Upstream   string               `json:"upstream"`
	UploadID   string               `json:"upload_id"`
	MediaType  string               `json:"media_type"`
	Language   string               `json:"language,omitempty"`
	MaxDurNs   int64                `json:"max_duration_ns,omitempty"`
	State      string               `json:"state"`
	QueuedAt   time.Time            `json:"queued_at"`
	StartedAt  time.Time            `json:"started_at"`
	FinishedAt time.Time            `json:"finished_at"`
	Error      *gateway.JobError    `json:"error,omitempty"`
	Result     *ports.ExtractedText `json:"result,omitempty"`
	Transcript *ports.Transcript    `json:"transcript,omitempty"`
}

// Get returns the job, or gateway.ErrJobNotFound.
func (store *Jobs) Get(ctx context.Context, owner gateway.Identity, id string) (gateway.Job, error) {
	raw, err := store.client.Get(ctx, jobKey(owner, id)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return gateway.Job{}, gateway.ErrJobNotFound
	}
	if err != nil {
		return gateway.Job{}, fmt.Errorf("redis: job: %w", err)
	}
	return decodeJob(raw)
}

func decodeJob(raw []byte) (gateway.Job, error) {
	var record jobRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return gateway.Job{}, fmt.Errorf("redis: job record: %w", err)
	}
	return gateway.Job{
		ID: record.ID, Owner: gateway.Identity(record.Owner), Upstream: record.Upstream, UploadID: record.UploadID, MediaType: record.MediaType,
		State: gateway.JobState(record.State), QueuedAt: record.QueuedAt, StartedAt: record.StartedAt, FinishedAt: record.FinishedAt,
		Error: record.Error, Result: record.Result, Transcript: record.Transcript,
		Language: record.Language, MaxDuration: time.Duration(record.MaxDurNs),
	}, nil
}

// Put writes the job, which expires after ttl.
func (store *Jobs) Put(ctx context.Context, job gateway.Job, ttl time.Duration) error {
	raw, err := json.Marshal(jobRecord{
		ID: job.ID, Owner: string(job.Owner), Upstream: job.Upstream, UploadID: job.UploadID, MediaType: job.MediaType,
		State: string(job.State), QueuedAt: job.QueuedAt, StartedAt: job.StartedAt, FinishedAt: job.FinishedAt,
		Error: job.Error, Result: job.Result, Transcript: job.Transcript,
		Language: job.Language, MaxDurNs: int64(job.MaxDuration),
	})
	if err != nil {
		return fmt.Errorf("redis: job record: %w", err)
	}
	key := jobKey(job.Owner, job.ID)
	_, err = store.client.TxPipelined(ctx, func(pipeline goredis.Pipeliner) error {
		pipeline.Set(ctx, key, raw, ttl)
		if job.State == gateway.JobQueued || job.State == gateway.JobRunning {
			pipeline.SAdd(ctx, unfinishedKey, key)
			pipeline.PExpire(ctx, unfinishedKey, ttl) // as long as its newest unfinished record
		} else {
			pipeline.SRem(ctx, unfinishedKey, key)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("redis: put the job: %w", err)
	}
	return nil
}

// Delete removes the job.
func (store *Jobs) Delete(ctx context.Context, owner gateway.Identity, id string) error {
	key := jobKey(owner, id)
	_, err := store.client.TxPipelined(ctx, func(pipeline goredis.Pipeliner) error {
		pipeline.Del(ctx, key)
		pipeline.SRem(ctx, unfinishedKey, key)
		return nil
	})
	if err != nil {
		return fmt.Errorf("redis: delete the job: %w", err)
	}
	return nil
}

// Unfinished returns every queued or running job: the records the index
// of unfinished jobs names, never the finished ones and their results. A
// key whose record expired is dropped from the index.
func (store *Jobs) Unfinished(ctx context.Context) ([]gateway.Job, error) {
	keys, err := store.client.SMembers(ctx, unfinishedKey).Result()
	if err != nil {
		return nil, fmt.Errorf("redis: unfinished jobs: %w", err)
	}
	var out []gateway.Job
	for _, key := range keys {
		raw, err := store.client.Get(ctx, key).Bytes()
		if errors.Is(err, goredis.Nil) {
			store.client.SRem(ctx, unfinishedKey, key) // expired: best effort
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("redis: job: %w", err)
		}
		job, err := decodeJob(raw)
		if err != nil {
			return nil, err
		}
		if job.State == gateway.JobQueued || job.State == gateway.JobRunning {
			out = append(out, job)
		}
	}
	return out, nil
}

// Append adds a state change to the job's stream, capped at maxEvents, and
// sets its TTL.
func (store *Events) Append(ctx context.Context, owner gateway.Identity, jobID string, state gateway.JobState, ttl time.Duration) (string, error) {
	key := eventsKey(owner, jobID)
	var add *goredis.StringCmd
	_, err := store.client.TxPipelined(ctx, func(pipeline goredis.Pipeliner) error {
		add = pipeline.XAdd(ctx, &goredis.XAddArgs{Stream: key, MaxLen: maxEvents, Values: []any{"state", string(state)}})
		pipeline.PExpire(ctx, key, ttl)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("redis: append the event: %w", err)
	}
	return add.Val(), nil
}

// cursor is a stream entry id; any other cursor reads from the start.
var cursor = regexp.MustCompile(`^\d{1,20}-\d{1,20}$`)

// Read returns the changes after the cursor after.
func (store *Events) Read(ctx context.Context, owner gateway.Identity, jobID, after string) ([]gateway.JobEvent, error) {
	start := "-"
	if cursor.MatchString(after) {
		start = "(" + after
	}
	messages, err := store.client.XRange(ctx, eventsKey(owner, jobID), start, "+").Result()
	if err != nil {
		return nil, fmt.Errorf("redis: read the events: %w", err)
	}
	out := make([]gateway.JobEvent, 0, len(messages))
	for _, message := range messages {
		state, _ := message.Values["state"].(string)
		out = append(out, gateway.JobEvent{Cursor: message.ID, State: gateway.JobState(state)})
	}
	return out, nil
}

// Delete removes the job's stream.
func (store *Events) Delete(ctx context.Context, owner gateway.Identity, jobID string) error {
	if err := store.client.Del(ctx, eventsKey(owner, jobID)).Err(); err != nil {
		return fmt.Errorf("redis: delete the events: %w", err)
	}
	return nil
}

// Begin records a new upload session, which expires after ttl.
func (store *Uploads) Begin(ctx context.Context, upload gateway.Upload, ttl time.Duration) error {
	key := uploadKey(upload.ID)
	_, err := store.client.TxPipelined(ctx, func(pipeline goredis.Pipeliner) error {
		pipeline.HSet(ctx, key, "owner", string(upload.Owner), "purpose", string(upload.Purpose), "size", upload.Size,
			"sha256", hex.EncodeToString(upload.SHA256), "offset", upload.Offset, "state", string(upload.State))
		pipeline.PExpire(ctx, key, ttl)
		return nil
	})
	if err != nil {
		return fmt.Errorf("redis: begin the upload: %w", err)
	}
	return nil
}

// Get returns the session, or gateway.ErrUploadNotFound.
func (store *Uploads) Get(ctx context.Context, id string) (gateway.Upload, error) {
	fields, err := store.client.HGetAll(ctx, uploadKey(id)).Result()
	if err != nil {
		return gateway.Upload{}, fmt.Errorf("redis: upload: %w", err)
	}
	if len(fields) == 0 {
		return gateway.Upload{}, gateway.ErrUploadNotFound
	}
	size, err1 := strconv.ParseInt(fields["size"], 10, 64)
	offset, err2 := strconv.ParseInt(fields["offset"], 10, 64)
	sum, err3 := hex.DecodeString(fields["sha256"])
	if err := errors.Join(err1, err2, err3); err != nil {
		return gateway.Upload{}, fmt.Errorf("redis: upload record: %w", err)
	}
	return gateway.Upload{
		ID: id, Owner: gateway.Identity(fields["owner"]), Purpose: gateway.UploadPurpose(fields["purpose"]), Size: size, SHA256: sum, Offset: offset,
		State: gateway.UploadState(fields["state"]),
	}, nil
}

// update sets fields of an existing session, and its TTL when ttl > 0; an
// absent session is gateway.ErrUploadNotFound, never created.
var update = goredis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then return 0 end
redis.call('HSET', KEYS[1], ARGV[2], ARGV[3])
if tonumber(ARGV[1]) > 0 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return 1`)

func (store *Uploads) update(ctx context.Context, id string, ttl time.Duration, field string, value any) error {
	updated, err := update.Run(ctx, store.client, []string{uploadKey(id)}, ttl.Milliseconds(), field, value).Int()
	if err != nil {
		return fmt.Errorf("redis: update the upload: %w", err)
	}
	if updated == 0 {
		return gateway.ErrUploadNotFound
	}
	return nil
}

// Confirm records the confirmed offset and renews the TTL.
func (store *Uploads) Confirm(ctx context.Context, id string, offset int64, ttl time.Duration) error {
	return store.update(ctx, id, ttl, "offset", offset)
}

// MarkVerified records that the upload is complete and matched.
func (store *Uploads) MarkVerified(ctx context.Context, id string) error {
	return store.update(ctx, id, 0, "state", string(gateway.UploadVerified))
}

// Delete removes the session.
func (store *Uploads) Delete(ctx context.Context, id string) error {
	if err := store.client.Del(ctx, uploadKey(id)).Err(); err != nil {
		return fmt.Errorf("redis: delete the upload: %w", err)
	}
	return nil
}
