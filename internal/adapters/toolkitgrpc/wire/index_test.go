package wire_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// overTheWire encodes and decodes m, as the gRPC transport does.
func overTheWire[M proto.Message](t *testing.T, m M) M {
	t.Helper()
	raw, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	out := m.ProtoReflect().New().Interface().(M) //nolint:forcetypeassert // the same type
	if err := proto.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAQueryCrossesTheWireWhole(t *testing.T) {
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	q := ports.KnowledgeQuery{Text: "budget", Vector: []float32{0.5, -1}, Limit: 7, Filter: &ports.KnowledgeFilter{
		Clauses: []ports.KnowledgeClause{{
			Kind: ports.KnowledgeEmail, Refs: []string{"a", "b"}, ExceptRefs: []string{"c"}, Since: since,
			Meta: []ports.KnowledgeMatch{{Field: ports.KnowledgeFieldFolder, Values: []string{"INBOX", "Work"}, Not: true}},
		}, {Kind: ports.KnowledgeFile}},
		From: since, To: since.Add(time.Hour),
	}}
	if got := wire.QueryFromProto(overTheWire(t, wire.QueryToProto(q))); !reflect.DeepEqual(got, q) {
		t.Errorf("got %+v\nwant %+v", got, q)
	}
}

func TestAFilterKeepsItsPresence(t *testing.T) {
	whole := wire.QueryFromProto(overTheWire(t, wire.QueryToProto(ports.KnowledgeQuery{Text: "x"})))
	if whole.Filter != nil {
		t.Errorf("no filter came back as %+v", whole.Filter)
	}
	none := wire.QueryFromProto(overTheWire(t, wire.QueryToProto(ports.KnowledgeQuery{Text: "x", Filter: &ports.KnowledgeFilter{}})))
	if none.Filter == nil || len(none.Filter.Clauses) != 0 || !none.Filter.From.IsZero() || !none.Filter.To.IsZero() {
		t.Errorf("a filter with no clause came back as %+v", none.Filter)
	}
}

func TestAZeroTimeIsUnsetAndTimesComeBackInUTC(t *testing.T) {
	if wire.TimeToProto(time.Time{}) != nil || !wire.TimeFromProto(nil).IsZero() {
		t.Error("a zero time is not an unset timestamp")
	}
	paris := time.FixedZone("Paris", 3600)
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, paris)
	got := wire.TimeFromProto(wire.TimeToProto(at))
	if !got.Equal(at) || got.Location() != time.UTC {
		t.Errorf("%v came back as %v", at, got)
	}
}

func TestChunksSourcesAndHitsCrossTheWire(t *testing.T) {
	meta := ports.KnowledgeMeta{
		Account: "me", Folders: []string{"INBOX", "Work"}, Sender: "a@b.c", SenderDomain: "b.c",
		Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Page: 3, Chapter: "One", Project: "p",
	}
	chunk := ports.KnowledgeChunk{Text: "t", Vector: []float32{1, 2}, Meta: meta}
	if got := wire.ChunksFromProto([]*toolkitpb.KnowledgeChunk{overTheWire(t, wire.ChunkToProto(chunk))}); !reflect.DeepEqual(got, []ports.KnowledgeChunk{chunk}) {
		t.Errorf("chunk %+v", got)
	}
	if got := wire.MetaFromProto(overTheWire(t, wire.MetaToProto(ports.KnowledgeMeta{}))); !reflect.DeepEqual(got, ports.KnowledgeMeta{}) {
		t.Errorf("empty meta %+v", got)
	}
	src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}, Fingerprint: "f", Chunks: 2, IndexedAt: meta.Date}
	if got := wire.SourcesFromProto(wire.SourcesToProto([]ports.KnowledgeSource{src})); !reflect.DeepEqual(got, []ports.KnowledgeSource{src}) {
		t.Errorf("sources %+v", got)
	}
	up := wire.UpsertSourceFromProto(overTheWire(t, wire.UpsertSourceToProto(src)))
	if up.KnowledgeRef != src.KnowledgeRef || up.Fingerprint != "f" || up.Chunks != 0 || !up.IndexedAt.IsZero() {
		t.Errorf("an upsert source carries %+v", up)
	}
	hit := ports.KnowledgeHit{KnowledgeRef: src.KnowledgeRef, Chunk: 1, Text: "t", Meta: meta, Score: 0.25}
	if got := wire.HitsFromProto(wire.HitsToProto([]ports.KnowledgeHit{hit})); !reflect.DeepEqual(got, []ports.KnowledgeHit{hit}) {
		t.Errorf("hits %+v", got)
	}
	m := ports.EmbeddingModel{ID: "m", Dimensions: 8}
	if got := wire.ModelFromProto(wire.ModelToProto(m)); got != m || wire.ModelFromProto(nil) != (ports.EmbeddingModel{}) {
		t.Errorf("model %+v", got)
	}
}

// storeRoundTrip sends err through the wire as the index client receives it.
func storeRoundTrip(err error) error {
	return wire.FromStatus(context.Background(), ports.CapabilityVectorStore, wire.ToStatus(err).Err())
}

func TestTheIndexSentinelsSurviveTheWire(t *testing.T) {
	for _, c := range []struct {
		err  error
		code codes.Code
	}{
		{fmt.Errorf("qdrant: %w", ports.ErrKnowledgeModelMismatch), codes.FailedPrecondition},
		{fmt.Errorf("qdrant: %w", ports.ErrKnowledgeUnknownKind), codes.InvalidArgument},
		{errcode.Wrap(errcode.KnowledgeStoreUnreachable, fmt.Errorf("q: %w", ports.ErrKnowledgeStoreUnreachable)), codes.Unavailable},
		{errcode.Wrap(errcode.KnowledgeStoreUnauthorized, fmt.Errorf("q: %w", ports.ErrKnowledgeStoreUnauthorized)), codes.PermissionDenied},
	} {
		if got := wire.ToStatus(c.err).Code(); got != c.code {
			t.Errorf("%v: %s, want %s", c.err, got, c.code)
		}
		back := storeRoundTrip(c.err)
		for _, s := range []error{ports.ErrKnowledgeModelMismatch, ports.ErrKnowledgeUnknownKind, ports.ErrKnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnauthorized} {
			if errors.Is(c.err, s) != errors.Is(back, s) {
				t.Errorf("%v came back as %v", c.err, back)
			}
		}
	}
	for _, code := range []errcode.Code{errcode.KnowledgeStoreRejected, errcode.KnowledgeStoreForeignCollection} {
		back := storeRoundTrip(errcode.Wrap(code, errors.New("upstream text"), "collection", "kleia-x"))
		got, ok := knowledge.StoreFailure(back)
		if !ok || got.Code != code {
			t.Errorf("%s came back as %v", code, back)
		}
	}
}

func TestAStoreFailureIsAlwaysTheStores(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		code errcode.Code
	}{
		{"a gateway with no index", wire.ToStatus(fmt.Errorf("g: %w", errcode.Wrap(errcode.SettingsProviderUnsupported, gateway.ErrNotConfigured))).Err(), errcode.KnowledgeStoreNotHosted},
		{"an older gateway", status.Error(codes.Unimplemented, "unknown service kleia.toolkit.v1.Index"), errcode.KnowledgeStoreNotHosted},
		{"the gateway's key refused", status.Error(codes.Unauthenticated, "no"), errcode.SettingsProviderUnauthorized},
		{"a transport failure", status.Error(codes.Unavailable, "connection refused"), errcode.KnowledgeStoreUnreachable},
		{"not a status", errors.New("dial"), errcode.KnowledgeStoreUnreachable},
		{"past its deadline", status.Error(codes.DeadlineExceeded, "late"), errcode.KnowledgeStoreUnreachable},
	} {
		got := wire.FromStatus(context.Background(), ports.CapabilityVectorStore, c.err)
		coded, ok := knowledge.StoreFailure(got)
		if !ok || coded.Code != c.code {
			t.Errorf("%s: %v, want %s", c.name, got, c.code)
		}
		if c.code == errcode.KnowledgeStoreNotHosted && coded.Params["id"] != ports.KleiaToolkit {
			t.Errorf("%s: params %v", c.name, coded.Params)
		}
	}
	if errors.Is(wire.FromStatus(context.Background(), ports.CapabilityEmbedding, status.Error(codes.Unimplemented, "x")), ports.ErrKnowledgeStoreUnreachable) {
		t.Error("the embeddings read a missing service as the store's")
	}
}
