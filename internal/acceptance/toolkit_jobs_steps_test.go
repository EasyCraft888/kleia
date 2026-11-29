package acceptance_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// Toolkit job steps (E45-3), on the document analysis world: the uploads
// and jobs of the module "kleia_toolkit" as its gateway sees them (its
// calls, its Redis, its upload folder), and the calls the scenarios make
// to the gateway themselves, as Kleia or as another identity.

// rawJob is a job the scenario drives itself, over the gateway's API.
type rawJob struct {
	data      []byte
	mediaType string
	uploadID  string
	jobID     string
	outcome   *toolkitpb.WatchResponse
	// foreign are the failures of the other identity's calls.
	foreign []error
}

// revisionCall is the call the client makes first on each connection
// (E45-6): it asks the gateway's API revision, without credential.
const revisionCall = "kleia.toolkit.v1.Toolkit/Info"

// readTimeout bounds a read the scenario waits for.
const readTimeout = 20 * time.Second

// shortName is a call's method as the steps name it: "Uploads/Begin".
func shortName(full string) string { return strings.TrimPrefix(full, "/kleia.toolkit.v1.") }

// toolkitJobSteps are the steps of the gateway's uploads and jobs.
func toolkitJobSteps(sc *godog.ScenarioContext, world func() *docWorld, toolkit func() (*toolkitWorld, error)) {
	var raw rawJob
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		raw = rawJob{}
		return ctx, nil
	})

	// The gateway's and the client's settings.
	step(sc, `^Kleia uploads to the toolkit in chunks of (\d+) KiB$`, func(kib int) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.options.ChunkBytes = kib << 10
		return nil
	})
	step(sc, `^Kleia waits at most (\d+) milliseconds without news from the toolkit$`, func(ms int) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.options.Silence = time.Duration(ms) * time.Millisecond
		return nil
	})
	step(sc, `^the answer to the gateway's (\d+)(?:st|nd|rd|th) "([^"]+)" is lost$`, func(n int, method string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.jobs.lose["kleia.toolkit.v1."+method] = n
		return nil
	})
	step(sc, `^the gateway's docling-serve queue holds (\d+) jobs?$`, func(n int) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.jobs.limits.Documents.Size = n
		return nil
	})
	step(sc, `^the gateway's upload budget is (\d+) KiB$`, func(kib int64) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.jobs.limits.BudgetBytes = kib << 10
		return nil
	})
	step(sc, `^the gateway sends its keepalive every minute$`, func() error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.jobs.limits.Keepalive = time.Minute
		return nil
	})

	// The toolkit's key (E45-2).
	step(sc, `^the toolkit gateway requires the key "([^"]+)"$`, func(key string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.key = key
		return nil
	})
	step(sc, `^Kleia holds (?:the toolkit key "([^"]+)"|no toolkit key) for the toolkit's address$`, func(key string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		if key == "" {
			return nil
		}
		base := t.endpoint.BaseURL()
		t.endpoint.APIKey, t.endpoint.APIKeyFor = ports.ToolkitKeyRef(base), base
		t.secrets.set(t.endpoint.APIKey, key)
		return nil
	})

	// The reads.
	step(sc, `^a reader asks for the text of the book "([^"]+)" whose chapter "([^"]+)" reads "([^"]+)"$`, func(ctx context.Context, file, title, text string) error {
		data, err := fakeBook(file, [][2]string{{title, text}}, false)
		if err != nil {
			return err
		}
		return world().ask(ctx, data, ports.EPUBMediaType)
	})
	step(sc, `^a reader asks for the text of the book "([^"]+)", protected by DRM$`, func(ctx context.Context, file string) error {
		data, err := fakeBook(file, [][2]string{{"Sealed", "A chapter nobody may read."}}, true)
		if err != nil {
			return err
		}
		return world().ask(ctx, data, ports.EPUBMediaType)
	})
	step(sc, `^a reader asks for the text of "([^"]+)" while the gateway restarts during its conversion$`, func(ctx context.Context, name string) error {
		return readWhile(ctx, world(), toolkit, name, func(t *toolkitWorld, _ context.CancelFunc) error {
			return t.gw.restart()
		})
	})
	step(sc, `^a reader asks for the text of "([^"]+)" and gives up while the toolkit converts it$`, func(ctx context.Context, name string) error {
		return readWhile(ctx, world(), toolkit, name, func(_ *toolkitWorld, giveUp context.CancelFunc) error {
			giveUp()
			return nil
		})
	})
	step(sc, `^two readers wait for the text of "([^"]+)", the first being converted and the second queued$`, func(name string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		data, mediaType, err := testDocument(name)
		if err != nil {
			return err
		}
		r, err := world().toolkitDocumentRouter()
		if err != nil {
			return err
		}
		for range 2 {
			ctx, cancel := context.WithCancel(context.Background())
			t.background = append(t.background, cancel)
			go func() { _, _ = r.Extract(ctx, data, mediaType) }()
		}
		return eventually(func() error {
			if n := len(t.fake.received()); n != 1 {
				return fmt.Errorf("docling-serve received %d requests, want 1 converting", n)
			}
			if n := len(jobsIn(t, "queued")); n != 1 {
				return fmt.Errorf("%d jobs queued, want 1", n)
			}
			return nil
		})
	})
	step(sc, `^the text has the chapter "([^"]+)" reading "([^"]+)", produced by the module "([^"]+)"$`, func(title, text, id string) error {
		got, err := world().result()
		if err != nil {
			return err
		}
		if len(got.Chapters) != 1 || got.Chapters[0].Title != title || got.Chapters[0].Text != text {
			return fmt.Errorf("the chapters %+v, want %q reading %q", got.Chapters, title, text)
		}
		if got.Module != id {
			return fmt.Errorf("produced by %q, want %q", got.Module, id)
		}
		return nil
	})
	step(sc, `^the read fails as cancelled$`, func() error {
		w := world()
		if err := w.failure(); err != nil {
			return err
		}
		if !errors.Is(w.err, context.Canceled) {
			return fmt.Errorf("the read failed with %w, want cancelled", w.err)
		}
		return nil
	})

	// What the upstreams received.
	step(sc, `^the toolkit's docling-serve received (\d+) requests?$`, func(n int) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		if got := len(t.fake.received()); got != n {
			return fmt.Errorf("docling-serve received %d requests, want %d", got, n)
		}
		return nil
	})
	step(sc, `^pandoc-server converted "([^"]+)" once, from EPUB$`, func(file string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		if n, _, from := t.pandoc.counts(file); n != 1 || from != "epub" {
			return fmt.Errorf("pandoc-server converted %s %d times, from %q; want once, from epub", file, n, from)
		}
		return nil
	})

	// What the gateway received and keeps.
	step(sc, `^the gateway received ((?:"[^"]+"(?:, | and )?)+), in that order, without credential$`, func(list string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		var want []string
		for _, m := range quotedNames.FindAllStringSubmatch(list, -1) {
			want = append(want, m[1])
		}
		calls, err := after(t.calls(), revisionCall)
		if err != nil {
			return err
		}
		var got []string
		for _, c := range calls {
			if name := shortName(c.method); len(got) == 0 || got[len(got)-1] != name {
				got = append(got, name)
			}
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("the gateway received %v (repeats collapsed), want %v", got, want)
		}
		return withoutCredential(calls)
	})
	step(sc, `^the gateway received ((?:"[^"]+"(?:, | and )?)+), in that order, each carrying "([^"]+)"$`, func(list, auth string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		var want, got []string
		for _, m := range quotedNames.FindAllStringSubmatch(list, -1) {
			want = append(want, m[1])
		}
		calls, err := after(t.calls(), revisionCall)
		if err != nil {
			return err
		}
		for _, c := range calls {
			if a := c.md.Get("authorization"); len(a) != 1 || a[0] != auth {
				return fmt.Errorf("%s carried %q, want %q", c.method, a, auth)
			}
			if name := shortName(c.method); len(got) == 0 || got[len(got)-1] != name {
				got = append(got, name)
			}
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("the gateway received %v (repeats collapsed), want %v", got, want)
		}
		return nil
	})
	step(sc, `^the gateway received no call but its Toolkit\.Info$`, func() error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		calls, err := after(t.calls(), revisionCall)
		if err != nil {
			return err
		}
		if len(calls) != 0 {
			return fmt.Errorf("after its Toolkit.Info, the gateway received %d calls", len(calls))
		}
		return nil
	})
	step(sc, `^the toolkit at the toolkit's address is an old gateway of API revision (\d+)$`, func(revision uint32) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.old = startOldToolkit(revision)
		t.endpoint, t.down = ports.ToolkitSettings{URL: t.old.url}, true
		return nil
	})
	step(sc, `^the old gateway received no Uploads call$`, func() error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		if t.old == nil {
			return errors.New("no old gateway in the scenario")
		}
		calls := t.old.received()
		if len(calls) == 0 || methodName(calls[0].method) != revisionCall {
			return fmt.Errorf("the old gateway was not asked its revision first: %+v", calls)
		}
		for _, c := range calls {
			if strings.HasPrefix(shortName(c.method), "Uploads/") {
				return fmt.Errorf("the old gateway received %s", c.method)
			}
		}
		return nil
	})
	step(sc, `^the gateway received no call$`, func() error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		if calls := t.calls(); len(calls) != 0 {
			return fmt.Errorf("the gateway received %d calls", len(calls))
		}
		return nil
	})
	step(sc, `^the gateway received "([^"]+)" (once|\d+ times)$`, func(method, times string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		want := 1
		if times != "once" {
			_, _ = fmt.Sscanf(times, "%d times", &want)
		}
		return eventually(func() error {
			if got := countCalls(t.calls(), method); got != want {
				return fmt.Errorf("the gateway received %s %d times, want %d", method, got, want)
			}
			return nil
		})
	})
	step(sc, `^the gateway received "Uploads/Status" once, and each chunk once, in order$`, func() error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		calls := t.calls()
		if n := countCalls(calls, "Uploads/Status"); n != 1 {
			return fmt.Errorf("Uploads/Status received %d times, want once", n)
		}
		var offsets []uint64
		for _, c := range calls {
			if req, ok := c.req.(*toolkitpb.AppendRequest); ok {
				offsets = append(offsets, req.GetOffset())
			}
		}
		chunk := uint64(t.options.ChunkBytes) //nolint:gosec // a positive chunk size
		for i, o := range offsets {
			if o != uint64(i)*chunk { //nolint:gosec // a slice index
				return fmt.Errorf("the Appends began at %v, want each chunk once, in order", offsets)
			}
		}
		return nil
	})
	step(sc, `^the gateway keeps no upload$`, func() error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		return eventually(func() error { return noUpload(t) })
	})
	step(sc, `^the gateway keeps no job and no job event$`, func() error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		return eventually(func() error {
			if keys := append(t.jobs.keys("job:*"), t.jobs.keys("events:*")...); len(keys) != 0 {
				return fmt.Errorf("Redis keeps %v", keys)
			}
			return nil
		})
	})
	step(sc, `^the gateway holds the job canceled, and keeps no upload$`, func() error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		return eventually(func() error {
			if n := len(jobsIn(t, "canceled")); n != 1 {
				return fmt.Errorf("%d jobs canceled, want 1", n)
			}
			return noUpload(t)
		})
	})

	// The scenario's own calls.
	step(sc, `^"([^"]+)" is uploaded to the gateway$`, func(ctx context.Context, name string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		if raw.data, raw.mediaType, err = testDocument(name); err != nil {
			return err
		}
		conn, err := rawConn(t)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw.data)
		uploads := toolkitpb.NewUploadsClient(conn)
		begun, err := uploads.Begin(ctx, &toolkitpb.BeginRequest{Size: uint64(len(raw.data)), Sha256: sum[:], Purpose: toolkitpb.UploadPurpose_UPLOAD_PURPOSE_DOCUMENT})
		if err != nil {
			return fmt.Errorf("begin: %w", err)
		}
		raw.uploadID = begun.GetUploadId()
		done, err := uploads.Append(ctx, &toolkitpb.AppendRequest{UploadId: raw.uploadID, Chunk: raw.data})
		if err != nil || !done.GetComplete() {
			return fmt.Errorf("append: %v, %w", done, err)
		}
		raw.jobID = uuid.NewString()
		return nil
	})
	submit := func(ctx context.Context) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		conn, err := rawConn(t)
		if err != nil {
			return err
		}
		_, err = toolkitpb.NewDocumentsClient(conn).Submit(ctx, &toolkitpb.DocumentsSubmitRequest{
			JobId: raw.jobID, UploadId: raw.uploadID, MediaType: raw.mediaType,
		})
		return err
	}
	watch := func(ctx context.Context) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		conn, err := rawConn(t)
		if err != nil {
			return err
		}
		raw.outcome, err = watchToEnd(ctx, conn, raw.jobID)
		return err
	}
	step(sc, `^its job is submitted$`, submit)
	step(sc, `^its job is submitted twice, then watched to its end$`, func(ctx context.Context) error {
		for range 2 {
			if err := submit(ctx); err != nil {
				return err
			}
		}
		return watch(ctx)
	})
	step(sc, `^the job succeeded$`, func() error { return succeeded(raw.outcome) })
	step(sc, `^the job, watched by its owner, succeeded$`, func(ctx context.Context) error {
		if err := watch(ctx); err != nil {
			return err
		}
		return succeeded(raw.outcome)
	})
	step(sc, `^another identity asks the status of that upload$`, func(ctx context.Context) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		conn, err := rawConn(t)
		if err != nil {
			return err
		}
		_, err = toolkitpb.NewUploadsClient(conn).Status(intruder(ctx), &toolkitpb.StatusRequest{UploadId: raw.uploadID})
		raw.foreign = append(raw.foreign, err)
		return nil
	})
	step(sc, `^another identity watches, cancels and acknowledges that job$`, func(ctx context.Context) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		conn, err := rawConn(t)
		if err != nil {
			return err
		}
		jobs := toolkitpb.NewJobsClient(conn)
		_, err = watchToEnd(intruder(ctx), conn, raw.jobID)
		raw.foreign = append(raw.foreign, err)
		_, err = jobs.Cancel(intruder(ctx), &toolkitpb.CancelRequest{JobId: raw.jobID})
		raw.foreign = append(raw.foreign, err)
		_, err = jobs.Ack(intruder(ctx), &toolkitpb.AckRequest{JobId: raw.jobID})
		raw.foreign = append(raw.foreign, err)
		return nil
	})
	step(sc, `^each call of the other identity failed with NotFound$`, func() error {
		if len(raw.foreign) != 4 {
			return fmt.Errorf("%d calls of the other identity, want 4", len(raw.foreign))
		}
		for i, err := range raw.foreign {
			if status.Code(err) != codes.NotFound {
				return fmt.Errorf("call %d of the other identity: %w, want NotFound", i+1, err)
			}
		}
		return nil
	})
}

// testDocument is a test document and its detected media type.
func testDocument(name string) ([]byte, string, error) {
	data, err := os.ReadFile(filepath.Join(testDocuments, name))
	if err != nil {
		return nil, "", err
	}
	mediaType, _, ok := attachment.Detect(data)
	if !ok {
		return nil, "", fmt.Errorf("no media type detected for %s", name)
	}
	return data, mediaType, nil
}

// readWhile reads name in the background and, once docling-serve received
// its first request, does meanwhile; then waits for the read's end.
func readWhile(ctx context.Context, w *docWorld, toolkit func() (*toolkitWorld, error), name string,
	meanwhile func(t *toolkitWorld, giveUp context.CancelFunc) error,
) error {
	t, err := toolkit()
	if err != nil {
		return err
	}
	data, mediaType, err := testDocument(name)
	if err != nil {
		return err
	}
	readCtx, giveUp := context.WithTimeout(ctx, readTimeout)
	defer giveUp()
	done := make(chan error, 1)
	go func() { done <- w.ask(readCtx, data, mediaType) }()
	if err := eventually(func() error {
		if len(t.fake.received()) == 0 {
			return errors.New("docling-serve received no request")
		}
		return nil
	}); err != nil {
		return err
	}
	if err := meanwhile(t, giveUp); err != nil {
		return err
	}
	return <-done
}

// rawConn is a connection to the toolkit's gateway, started if needed.
func rawConn(t *toolkitWorld) (*grpc.ClientConn, error) {
	if err := t.gateway(); err != nil {
		return nil, err
	}
	conn, err := grpc.NewClient("passthrough:///"+t.gw.addr,
		grpc.WithContextDialer(gatewayDialer), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	t.background = append(t.background, func() { _ = conn.Close() })
	return conn, nil
}

// intruder is ctx calling as the other identity.
func intruder(ctx context.Context) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+intruderKey)
}

// watchToEnd watches the job until its outcome.
func watchToEnd(ctx context.Context, conn *grpc.ClientConn, jobID string) (*toolkitpb.WatchResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	stream, err := toolkitpb.NewJobsClient(conn).Watch(ctx, &toolkitpb.WatchRequest{JobId: jobID})
	if err != nil {
		return nil, err
	}
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the watch ended with no outcome")
		}
		if err != nil {
			return nil, err
		}
		if msg.GetProgress() == nil {
			return msg, nil
		}
	}
}

func succeeded(outcome *toolkitpb.WatchResponse) error {
	if outcome.GetDocument() == nil {
		return fmt.Errorf("the job's outcome is %v, want a document", outcome)
	}
	return nil
}

func countCalls(calls []gatewayCall, method string) int {
	n := 0
	for _, c := range calls {
		if shortName(c.method) == method {
			n++
		}
	}
	return n
}

// jobsIn are the jobs the gateway's Redis holds in state.
func jobsIn(t *toolkitWorld, state string) []string {
	var out []string
	for _, k := range t.jobs.keys("job:*") {
		if v, err := t.jobs.redis.Get(k); err == nil && strings.Contains(v, `"state":"`+state+`"`) {
			out = append(out, k)
		}
	}
	return out
}

// noUpload checks that neither Redis nor the upload folder keeps an upload.
func noUpload(t *toolkitWorld) error {
	files, err := t.jobs.uploads()
	if err != nil {
		return err
	}
	if keys := t.jobs.keys("upload:*"); len(files) != 0 || len(keys) != 0 {
		return fmt.Errorf("the gateway keeps the upload files %v and the sessions %v", files, keys)
	}
	return nil
}
