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

// overTheWire encodes and decodes message, as the gRPC transport does.
func overTheWire[Message proto.Message](t *testing.T, message Message) Message {
	t.Helper()
	raw, err := proto.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	out := message.ProtoReflect().New().Interface().(Message) //nolint:forcetypeassert // the same type
	if err := proto.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAQueryCrossesTheWireWhole(t *testing.T) {
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	query := ports.KnowledgeQuery{Text: "budget", Vector: []float32{0.5, -1}, Limit: 7, Filter: &ports.KnowledgeFilter{
		Clauses: []ports.KnowledgeClause{{
			Kind: ports.KnowledgeEmail, Refs: []string{"a", "b"}, ExceptRefs: []string{"c"}, Since: since,
			Meta: []ports.KnowledgeMatch{{Field: ports.KnowledgeFieldFolder, Values: []string{"INBOX", "Work"}, Not: true}},
		}, {Kind: ports.KnowledgeFile}},
		From: since, To: since.Add(time.Hour),
	}}
	if got := wire.QueryFromProto(overTheWire(t, wire.QueryToProto(query))); !reflect.DeepEqual(got, query) {
		t.Errorf("got %+v\nwant %+v", got, query)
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
	instant := time.Date(2026, 5, 6, 7, 8, 9, 0, paris)
	got := wire.TimeFromProto(wire.TimeToProto(instant))
	if !got.Equal(instant) || got.Location() != time.UTC {
		t.Errorf("%v came back as %v", instant, got)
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
	source := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}, Fingerprint: "f", Chunks: 2, IndexedAt: meta.Date}
	if got := wire.SourcesFromProto(wire.SourcesToProto([]ports.KnowledgeSource{source})); !reflect.DeepEqual(got, []ports.KnowledgeSource{source}) {
		t.Errorf("sources %+v", got)
	}
	received := wire.UpsertSourceFromProto(overTheWire(t, wire.UpsertSourceToProto(source)))
	if received.KnowledgeRef != source.KnowledgeRef || received.Fingerprint != "f" || received.Chunks != 0 || !received.IndexedAt.IsZero() {
		t.Errorf("an upsert source carries %+v", received)
	}
	hit := ports.KnowledgeHit{KnowledgeRef: source.KnowledgeRef, Chunk: 1, Text: "t", Meta: meta, Score: 0.25}
	if got := wire.HitsFromProto(wire.HitsToProto([]ports.KnowledgeHit{hit})); !reflect.DeepEqual(got, []ports.KnowledgeHit{hit}) {
		t.Errorf("hits %+v", got)
	}
	model := ports.EmbeddingModel{ID: "m", Dimensions: 8}
	if got := wire.ModelFromProto(wire.ModelToProto(model)); got != model || wire.ModelFromProto(nil) != (ports.EmbeddingModel{}) {
		t.Errorf("model %+v", got)
	}
}

// storeRoundTrip sends err through the wire as the index client receives it.
func storeRoundTrip(err error) error {
	return wire.FromStatus(context.Background(), ports.CapabilityVectorStore, wire.ToStatus(err).Err())
}

func TestTheIndexSentinelsSurviveTheWire(t *testing.T) {
	for _, testCase := range []struct {
		err  error
		code codes.Code
	}{
		{fmt.Errorf("qdrant: %w", ports.ErrKnowledgeModelMismatch), codes.FailedPrecondition},
		{fmt.Errorf("qdrant: %w", ports.ErrKnowledgeUnknownKind), codes.InvalidArgument},
		{errcode.Wrap(errcode.KnowledgeStoreUnreachable, fmt.Errorf("q: %w", ports.ErrKnowledgeStoreUnreachable)), codes.Unavailable},
		{errcode.Wrap(errcode.KnowledgeStoreUnauthorized, fmt.Errorf("q: %w", ports.ErrKnowledgeStoreUnauthorized)), codes.PermissionDenied},
	} {
		if got := wire.ToStatus(testCase.err).Code(); got != testCase.code {
			t.Errorf("%v: %s, want %s", testCase.err, got, testCase.code)
		}
		back := storeRoundTrip(testCase.err)
		for _, sentinel := range []error{ports.ErrKnowledgeModelMismatch, ports.ErrKnowledgeUnknownKind, ports.ErrKnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnauthorized} {
			if errors.Is(testCase.err, sentinel) != errors.Is(back, sentinel) {
				t.Errorf("%v came back as %v", testCase.err, back)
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
	for _, testCase := range []struct {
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
		got := wire.FromStatus(context.Background(), ports.CapabilityVectorStore, testCase.err)
		coded, ok := knowledge.StoreFailure(got)
		if !ok || coded.Code != testCase.code {
			t.Errorf("%s: %v, want %s", testCase.name, got, testCase.code)
		}
		if testCase.code == errcode.KnowledgeStoreNotHosted && coded.Params["id"] != ports.KleiaToolkit {
			t.Errorf("%s: params %v", testCase.name, coded.Params)
		}
	}
	if errors.Is(wire.FromStatus(context.Background(), ports.CapabilityEmbedding, status.Error(codes.Unimplemented, "x")), ports.ErrKnowledgeStoreUnreachable) {
		t.Error("the embeddings read a missing service as the store's")
	}
}
