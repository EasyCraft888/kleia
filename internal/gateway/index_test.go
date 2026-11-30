package gateway_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

const installation = gateway.Installation("6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b")

// fakeIndex is an index that records its writes.
type fakeIndex struct {
	collection string
	upserts    [][]ports.KnowledgeChunk
	sources    []ports.KnowledgeSource
	failWith   error
}

func (fake *fakeIndex) SetModel(context.Context, ports.EmbeddingModel) (bool, error) {
	return false, nil
}
func (fake *fakeIndex) Model(context.Context) (ports.EmbeddingModel, error) {
	return ports.EmbeddingModel{}, nil
}

func (fake *fakeIndex) Upsert(_ context.Context, source ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	if fake.failWith != nil {
		return fake.failWith
	}
	fake.sources = append(fake.sources, source)
	fake.upserts = append(fake.upserts, chunks)
	return nil
}

func (fake *fakeIndex) Search(context.Context, ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	return nil, nil
}
func (fake *fakeIndex) Forget(context.Context, ports.KnowledgeRef) error { return nil }
func (fake *fakeIndex) Sources(context.Context) ([]ports.KnowledgeSource, error) {
	return nil, nil
}
func (fake *fakeIndex) Check(context.Context) error { return nil }

// withIndex is a gateway whose Index upstream opens fakeIndexes, failing
// while fail is set.
func withIndex(fail *error) (*gateway.Gateway, *[]string) {
	var opened []string
	open := func(collection string) (gateway.Index, error) {
		if *fail != nil {
			return nil, *fail
		}
		opened = append(opened, collection)
		return &fakeIndex{collection: collection}, nil
	}
	return gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Index: open}}), &opened
}

func as(id gateway.Identity) context.Context {
	return gateway.WithIdentity(context.Background(), id)
}

func TestParseInstallationWantsACanonicalUUID(t *testing.T) {
	if got, err := gateway.ParseInstallation(string(installation)); err != nil || got != installation {
		t.Errorf("%q, %v", got, err)
	}
	for _, bad := range []string{"", "x", strings.ToUpper(string(installation)), "{" + string(installation) + "}",
		"6f1c2b3a4d5e4f608a7b9c0d1e2f3a4b", "6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4g", "6f1c2b3a_4d5e-4f60-8a7b-9c0d1e2f3a4b"} {
		_, err := gateway.ParseInstallation(bad)
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.KnowledgeStoreRejected || !errors.Is(err, gateway.ErrInvalidInstallation) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestCollectionForNamesIdentityAndInstallation(t *testing.T) {
	if got := gateway.CollectionFor("kleia", gateway.DefaultIdentity, installation); got != "kleia-"+string(installation) {
		t.Errorf("default: %s", got)
	}
	if got := gateway.CollectionFor("base", "alice", installation); got != "base-alice-"+string(installation) {
		t.Errorf("alice: %s", got)
	}
}

func TestIndexForCachesByIdentityAndInstallation(t *testing.T) {
	var fail error
	toolkitGateway, opened := withIndex(&fail)
	index, err := toolkitGateway.IndexFor(as(gateway.DefaultIdentity), installation)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := toolkitGateway.IndexFor(as(gateway.DefaultIdentity), installation)
	other, _ := toolkitGateway.IndexFor(as("alice"), installation)
	if index != again || index == other {
		t.Error("the cache does not follow (identity, installation)")
	}
	if want := []string{"kleia-" + string(installation), "kleia-alice-" + string(installation)}; !slices.Equal(*opened, want) {
		t.Errorf("opened %v, want %v", *opened, want)
	}
	if _, err := toolkitGateway.IndexFor(context.Background(), installation); !errors.Is(err, gateway.ErrUnauthenticated) {
		t.Errorf("no identity: %v", err)
	}
	if !slices.Contains(toolkitGateway.Info().Capabilities, ports.CapabilityVectorStore) {
		t.Errorf("capabilities %v", toolkitGateway.Info().Capabilities)
	}
}

func TestIndexForDoesNotKeepAFailure(t *testing.T) {
	fail := errors.New("bad address")
	toolkitGateway, opened := withIndex(&fail)
	other := gateway.Installation("00000000-0000-4000-8000-000000000000")
	if _, err := toolkitGateway.IndexFor(as(gateway.DefaultIdentity), other); !errors.Is(err, fail) {
		t.Fatalf("%v", err)
	}
	fail = nil
	if _, err := toolkitGateway.IndexFor(as(gateway.DefaultIdentity), other); err != nil || len(*opened) != 1 {
		t.Errorf("after a failure: %v, opened %v", err, *opened)
	}
}

func TestNoIndexUpstreamIsNotConfigured(t *testing.T) {
	toolkitGateway := gateway.New(gateway.Dependencies{})
	_, err := toolkitGateway.IndexFor(as(gateway.DefaultIdentity), installation)
	if coded, ok := errcode.As(err); !ok || !errors.Is(err, gateway.ErrNotConfigured) || coded.Params["capability"] != "vector_store" {
		t.Errorf("%v", err)
	}
	if _, err := toolkitGateway.BeginUpsert(as(gateway.DefaultIdentity), installation); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("upsert: %v", err)
	}
	if slices.Contains(toolkitGateway.Info().Capabilities, ports.CapabilityVectorStore) {
		t.Error("an index offered without upstream")
	}
}

func rejectedErr(t *testing.T, what string, err error) {
	t.Helper()
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.KnowledgeStoreRejected {
		t.Errorf("%s: %v", what, err)
	}
}

func TestAnUpsertWritesOnceAtItsEnd(t *testing.T) {
	var opened []*fakeIndex
	toolkitGateway := gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Index: func(collection string) (gateway.Index, error) {
		fake := &fakeIndex{collection: collection}
		opened = append(opened, fake)
		return fake, nil
	}}})
	ctx := as(gateway.DefaultIdentity)
	upsert, err := toolkitGateway.BeginUpsert(ctx, installation)
	if err != nil {
		t.Fatal(err)
	}
	source := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}, Fingerprint: "f"}
	if err := upsert.Source(source); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"a", "b"} {
		if err := upsert.Chunks([]ports.KnowledgeChunk{{Text: text}}, 10); err != nil {
			t.Fatal(err)
		}
	}
	if len(opened[0].upserts) != 0 {
		t.Fatal("written before the end")
	}
	if err := upsert.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if fake := opened[0]; len(fake.upserts) != 1 || len(fake.upserts[0]) != 2 || fake.upserts[0][1].Text != "b" || fake.sources[0] != source {
		t.Errorf("written %+v", fake)
	}
}

func TestAnUpsertStreamsRules(t *testing.T) {
	toolkitGateway, _ := withIndex(new(error))
	ctx := as(gateway.DefaultIdentity)
	source := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}}

	upsert, _ := toolkitGateway.BeginUpsert(ctx, installation)
	rejectedErr(t, "chunks first", upsert.Chunks(nil, 1))
	rejectedErr(t, "no source", upsert.Commit(ctx))

	upsert, _ = toolkitGateway.BeginUpsert(ctx, installation)
	_ = upsert.Source(source)
	rejectedErr(t, "a second source", upsert.Source(source))
	rejectedErr(t, "a batch too large", upsert.Chunks(nil, gateway.MaxUpsertBatchBytes+1))
	for range gateway.MaxUpsertBytes / gateway.MaxUpsertBatchBytes {
		if err := upsert.Chunks(nil, gateway.MaxUpsertBatchBytes); err != nil {
			t.Fatal(err)
		}
	}
	rejectedErr(t, "over the total", upsert.Chunks(nil, 1))

	failing := errors.New("store down")
	toolkitGateway = gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Index: func(string) (gateway.Index, error) {
		return &fakeIndex{failWith: failing}, nil
	}}})
	upsert, _ = toolkitGateway.BeginUpsert(ctx, installation)
	_ = upsert.Source(source)
	if err := upsert.Commit(ctx); !errors.Is(err, failing) {
		t.Errorf("a failed write: %v", err)
	}
}
