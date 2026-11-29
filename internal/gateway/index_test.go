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

const inst = gateway.Installation("6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b")

// fakeIndex is an index that records its writes.
type fakeIndex struct {
	collection string
	upserts    [][]ports.KnowledgeChunk
	srcs       []ports.KnowledgeSource
	failWith   error
}

func (f *fakeIndex) SetModel(context.Context, ports.EmbeddingModel) (bool, error) { return false, nil }
func (f *fakeIndex) Model(context.Context) (ports.EmbeddingModel, error) {
	return ports.EmbeddingModel{}, nil
}

func (f *fakeIndex) Upsert(_ context.Context, src ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	if f.failWith != nil {
		return f.failWith
	}
	f.srcs = append(f.srcs, src)
	f.upserts = append(f.upserts, chunks)
	return nil
}

func (f *fakeIndex) Search(context.Context, ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	return nil, nil
}
func (f *fakeIndex) Forget(context.Context, ports.KnowledgeRef) error { return nil }
func (f *fakeIndex) Sources(context.Context) ([]ports.KnowledgeSource, error) {
	return nil, nil
}
func (f *fakeIndex) Check(context.Context) error { return nil }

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
	return gateway.New(gateway.Deps{Upstreams: gateway.Upstreams{Index: open}}), &opened
}

func as(id gateway.Identity) context.Context {
	return gateway.WithIdentity(context.Background(), id)
}

func TestParseInstallationWantsACanonicalUUID(t *testing.T) {
	if got, err := gateway.ParseInstallation(string(inst)); err != nil || got != inst {
		t.Errorf("%q, %v", got, err)
	}
	for _, bad := range []string{"", "x", strings.ToUpper(string(inst)), "{" + string(inst) + "}",
		"6f1c2b3a4d5e4f608a7b9c0d1e2f3a4b", "6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4g", "6f1c2b3a_4d5e-4f60-8a7b-9c0d1e2f3a4b"} {
		_, err := gateway.ParseInstallation(bad)
		if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeStoreRejected || !errors.Is(err, gateway.ErrInvalidInstallation) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestCollectionForNamesIdentityAndInstallation(t *testing.T) {
	if got := gateway.CollectionFor("kleia", gateway.DefaultIdentity, inst); got != "kleia-"+string(inst) {
		t.Errorf("default: %s", got)
	}
	if got := gateway.CollectionFor("base", "alice", inst); got != "base-alice-"+string(inst) {
		t.Errorf("alice: %s", got)
	}
}

func TestIndexForCachesByIdentityAndInstallation(t *testing.T) {
	var fail error
	g, opened := withIndex(&fail)
	a, err := g.IndexFor(as(gateway.DefaultIdentity), inst)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := g.IndexFor(as(gateway.DefaultIdentity), inst)
	other, _ := g.IndexFor(as("alice"), inst)
	if a != again || a == other {
		t.Error("the cache does not follow (identity, installation)")
	}
	if want := []string{"kleia-" + string(inst), "kleia-alice-" + string(inst)}; !slices.Equal(*opened, want) {
		t.Errorf("opened %v, want %v", *opened, want)
	}
	if _, err := g.IndexFor(context.Background(), inst); !errors.Is(err, gateway.ErrUnauthenticated) {
		t.Errorf("no identity: %v", err)
	}
	if !slices.Contains(g.Info().Capabilities, ports.CapabilityVectorStore) {
		t.Errorf("capabilities %v", g.Info().Capabilities)
	}
}

func TestIndexForDoesNotKeepAFailure(t *testing.T) {
	fail := errors.New("bad address")
	g, opened := withIndex(&fail)
	other := gateway.Installation("00000000-0000-4000-8000-000000000000")
	if _, err := g.IndexFor(as(gateway.DefaultIdentity), other); !errors.Is(err, fail) {
		t.Fatalf("%v", err)
	}
	fail = nil
	if _, err := g.IndexFor(as(gateway.DefaultIdentity), other); err != nil || len(*opened) != 1 {
		t.Errorf("after a failure: %v, opened %v", err, *opened)
	}
}

func TestNoIndexUpstreamIsNotConfigured(t *testing.T) {
	g := gateway.New(gateway.Deps{})
	_, err := g.IndexFor(as(gateway.DefaultIdentity), inst)
	if c, ok := errcode.As(err); !ok || !errors.Is(err, gateway.ErrNotConfigured) || c.Params["capability"] != "vector_store" {
		t.Errorf("%v", err)
	}
	if _, err := g.BeginUpsert(as(gateway.DefaultIdentity), inst); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("upsert: %v", err)
	}
	if slices.Contains(g.Info().Capabilities, ports.CapabilityVectorStore) {
		t.Error("an index offered without upstream")
	}
}

func rejectedErr(t *testing.T, what string, err error) {
	t.Helper()
	if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeStoreRejected {
		t.Errorf("%s: %v", what, err)
	}
}

func TestAnUpsertWritesOnceAtItsEnd(t *testing.T) {
	var opened []*fakeIndex
	g := gateway.New(gateway.Deps{Upstreams: gateway.Upstreams{Index: func(c string) (gateway.Index, error) {
		x := &fakeIndex{collection: c}
		opened = append(opened, x)
		return x, nil
	}}})
	ctx := as(gateway.DefaultIdentity)
	u, err := g.BeginUpsert(ctx, inst)
	if err != nil {
		t.Fatal(err)
	}
	src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}, Fingerprint: "f"}
	if err := u.Source(src); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"a", "b"} {
		if err := u.Chunks([]ports.KnowledgeChunk{{Text: text}}, 10); err != nil {
			t.Fatal(err)
		}
	}
	if len(opened[0].upserts) != 0 {
		t.Fatal("written before the end")
	}
	if err := u.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if x := opened[0]; len(x.upserts) != 1 || len(x.upserts[0]) != 2 || x.upserts[0][1].Text != "b" || x.srcs[0] != src {
		t.Errorf("written %+v", x)
	}
}

func TestAnUpsertStreamsRules(t *testing.T) {
	g, _ := withIndex(new(error))
	ctx := as(gateway.DefaultIdentity)
	src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}}

	u, _ := g.BeginUpsert(ctx, inst)
	rejectedErr(t, "chunks first", u.Chunks(nil, 1))
	rejectedErr(t, "no source", u.Commit(ctx))

	u, _ = g.BeginUpsert(ctx, inst)
	_ = u.Source(src)
	rejectedErr(t, "a second source", u.Source(src))
	rejectedErr(t, "a batch too large", u.Chunks(nil, gateway.MaxUpsertBatchBytes+1))
	for range gateway.MaxUpsertBytes / gateway.MaxUpsertBatchBytes {
		if err := u.Chunks(nil, gateway.MaxUpsertBatchBytes); err != nil {
			t.Fatal(err)
		}
	}
	rejectedErr(t, "over the total", u.Chunks(nil, 1))

	failing := errors.New("store down")
	g = gateway.New(gateway.Deps{Upstreams: gateway.Upstreams{Index: func(string) (gateway.Index, error) {
		return &fakeIndex{failWith: failing}, nil
	}}})
	u, _ = g.BeginUpsert(ctx, inst)
	_ = u.Source(src)
	if err := u.Commit(ctx); !errors.Is(err, failing) {
		t.Errorf("a failed write: %v", err)
	}
}
