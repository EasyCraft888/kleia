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
type Jobs struct{ c goredis.UniversalClient }

// Events is the gateway's JobEvents, one stream per job.
type Events struct{ c goredis.UniversalClient }

// Uploads is the gateway's Uploads, one hash per session.
type Uploads struct{ c goredis.UniversalClient }

var (
	_ gateway.JobStore  = (*Jobs)(nil)
	_ gateway.JobEvents = (*Events)(nil)
	_ gateway.Uploads   = (*Uploads)(nil)
)

// NewJobs is the job store over c.
func NewJobs(c goredis.UniversalClient) *Jobs { return &Jobs{c: c} }

// NewEvents is the job events over c.
func NewEvents(c goredis.UniversalClient) *Events { return &Events{c: c} }

// NewUploads is the upload sessions over c.
func NewUploads(c goredis.UniversalClient) *Uploads { return &Uploads{c: c} }

// Open connects to the Redis of rawURL (redis:// or rediss://) and checks
// that it answers.
func Open(ctx context.Context, rawURL string) (goredis.UniversalClient, error) {
	opts, err := goredis.ParseURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("redis: address: %w", err)
	}
	c := goredis.NewClient(opts)
	if err := c.Ping(ctx).Err(); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("redis: ping: %w", err)
	}
	return c, nil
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
func (s *Jobs) Get(ctx context.Context, owner gateway.Identity, id string) (gateway.Job, error) {
	raw, err := s.c.Get(ctx, jobKey(owner, id)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return gateway.Job{}, gateway.ErrJobNotFound
	}
	if err != nil {
		return gateway.Job{}, fmt.Errorf("redis: job: %w", err)
	}
	return decodeJob(raw)
}

func decodeJob(raw []byte) (gateway.Job, error) {
	var r jobRecord
	if err := json.Unmarshal(raw, &r); err != nil {
		return gateway.Job{}, fmt.Errorf("redis: job record: %w", err)
	}
	return gateway.Job{
		ID: r.ID, Owner: gateway.Identity(r.Owner), Upstream: r.Upstream, UploadID: r.UploadID, MediaType: r.MediaType,
		State: gateway.JobState(r.State), QueuedAt: r.QueuedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		Error: r.Error, Result: r.Result, Transcript: r.Transcript,
		Language: r.Language, MaxDuration: time.Duration(r.MaxDurNs),
	}, nil
}

// Put writes the job, which expires after ttl.
func (s *Jobs) Put(ctx context.Context, j gateway.Job, ttl time.Duration) error {
	raw, err := json.Marshal(jobRecord{
		ID: j.ID, Owner: string(j.Owner), Upstream: j.Upstream, UploadID: j.UploadID, MediaType: j.MediaType,
		State: string(j.State), QueuedAt: j.QueuedAt, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt,
		Error: j.Error, Result: j.Result, Transcript: j.Transcript,
		Language: j.Language, MaxDurNs: int64(j.MaxDuration),
	})
	if err != nil {
		return fmt.Errorf("redis: job record: %w", err)
	}
	key := jobKey(j.Owner, j.ID)
	_, err = s.c.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		p.Set(ctx, key, raw, ttl)
		if j.State == gateway.JobQueued || j.State == gateway.JobRunning {
			p.SAdd(ctx, unfinishedKey, key)
			p.PExpire(ctx, unfinishedKey, ttl) // as long as its newest unfinished record
		} else {
			p.SRem(ctx, unfinishedKey, key)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("redis: put the job: %w", err)
	}
	return nil
}

// Delete removes the job.
func (s *Jobs) Delete(ctx context.Context, owner gateway.Identity, id string) error {
	key := jobKey(owner, id)
	_, err := s.c.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		p.Del(ctx, key)
		p.SRem(ctx, unfinishedKey, key)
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
func (s *Jobs) Unfinished(ctx context.Context) ([]gateway.Job, error) {
	keys, err := s.c.SMembers(ctx, unfinishedKey).Result()
	if err != nil {
		return nil, fmt.Errorf("redis: unfinished jobs: %w", err)
	}
	var out []gateway.Job
	for _, key := range keys {
		raw, err := s.c.Get(ctx, key).Bytes()
		if errors.Is(err, goredis.Nil) {
			s.c.SRem(ctx, unfinishedKey, key) // expired: best effort
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("redis: job: %w", err)
		}
		j, err := decodeJob(raw)
		if err != nil {
			return nil, err
		}
		if j.State == gateway.JobQueued || j.State == gateway.JobRunning {
			out = append(out, j)
		}
	}
	return out, nil
}

// Append adds a state change to the job's stream, capped at maxEvents, and
// sets its TTL.
func (s *Events) Append(ctx context.Context, owner gateway.Identity, jobID string, state gateway.JobState, ttl time.Duration) (string, error) {
	key := eventsKey(owner, jobID)
	var add *goredis.StringCmd
	_, err := s.c.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		add = p.XAdd(ctx, &goredis.XAddArgs{Stream: key, MaxLen: maxEvents, Values: []any{"state", string(state)}})
		p.PExpire(ctx, key, ttl)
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
func (s *Events) Read(ctx context.Context, owner gateway.Identity, jobID, after string) ([]gateway.JobEvent, error) {
	start := "-"
	if cursor.MatchString(after) {
		start = "(" + after
	}
	msgs, err := s.c.XRange(ctx, eventsKey(owner, jobID), start, "+").Result()
	if err != nil {
		return nil, fmt.Errorf("redis: read the events: %w", err)
	}
	out := make([]gateway.JobEvent, 0, len(msgs))
	for _, m := range msgs {
		state, _ := m.Values["state"].(string)
		out = append(out, gateway.JobEvent{Cursor: m.ID, State: gateway.JobState(state)})
	}
	return out, nil
}

// Delete removes the job's stream.
func (s *Events) Delete(ctx context.Context, owner gateway.Identity, jobID string) error {
	if err := s.c.Del(ctx, eventsKey(owner, jobID)).Err(); err != nil {
		return fmt.Errorf("redis: delete the events: %w", err)
	}
	return nil
}

// Begin records a new upload session, which expires after ttl.
func (s *Uploads) Begin(ctx context.Context, u gateway.Upload, ttl time.Duration) error {
	key := uploadKey(u.ID)
	_, err := s.c.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		p.HSet(ctx, key, "owner", string(u.Owner), "purpose", string(u.Purpose), "size", u.Size,
			"sha256", hex.EncodeToString(u.SHA256), "offset", u.Offset, "state", string(u.State))
		p.PExpire(ctx, key, ttl)
		return nil
	})
	if err != nil {
		return fmt.Errorf("redis: begin the upload: %w", err)
	}
	return nil
}

// Get returns the session, or gateway.ErrUploadNotFound.
func (s *Uploads) Get(ctx context.Context, id string) (gateway.Upload, error) {
	m, err := s.c.HGetAll(ctx, uploadKey(id)).Result()
	if err != nil {
		return gateway.Upload{}, fmt.Errorf("redis: upload: %w", err)
	}
	if len(m) == 0 {
		return gateway.Upload{}, gateway.ErrUploadNotFound
	}
	size, err1 := strconv.ParseInt(m["size"], 10, 64)
	offset, err2 := strconv.ParseInt(m["offset"], 10, 64)
	sum, err3 := hex.DecodeString(m["sha256"])
	if err := errors.Join(err1, err2, err3); err != nil {
		return gateway.Upload{}, fmt.Errorf("redis: upload record: %w", err)
	}
	return gateway.Upload{
		ID: id, Owner: gateway.Identity(m["owner"]), Purpose: gateway.UploadPurpose(m["purpose"]), Size: size, SHA256: sum, Offset: offset,
		State: gateway.UploadState(m["state"]),
	}, nil
}

// update sets fields of an existing session, and its TTL when ttl > 0; an
// absent session is gateway.ErrUploadNotFound, never created.
var update = goredis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then return 0 end
redis.call('HSET', KEYS[1], ARGV[2], ARGV[3])
if tonumber(ARGV[1]) > 0 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return 1`)

func (s *Uploads) update(ctx context.Context, id string, ttl time.Duration, field string, value any) error {
	n, err := update.Run(ctx, s.c, []string{uploadKey(id)}, ttl.Milliseconds(), field, value).Int()
	if err != nil {
		return fmt.Errorf("redis: update the upload: %w", err)
	}
	if n == 0 {
		return gateway.ErrUploadNotFound
	}
	return nil
}

// Confirm records the confirmed offset and renews the TTL.
func (s *Uploads) Confirm(ctx context.Context, id string, offset int64, ttl time.Duration) error {
	return s.update(ctx, id, ttl, "offset", offset)
}

// MarkVerified records that the upload is complete and matched.
func (s *Uploads) MarkVerified(ctx context.Context, id string) error {
	return s.update(ctx, id, 0, "state", string(gateway.UploadVerified))
}

// Delete removes the session.
func (s *Uploads) Delete(ctx context.Context, id string) error {
	if err := s.c.Del(ctx, uploadKey(id)).Err(); err != nil {
		return fmt.Errorf("redis: delete the upload: %w", err)
	}
	return nil
}
