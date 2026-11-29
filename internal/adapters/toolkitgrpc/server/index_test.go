package server_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

const inst = "6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b"

// recordingIndex records what the gateway asks of it.
type recordingIndex struct {
	mu         sync.Mutex
	collection string
	calls      []string
	chunks     []ports.KnowledgeChunk
	fail       error
}

func (r *recordingIndex) record(call string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call)
	return r.fail
}

func (r *recordingIndex) SetModel(context.Context, ports.EmbeddingModel) (bool, error) {
	return true, r.record("set model")
}

func (r *recordingIndex) Model(context.Context) (ports.EmbeddingModel, error) {
	return ports.EmbeddingModel{ID: "m", Dimensions: 4}, r.record("model")
}

func (r *recordingIndex) Upsert(_ context.Context, _ ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	r.mu.Lock()
	r.chunks = chunks
	r.mu.Unlock()
	return r.record("upsert")
}

func (r *recordingIndex) Search(context.Context, ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	return []ports.KnowledgeHit{{Text: "hit"}}, r.record("search")
}

func (r *recordingIndex) Forget(context.Context, ports.KnowledgeRef) error { return r.record("forget") }

func (r *recordingIndex) Sources(context.Context) ([]ports.KnowledgeSource, error) {
	return []ports.KnowledgeSource{{Chunks: 2}}, r.record("sources")
}

func (r *recordingIndex) Check(context.Context) error { return r.record("check") }

func (r *recordingIndex) recorded() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

func indexClient(t *testing.T, x *recordingIndex) toolkitpb.IndexClient {
	t.Helper()
	up := gateway.Upstreams{Index: func(c string) (gateway.Index, error) {
		x.collection = c
		return x, nil
	}}
	return toolkitpb.NewIndexClient(serve(t, up, gateway.SingleKey("")))
}

func installed(id ...string) context.Context {
	ctx := context.Background()
	for _, v := range id {
		ctx = metadata.AppendToOutgoingContext(ctx, "kleia-installation", v)
	}
	return ctx
}

func rejected(t *testing.T, what string, err error) {
	t.Helper()
	got := wire.FromStatus(context.Background(), ports.CapabilityVectorStore, err)
	if c, ok := errcode.As(got); status.Code(err) != codes.InvalidArgument || !ok || c.Code != errcode.KnowledgeStoreRejected {
		t.Errorf("%s: %v", what, err)
	}
}

func TestEveryIndexCallReachesTheCallersIndex(t *testing.T) {
	x := &recordingIndex{}
	c := indexClient(t, x)
	ctx := installed(inst)
	if r, err := c.SetModel(ctx, &toolkitpb.IndexSetModelRequest{Model: &toolkitpb.EmbeddingModel{Id: "m", Dimensions: 4}}); err != nil || !r.GetRebuild() {
		t.Errorf("set model: %v, %v", r, err)
	}
	if r, err := c.Model(ctx, &toolkitpb.IndexModelRequest{}); err != nil || r.GetModel().GetId() != "m" {
		t.Errorf("model: %v, %v", r, err)
	}
	if r, err := c.Search(ctx, &toolkitpb.IndexSearchRequest{Query: &toolkitpb.KnowledgeQuery{Text: "x"}}); err != nil || len(r.GetHits()) != 1 {
		t.Errorf("search: %v, %v", r, err)
	}
	if _, err := c.Forget(ctx, &toolkitpb.IndexForgetRequest{Ref: &toolkitpb.KnowledgeRef{Kind: "file", Ref: "/a"}}); err != nil {
		t.Errorf("forget: %v", err)
	}
	if r, err := c.Sources(ctx, &toolkitpb.IndexSourcesRequest{}); err != nil || r.GetSources()[0].GetChunks() != 2 {
		t.Errorf("sources: %v, %v", r, err)
	}
	if _, err := c.Check(ctx, &toolkitpb.IndexCheckRequest{}); err != nil {
		t.Errorf("check: %v", err)
	}
	if x.collection != "kleia-"+inst {
		t.Errorf("collection %q", x.collection)
	}
	if got := x.recorded(); len(got) != 6 {
		t.Errorf("calls %v", got)
	}
}

func TestAnIndexFailureTravelsAsTheStores(t *testing.T) {
	x := &recordingIndex{fail: errors.Join(errors.New("qdrant said no"), ports.ErrKnowledgeModelMismatch)}
	c := indexClient(t, x)
	ctx := installed(inst)
	for name, call := range map[string]func() error{
		"set model": func() error { _, err := c.SetModel(ctx, &toolkitpb.IndexSetModelRequest{}); return err },
		"model":     func() error { _, err := c.Model(ctx, &toolkitpb.IndexModelRequest{}); return err },
		"search":    func() error { _, err := c.Search(ctx, &toolkitpb.IndexSearchRequest{}); return err },
		"forget":    func() error { _, err := c.Forget(ctx, &toolkitpb.IndexForgetRequest{}); return err },
		"sources":   func() error { _, err := c.Sources(ctx, &toolkitpb.IndexSourcesRequest{}); return err },
		"check":     func() error { _, err := c.Check(ctx, &toolkitpb.IndexCheckRequest{}); return err },
	} {
		err := call()
		if !errors.Is(wire.FromStatus(context.Background(), ports.CapabilityVectorStore, err), ports.ErrKnowledgeModelMismatch) || status.Code(err) != codes.FailedPrecondition {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnIndexCallNeedsOneCanonicalInstallation(t *testing.T) {
	x := &recordingIndex{}
	c := indexClient(t, x)
	for name, ctx := range map[string]context.Context{
		"none":          installed(),
		"two":           installed(inst, inst),
		"not canonical": installed("NOT-A-UUID"),
	} {
		_, err := c.Sources(ctx, &toolkitpb.IndexSourcesRequest{})
		rejected(t, name, err)
		stream, err := c.Upsert(ctx)
		if err == nil {
			_, err = stream.CloseAndRecv()
		}
		rejected(t, name+" upsert", err)
	}
	if got := x.recorded(); len(got) != 0 {
		t.Errorf("the index was called: %v", got)
	}
}

func TestNoIndexUpstreamIsUnimplemented(t *testing.T) {
	c := toolkitpb.NewIndexClient(serve(t, gateway.Upstreams{}, gateway.SingleKey("")))
	_, err := c.Check(installed(inst), &toolkitpb.IndexCheckRequest{})
	got := wire.FromStatus(context.Background(), ports.CapabilityVectorStore, err)
	if co, ok := errcode.As(got); status.Code(err) != codes.Unimplemented || !ok || co.Code != errcode.KnowledgeStoreNotHosted {
		t.Errorf("%v", err)
	}
	stream, err := c.Upsert(installed(inst))
	if err == nil {
		_, err = stream.CloseAndRecv()
	}
	if status.Code(err) != codes.Unimplemented {
		t.Errorf("upsert: %v", err)
	}
}

func source() *toolkitpb.IndexUpsertRequest {
	return &toolkitpb.IndexUpsertRequest{Part: &toolkitpb.IndexUpsertRequest_Source{Source: &toolkitpb.UpsertSource{
		Ref: &toolkitpb.KnowledgeRef{Kind: "file", Ref: "/a"}, Fingerprint: "f",
	}}}
}

func batch(texts ...string) *toolkitpb.IndexUpsertRequest {
	b := &toolkitpb.ChunkBatch{}
	for _, t := range texts {
		b.Chunks = append(b.Chunks, &toolkitpb.KnowledgeChunk{Text: t, Vector: []float32{1}})
	}
	return &toolkitpb.IndexUpsertRequest{Part: &toolkitpb.IndexUpsertRequest_Chunks{Chunks: b}}
}

func TestAnUpsertStreamIsWrittenOnceAtItsEnd(t *testing.T) {
	x := &recordingIndex{}
	c := indexClient(t, x)
	stream, err := c.Upsert(installed(inst))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []*toolkitpb.IndexUpsertRequest{source(), batch("a", "b"), batch("c")} {
		if err := stream.Send(part); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := stream.CloseAndRecv(); err != nil {
		t.Fatal(err)
	}
	if got := x.recorded(); len(got) != 1 || len(x.chunks) != 3 || x.chunks[2].Text != "c" {
		t.Errorf("calls %v, chunks %+v", got, x.chunks)
	}
}

func TestAnUpsertStreamOutOfOrderIsRefused(t *testing.T) {
	x := &recordingIndex{}
	c := indexClient(t, x)
	for name, parts := range map[string][]*toolkitpb.IndexUpsertRequest{
		"no source":       {batch("a")},
		"two sources":     {source(), source()},
		"an empty part":   {source(), {}},
		"nothing at all":  {},
		"chunks then src": {batch("a"), source()},
	} {
		stream, err := c.Upsert(installed(inst))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range parts {
			if err := stream.Send(p); err != nil {
				break
			}
		}
		_, err = stream.CloseAndRecv()
		rejected(t, name, err)
	}
	if got := x.recorded(); len(got) != 0 {
		t.Errorf("written: %v", got)
	}
}

func TestABrokenUpsertStreamWritesNothing(t *testing.T) {
	x := &recordingIndex{}
	c := indexClient(t, x)
	ctx, cancel := context.WithCancel(installed(inst))
	stream, err := c.Upsert(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(source()); err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(batch("a")); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := stream.CloseAndRecv(); status.Code(err) != codes.Canceled {
		t.Errorf("cancelled: %v", err)
	}
	// A later call proves the server is done with the stream.
	if _, err := c.Check(installed(inst), &toolkitpb.IndexCheckRequest{}); err != nil {
		t.Fatal(err)
	}
	for _, call := range x.recorded() {
		if call == "upsert" {
			t.Error("a broken stream was written")
		}
	}
}

func TestIndexCallsAreLoggedWithoutInstallationNorCollection(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	x := &recordingIndex{}
	c := indexClient(t, x)
	if _, err := c.Search(installed(inst), &toolkitpb.IndexSearchRequest{Query: &toolkitpb.KnowledgeQuery{Text: "confidential budget"}}); err != nil {
		t.Fatal(err)
	}
	stream, err := c.Upsert(installed(inst))
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Send(source())
	_ = stream.Send(batch("secret passage"))
	if _, err := stream.CloseAndRecv(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, `"method":"/kleia.toolkit.v1.Index/Search"`) || !strings.Contains(out, `"identity":"default"`) {
		t.Errorf("log %s", out)
	}
	for _, leak := range []string{inst, "kleia-", "confidential", "secret", "/a"} {
		if strings.Contains(out, leak) {
			t.Errorf("the log holds %q: %s", leak, out)
		}
	}
}
