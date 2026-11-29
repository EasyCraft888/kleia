package toolkitgrpc

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// The job flow's defaults (ADR 0084).
const (
	defaultChunkBytes = 4 << 20
	defaultSilence    = 90 * time.Second
	defaultBackoff    = time.Second
	defaultMaxBackoff = 30 * time.Second
	// maxResubmits bounds the automatic resubmissions of one job: lost,
	// not found, or its upload gone or corrupted.
	maxResubmits = 2
	// cancelTimeout bounds the Cancel sent when the caller gives up.
	cancelTimeout = 5 * time.Second
)

// JobOptions bound the job flow of the toolkit's long operations; a zero
// field is its default.
type JobOptions struct {
	// ChunkBytes is the size of an upload's chunk (4 MiB).
	ChunkBytes int
	// Silence is how long the flow waits with no message from the gateway
	// before the toolkit is unreachable (90 s).
	Silence time.Duration
	// Backoff is the first wait before a reconnection (1 s), doubled at
	// each retry up to MaxBackoff (30 s).
	Backoff    time.Duration
	MaxBackoff time.Duration
	// DocumentCap bounds a document: upload, queue and conversion (30 min).
	DocumentCap time.Duration
}

func (o JobOptions) withDefaults() JobOptions {
	if o.ChunkBytes <= 0 {
		o.ChunkBytes = defaultChunkBytes
	}
	if o.Silence <= 0 {
		o.Silence = defaultSilence
	}
	if o.Backoff <= 0 {
		o.Backoff = defaultBackoff
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = defaultMaxBackoff
	}
	if o.DocumentCap <= 0 {
		o.DocumentCap = defaultDocumentCap
	}
	return o
}

// jobSpec is one capability's job: the file uploaded, the call that
// submits its job, and how long it may take in all.
type jobSpec struct {
	capability ports.Capability
	// purpose is what the upload is for (E45-4).
	purpose toolkitpb.UploadPurpose
	data    []byte
	cap     time.Duration
	// submit submits the job jobID over the complete upload uploadID; its
	// error is the call's, as gRPC returns it.
	submit func(ctx context.Context, conn *grpc.ClientConn, jobID, uploadID string) error
}

// runJob runs spec's job on t's gateway, a flow every long capability
// shares: the file uploaded in chunks (resumed from the confirmed offset
// after a transport failure), the job submitted under a fresh UUIDv7 and
// watched (reconnected from the last cursor), then acknowledged. A lost or
// vanished job is submitted again, a vanished or corrupted upload sent
// again, at most maxResubmits times. A busy gateway fails at once. It
// returns the outcome message: the result of spec's capability. When ctx
// is cancelled, or spec.cap reached (settings.provider_timeout {id,
// capability}), the job is
// cancelled on the gateway.
func (c *Client) runJob(ctx context.Context, t ports.ToolkitSettings, spec jobSpec) (*toolkitpb.WatchResponse, error) {
	capCtx, cancel := context.WithTimeout(ctx, spec.cap)
	defer cancel()
	r := &jobRun{c: c, t: t, spec: spec, o: c.opts.Jobs.withDefaults(), sum: sha256.Sum256(spec.data)}
	r.heard()
	res, err := r.run(capCtx)
	if err == nil {
		r.after(ctx, func(ctx context.Context, conn *grpc.ClientConn) error {
			_, err := toolkitpb.NewJobsClient(conn).Ack(ctx, &toolkitpb.AckRequest{JobId: r.jobID})
			return err //nolint:wrapcheck // best effort, dropped
		})
		return res, nil
	}
	// gRPC may end a call on its own deadline timer just before capCtx's
	// fires: the cap is reached once its deadline has passed.
	deadline, _ := capCtx.Deadline()
	capped := capCtx.Err() != nil || !time.Now().Before(deadline)
	if capped && r.jobID != "" {
		r.after(ctx, func(ctx context.Context, conn *grpc.ClientConn) error {
			_, err := toolkitpb.NewJobsClient(conn).Cancel(ctx, &toolkitpb.CancelRequest{JobId: r.jobID})
			return err //nolint:wrapcheck // best effort, dropped
		})
	}
	if r.pending != "" {
		// Given up before its job was submitted: the upload goes now, out
		// of the gateway's disk budget.
		r.after(ctx, func(ctx context.Context, conn *grpc.ClientConn) error {
			_, err := toolkitpb.NewUploadsClient(conn).Abort(ctx, &toolkitpb.AbortRequest{UploadId: r.pending})
			return err //nolint:wrapcheck // best effort, dropped
		})
	}
	switch {
	case ctx.Err() != nil:
		return nil, fmt.Errorf("toolkit: %w", ctx.Err())
	case capped:
		return nil, fmt.Errorf("toolkit: past %s: %w", spec.cap, errcode.New(errcode.SettingsProviderTimeout,
			"id", ports.KleiaToolkit, "capability", string(spec.capability)))
	}
	return nil, err
}

// jobRun is one run of the job flow.
type jobRun struct {
	c    *Client
	t    ports.ToolkitSettings
	spec jobSpec
	o    JobOptions
	sum  [sha256.Size]byte

	uploadID, jobID string
	// pending is the upload begun and not yet submitted; "" when none.
	pending string
	// lastHeard is when the gateway last answered, in Unix nanoseconds.
	lastHeard atomic.Int64
}

func (r *jobRun) heard() { r.lastHeard.Store(time.Now().UnixNano()) }

// run uploads, submits and watches, resubmitting as the gateway asks.
func (r *jobRun) run(ctx context.Context) (*toolkitpb.WatchResponse, error) {
	for attempt := 0; ; attempt++ {
		res, err := r.attempt(ctx)
		if err == nil {
			return res, nil
		}
		switch {
		case attempt >= maxResubmits || ctx.Err() != nil:
			return nil, err
		case errors.Is(err, gateway.ErrUploadNotFound), errors.Is(err, gateway.ErrUploadChecksum):
			r.uploadID = "" // sent again, under a new job
		case errors.Is(err, gateway.ErrJobLost), errors.Is(err, gateway.ErrJobNotFound):
		default:
			return nil, err
		}
	}
}

// attempt uploads the file when no upload holds it, then submits and
// watches the job.
func (r *jobRun) attempt(ctx context.Context) (*toolkitpb.WatchResponse, error) {
	if r.uploadID == "" {
		id, err := r.upload(ctx)
		if err != nil {
			return nil, err
		}
		job, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("toolkit: job id: %w", err)
		}
		r.uploadID, r.jobID = id, job.String()
	}
	if err := r.submit(ctx); err != nil {
		return nil, err
	}
	r.heard()
	return r.watch(ctx)
}

// submit submits the job over the upload, keyed.
func (r *jobRun) submit(ctx context.Context) error {
	callCtx, conn, release, err := r.c.call(ctx, r.t)
	if err != nil {
		return r.unprepared(ctx, err)
	}
	defer release()
	if err := r.spec.submit(callCtx, conn, r.jobID, r.uploadID); err != nil {
		return r.failed(ctx, err)
	}
	r.pending = ""
	return nil
}

// failed is a call's error, made under ctx, as the flow returns it.
func (r *jobRun) failed(ctx context.Context, err error) error {
	return fmt.Errorf("toolkit: %w", wire.FromStatus(ctx, r.spec.capability, err))
}

// unprepared is the failure of call: the key's resolver's coded error as
// it is; a connection that cannot be built, the toolkit unreachable.
func (r *jobRun) unprepared(ctx context.Context, err error) error {
	if _, coded := errcode.As(err); coded {
		return fmt.Errorf("toolkit: %w", err)
	}
	return r.failed(ctx, status.Error(codes.Unavailable, err.Error()))
}

// transient tells a transport failure the flow recovers from: the
// gateway unreachable for a moment.
func transient(err error) bool { return status.Code(err) == codes.Unavailable }

// pause waits before retry n, unless the gateway has been silent for
// longer than Silence: then the toolkit is unreachable.
func (r *jobRun) pause(ctx context.Context, n int, cause error) error {
	if time.Since(time.Unix(0, r.lastHeard.Load())) > r.o.Silence {
		return r.failed(ctx, status.Error(codes.Unavailable, "no answer from the gateway: "+status.Code(cause).String()))
	}
	d := r.o.Backoff << min(n, 16)
	if d > r.o.MaxBackoff || d <= 0 {
		d = r.o.MaxBackoff
	}
	select {
	case <-ctx.Done():
		return fmt.Errorf("toolkit: %w", ctx.Err())
	case <-time.After(d):
		return nil
	}
}

// upload sends the file in chunks and returns its upload id. After a
// transport failure it asks the confirmed offset and resumes from there.
func (r *jobRun) upload(ctx context.Context) (string, error) {
	ctx, conn, release, err := r.c.call(ctx, r.t)
	if err != nil {
		return "", r.unprepared(ctx, err)
	}
	defer release()
	uploads := toolkitpb.NewUploadsClient(conn)
	begun, err := uploads.Begin(ctx, &toolkitpb.BeginRequest{Size: uint64(len(r.spec.data)), Sha256: r.sum[:], Purpose: r.spec.purpose})
	if err != nil {
		return "", r.failed(ctx, err)
	}
	r.heard()
	id, size := begun.GetUploadId(), uint64(len(r.spec.data))
	r.pending = id
	var offset uint64
	for retries := 0; offset < size; {
		end := min(offset+uint64(r.o.ChunkBytes), size) //nolint:gosec // a positive chunk size
		resp, err := uploads.Append(ctx, &toolkitpb.AppendRequest{UploadId: id, Offset: offset, Chunk: r.spec.data[offset:end]})
		if err == nil {
			r.heard()
			offset, retries = resp.GetOffset(), 0
			continue
		}
		if !transient(err) && !errors.Is(wire.FromStatus(ctx, r.spec.capability, err), gateway.ErrUploadOffset) {
			return "", r.failed(ctx, err)
		}
		if transient(err) {
			if err := r.pause(ctx, retries, err); err != nil {
				return "", err
			}
			retries++
		}
		st, err := uploads.Status(ctx, &toolkitpb.StatusRequest{UploadId: id})
		if err != nil {
			if !transient(err) {
				return "", r.failed(ctx, err)
			}
			continue // asked again after the next pause
		}
		r.heard()
		offset = st.GetOffset()
	}
	return id, nil
}

// watch follows the job until its outcome, reconnecting from the last
// cursor after a transport failure.
func (r *jobRun) watch(ctx context.Context) (*toolkitpb.WatchResponse, error) {
	cursor := ""
	for retries := 0; ; retries++ {
		res, err, again := r.watchOnce(ctx, &cursor)
		if !again {
			return res, err
		}
		if err := r.pause(ctx, retries, err); err != nil {
			return nil, err
		}
	}
}

// errSilence ends a watch that heard nothing for Silence.
var errSilence = errors.New("toolkit: the gateway fell silent")

// watchOnce reads one Watch stream. again tells a transport failure the
// watch recovers from by reconnecting.
func (r *jobRun) watchOnce(ctx context.Context, cursor *string) (res *toolkitpb.WatchResponse, err error, again bool) { //nolint:revive // the error is not the last result here: again says what to do with it
	ctx, conn, release, err := r.c.call(ctx, r.t)
	if err != nil {
		return nil, r.unprepared(ctx, err), false
	}
	defer release()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var silent atomic.Bool
	timer := time.AfterFunc(r.o.Silence, func() {
		silent.Store(true)
		cancel()
	})
	defer timer.Stop()
	stream, err := toolkitpb.NewJobsClient(conn).Watch(ctx, &toolkitpb.WatchRequest{JobId: r.jobID, After: *cursor})
	for err == nil {
		var msg *toolkitpb.WatchResponse
		if msg, err = stream.Recv(); err != nil {
			break
		}
		r.heard()
		timer.Reset(r.o.Silence)
		if msg.GetCursor() != "" {
			*cursor = msg.GetCursor()
		}
		switch ev := msg.GetEvent().(type) {
		case *toolkitpb.WatchResponse_Progress:
		case *toolkitpb.WatchResponse_Error:
			return nil, fmt.Errorf("toolkit: job: %w", wire.FromStatus(ctx, r.spec.capability, status.ErrorProto(ev.Error))), false
		default:
			return msg, nil, false
		}
	}
	switch {
	case silent.Load():
		return nil, r.failed(ctx, status.Error(codes.Unavailable, errSilence.Error())), false
	case errors.Is(err, io.EOF), transient(err):
		// The stream ended before the outcome: the gateway went away.
		return nil, status.Error(codes.Unavailable, "watch interrupted"), true //nolint:wrapcheck // read by watch, never returned
	}
	return nil, r.failed(ctx, err), false
}

// after makes a best-effort call about the job once the flow is over, on
// a fresh context: the caller's may be cancelled already.
func (r *jobRun) after(ctx context.Context, call func(context.Context, *grpc.ClientConn) error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelTimeout)
	defer cancel()
	ctx, conn, release, err := r.c.call(ctx, r.t)
	if err != nil {
		return
	}
	defer release()
	_ = call(ctx, conn)
}
