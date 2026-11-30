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

const installationID = "6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b"

// recordingIndex records what the gateway asks of it.
type recordingIndex struct {
	mu         sync.Mutex
	collection string
	calls      []string
	chunks     []ports.KnowledgeChunk
	fail       error
}

func (recording *recordingIndex) record(call string) error {
	recording.mu.Lock()
	defer recording.mu.Unlock()
	recording.calls = append(recording.calls, call)
	return recording.fail
}

func (recording *recordingIndex) SetModel(context.Context, ports.EmbeddingModel) (bool, error) {
	return true, recording.record("set model")
}

func (recording *recordingIndex) Model(context.Context) (ports.EmbeddingModel, error) {
	return ports.EmbeddingModel{ID: "m", Dimensions: 4}, recording.record("model")
}

func (recording *recordingIndex) Upsert(_ context.Context, _ ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	recording.mu.Lock()
	recording.chunks = chunks
	recording.mu.Unlock()
	return recording.record("upsert")
}

func (recording *recordingIndex) Search(context.Context, ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	return []ports.KnowledgeHit{{Text: "hit"}}, recording.record("search")
}

func (recording *recordingIndex) Forget(context.Context, ports.KnowledgeRef) error {
	return recording.record("forget")
}

func (recording *recordingIndex) Sources(context.Context) ([]ports.KnowledgeSource, error) {
	return []ports.KnowledgeSource{{Chunks: 2}}, recording.record("sources")
}

func (recording *recordingIndex) Check(context.Context) error { return recording.record("check") }

func (recording *recordingIndex) recorded() []string {
	recording.mu.Lock()
	defer recording.mu.Unlock()
	return append([]string(nil), recording.calls...)
}

func indexClient(t *testing.T, recording *recordingIndex) toolkitpb.IndexClient {
	t.Helper()
	upstreams := gateway.Upstreams{Index: func(caller string) (gateway.Index, error) {
		recording.collection = caller
		return recording, nil
	}}
	return toolkitpb.NewIndexClient(serve(t, upstreams, gateway.SingleKey("")))
}

func installed(id ...string) context.Context {
	ctx := context.Background()
	for _, character := range id {
		ctx = metadata.AppendToOutgoingContext(ctx, "kleia-installation", character)
	}
	return ctx
}

func rejected(t *testing.T, what string, err error) {
	t.Helper()
	got := wire.FromStatus(context.Background(), ports.CapabilityVectorStore, err)
	if coded, ok := errcode.As(got); status.Code(err) != codes.InvalidArgument || !ok || coded.Code != errcode.KnowledgeStoreRejected {
		t.Errorf("%s: %v", what, err)
	}
}

func TestEveryIndexCallReachesTheCallersIndex(t *testing.T) {
	recording := &recordingIndex{}
	client := indexClient(t, recording)
	ctx := installed(installationID)
	if response, err := client.SetModel(ctx, &toolkitpb.IndexSetModelRequest{Model: &toolkitpb.EmbeddingModel{Id: "m", Dimensions: 4}}); err != nil || !response.GetRebuild() {
		t.Errorf("set model: %v, %v", response, err)
	}
	if response, err := client.Model(ctx, &toolkitpb.IndexModelRequest{}); err != nil || response.GetModel().GetId() != "m" {
		t.Errorf("model: %v, %v", response, err)
	}
	if response, err := client.Search(ctx, &toolkitpb.IndexSearchRequest{Query: &toolkitpb.KnowledgeQuery{Text: "x"}}); err != nil || len(response.GetHits()) != 1 {
		t.Errorf("search: %v, %v", response, err)
	}
	if _, err := client.Forget(ctx, &toolkitpb.IndexForgetRequest{Ref: &toolkitpb.KnowledgeRef{Kind: "file", Ref: "/a"}}); err != nil {
		t.Errorf("forget: %v", err)
	}
	if response, err := client.Sources(ctx, &toolkitpb.IndexSourcesRequest{}); err != nil || response.GetSources()[0].GetChunks() != 2 {
		t.Errorf("sources: %v, %v", response, err)
	}
	if _, err := client.Check(ctx, &toolkitpb.IndexCheckRequest{}); err != nil {
		t.Errorf("check: %v", err)
	}
	if recording.collection != "kleia-"+installationID {
		t.Errorf("collection %q", recording.collection)
	}
	if got := recording.recorded(); len(got) != 6 {
		t.Errorf("calls %v", got)
	}
}

func TestAnIndexFailureTravelsAsTheStores(t *testing.T) {
	recording := &recordingIndex{fail: errors.Join(errors.New("qdrant said no"), ports.ErrKnowledgeModelMismatch)}
	client := indexClient(t, recording)
	ctx := installed(installationID)
	for name, call := range map[string]func() error{
		"set model": func() error { _, err := client.SetModel(ctx, &toolkitpb.IndexSetModelRequest{}); return err },
		"model":     func() error { _, err := client.Model(ctx, &toolkitpb.IndexModelRequest{}); return err },
		"search":    func() error { _, err := client.Search(ctx, &toolkitpb.IndexSearchRequest{}); return err },
		"forget":    func() error { _, err := client.Forget(ctx, &toolkitpb.IndexForgetRequest{}); return err },
		"sources":   func() error { _, err := client.Sources(ctx, &toolkitpb.IndexSourcesRequest{}); return err },
		"check":     func() error { _, err := client.Check(ctx, &toolkitpb.IndexCheckRequest{}); return err },
	} {
		err := call()
		if !errors.Is(wire.FromStatus(context.Background(), ports.CapabilityVectorStore, err), ports.ErrKnowledgeModelMismatch) || status.Code(err) != codes.FailedPrecondition {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnIndexCallNeedsOneCanonicalInstallation(t *testing.T) {
	recording := &recordingIndex{}
	client := indexClient(t, recording)
	for name, ctx := range map[string]context.Context{
		"none":          installed(),
		"two":           installed(installationID, installationID),
		"not canonical": installed("NOT-A-UUID"),
	} {
		_, err := client.Sources(ctx, &toolkitpb.IndexSourcesRequest{})
		rejected(t, name, err)
		stream, err := client.Upsert(ctx)
		if err == nil {
			_, err = stream.CloseAndRecv()
		}
		rejected(t, name+" upsert", err)
	}
	if got := recording.recorded(); len(got) != 0 {
		t.Errorf("the index was called: %v", got)
	}
}

func TestNoIndexUpstreamIsUnimplemented(t *testing.T) {
	client := toolkitpb.NewIndexClient(serve(t, gateway.Upstreams{}, gateway.SingleKey("")))
	_, err := client.Check(installed(installationID), &toolkitpb.IndexCheckRequest{})
	got := wire.FromStatus(context.Background(), ports.CapabilityVectorStore, err)
	if coded, ok := errcode.As(got); status.Code(err) != codes.Unimplemented || !ok || coded.Code != errcode.KnowledgeStoreNotHosted {
		t.Errorf("%v", err)
	}
	stream, err := client.Upsert(installed(installationID))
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
	batch := &toolkitpb.ChunkBatch{}
	for _, text := range texts {
		batch.Chunks = append(batch.Chunks, &toolkitpb.KnowledgeChunk{Text: text, Vector: []float32{1}})
	}
	return &toolkitpb.IndexUpsertRequest{Part: &toolkitpb.IndexUpsertRequest_Chunks{Chunks: batch}}
}

func TestAnUpsertStreamIsWrittenOnceAtItsEnd(t *testing.T) {
	recording := &recordingIndex{}
	client := indexClient(t, recording)
	stream, err := client.Upsert(installed(installationID))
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
	if got := recording.recorded(); len(got) != 1 || len(recording.chunks) != 3 || recording.chunks[2].Text != "c" {
		t.Errorf("calls %v, chunks %+v", got, recording.chunks)
	}
}

func TestAnUpsertStreamOutOfOrderIsRefused(t *testing.T) {
	recording := &recordingIndex{}
	client := indexClient(t, recording)
	for name, parts := range map[string][]*toolkitpb.IndexUpsertRequest{
		"no source":       {batch("a")},
		"two sources":     {source(), source()},
		"an empty part":   {source(), {}},
		"nothing at all":  {},
		"chunks then src": {batch("a"), source()},
	} {
		stream, err := client.Upsert(installed(installationID))
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range parts {
			if err := stream.Send(part); err != nil {
				break
			}
		}
		_, err = stream.CloseAndRecv()
		rejected(t, name, err)
	}
	if got := recording.recorded(); len(got) != 0 {
		t.Errorf("written: %v", got)
	}
}

func TestABrokenUpsertStreamWritesNothing(t *testing.T) {
	recording := &recordingIndex{}
	client := indexClient(t, recording)
	ctx, cancel := context.WithCancel(installed(installationID))
	stream, err := client.Upsert(ctx)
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
	if _, err := client.Check(installed(installationID), &toolkitpb.IndexCheckRequest{}); err != nil {
		t.Fatal(err)
	}
	for _, call := range recording.recorded() {
		if call == "upsert" {
			t.Error("a broken stream was written")
		}
	}
}

func TestIndexCallsAreLoggedWithoutInstallationNorCollection(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	recording := &recordingIndex{}
	client := indexClient(t, recording)
	if _, err := client.Search(installed(installationID), &toolkitpb.IndexSearchRequest{Query: &toolkitpb.KnowledgeQuery{Text: "confidential budget"}}); err != nil {
		t.Fatal(err)
	}
	stream, err := client.Upsert(installed(installationID))
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Send(source())
	_ = stream.Send(batch("secret passage"))
	if _, err := stream.CloseAndRecv(); err != nil {
		t.Fatal(err)
	}
	out := logs.String()
	if !strings.Contains(out, `"method":"/kleia.toolkit.v1.Index/Search"`) || !strings.Contains(out, `"identity":"default"`) {
		t.Errorf("log %s", out)
	}
	for _, leak := range []string{installationID, "kleia-", "confidential", "secret", "/a"} {
		if strings.Contains(out, leak) {
			t.Errorf("the log holds %q: %s", leak, out)
		}
	}
}
