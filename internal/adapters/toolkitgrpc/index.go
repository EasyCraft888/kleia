package toolkitgrpc

import (
	"context"
	"errors"
	"fmt"
	"io"

	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// installationKey is the metadata naming this installation of Kleia on
// every Index call: the gateway derives the collection from it (ADR 0084
// § Index).
const installationKey = "kleia-installation"

// maxUpsertBatch bounds the chunks of one message of an Upsert stream,
// under the gateway's 4 MiB limit with room for the message's framing.
const maxUpsertBatch = 3 << 20

// Index is the toolkit's semantic index at t, for this installation: the
// gateway's Index service, which keeps one index per computer. It sends
// no request until used. Every failure wraps a store sentinel
// (ports.ErrKnowledgeStoreUnreachable…), so that it is the store's, never
// the embedder's.
func (c *Client) Index(t ports.ToolkitSettings) *Index {
	return &Index{c: c, t: func() ports.ToolkitSettings { return t }}
}

// CheckIndex is the store's connection test: the gateway's read-only Check
// of this installation's index at t.
func (c *Client) CheckIndex(ctx context.Context, t ports.ToolkitSettings) error {
	return c.Index(t).Check(ctx)
}

// StoreIndex is the toolkit's index as the settings s choose it (the
// store kind kleia_toolkit, E45-5): while the indexed content would leave
// the computer for the toolkit with no consent recorded, every call is
// refused with knowledge.store_consent_required and sends nothing.
// Otherwise each call reads the toolkit's settings from current, so that a
// key saved, cleared or bound to another host after it was opened applies
// to its next call.
func (c *Client) StoreIndex(s ports.Settings, current func() ports.ToolkitSettings) *Index {
	x := &Index{c: c, t: current}
	if s.Knowledge.Store.ToolkitConsentMissing(s.Toolkit) {
		x.refused = fmt.Errorf("toolkit: index: %w", errcode.New(errcode.KnowledgeStoreConsentRequired, "id", ports.KleiaToolkit))
	}
	return x
}

// Index is the toolkit's semantic index (ports.KnowledgeIndex).
type Index struct {
	c *Client
	// t is the toolkit's settings, read at each call: its address, trust
	// and key.
	t func() ports.ToolkitSettings
	// refused, when set, is every call's failure: nothing is sent.
	refused error
}

var _ ports.KnowledgeIndex = (*Index)(nil)

// call is the client, the outgoing context and the connection's release of
// an Index call: the toolkit's key (keyed), then this installation's id in
// the metadata. A key that cannot be sent (insecure transport, missing,
// keychain failing) is the store's key failure (ports.ErrKnowledgeStoreKey);
// an address that cannot be dialled, the store unreachable.
func (x *Index) call(ctx context.Context) (toolkitpb.IndexClient, context.Context, func(), error) {
	if x.refused != nil {
		return nil, ctx, nil, x.refused
	}
	if x.c.opts.Installation == "" {
		// No id could be kept on this computer: no index to name.
		return nil, ctx, nil, fmt.Errorf("toolkit: index: no installation id: %w",
			errcode.Wrap(errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable))
	}
	ctx, conn, release, err := x.c.keyed(ctx, x.t())
	if err != nil {
		if _, coded := errcode.As(err); coded {
			return nil, ctx, nil, fmt.Errorf("toolkit: index: %w: %w", ports.ErrKnowledgeStoreKey, err)
		}
		return nil, ctx, nil, fmt.Errorf("toolkit: index: %w: %w", ports.ErrKnowledgeStoreUnreachable, err)
	}
	ctx = metadata.AppendToOutgoingContext(ctx, installationKey, x.c.opts.Installation)
	return toolkitpb.NewIndexClient(conn), ctx, release, nil
}

// failed is the error of a failed Index call made under ctx.
func failed(ctx context.Context, rpc string, err error) error {
	return fmt.Errorf("toolkit: index %s: %w", rpc, wire.FromStatus(ctx, ports.CapabilityVectorStore, err))
}

// SetModel declares the model of the vectors to come (Index.SetModel).
func (x *Index) SetModel(ctx context.Context, m ports.EmbeddingModel) (bool, error) {
	client, ctx, release, err := x.call(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	resp, err := client.SetModel(ctx, &toolkitpb.IndexSetModelRequest{Model: wire.ModelToProto(m)})
	if err != nil {
		return false, failed(ctx, "set model", err)
	}
	return resp.GetRebuild(), nil
}

// Model is the index's model (Index.Model).
func (x *Index) Model(ctx context.Context) (ports.EmbeddingModel, error) {
	client, ctx, release, err := x.call(ctx)
	if err != nil {
		return ports.EmbeddingModel{}, err
	}
	defer release()
	resp, err := client.Model(ctx, &toolkitpb.IndexModelRequest{})
	if err != nil {
		return ports.EmbeddingModel{}, failed(ctx, "model", err)
	}
	return wire.ModelFromProto(resp.GetModel()), nil
}

// Upsert streams the source, then its chunks in batches under the
// gateway's message limit; the gateway writes once the stream ends. A
// failure or a cancellation midway writes nothing.
func (x *Index) Upsert(ctx context.Context, src ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	client, ctx, release, err := x.call(ctx)
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // a stream left midway is cancelled: the gateway writes nothing
	stream, err := client.Upsert(ctx)
	if err != nil {
		return failed(ctx, "upsert", err)
	}
	parts := []*toolkitpb.IndexUpsertRequest{{Part: &toolkitpb.IndexUpsertRequest_Source{Source: wire.UpsertSourceToProto(src)}}}
	for _, b := range chunkBatches(chunks) {
		parts = append(parts, &toolkitpb.IndexUpsertRequest{Part: &toolkitpb.IndexUpsertRequest_Chunks{Chunks: b}})
	}
	for _, p := range parts {
		if err := stream.Send(p); err != nil {
			if errors.Is(err, io.EOF) {
				break // the gateway ended the stream: its status follows
			}
			return failed(ctx, "upsert", err)
		}
	}
	if _, err := stream.CloseAndRecv(); err != nil {
		return failed(ctx, "upsert", err)
	}
	return nil
}

// chunkBatches splits chunks into batches of at most maxUpsertBatch bytes,
// as encoded; a single larger chunk goes alone.
func chunkBatches(chunks []ports.KnowledgeChunk) []*toolkitpb.ChunkBatch {
	var out []*toolkitpb.ChunkBatch
	batch, size := &toolkitpb.ChunkBatch{}, 0
	for _, c := range chunks {
		pc := wire.ChunkToProto(c)
		n := proto.Size(pc) + 8 // the field's tag and length
		if len(batch.Chunks) > 0 && size+n > maxUpsertBatch {
			out = append(out, batch)
			batch, size = &toolkitpb.ChunkBatch{}, 0
		}
		batch.Chunks = append(batch.Chunks, pc)
		size += n
	}
	if len(batch.Chunks) > 0 {
		out = append(out, batch)
	}
	return out
}

// Search searches this installation's index (Index.Search).
func (x *Index) Search(ctx context.Context, q ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	client, ctx, release, err := x.call(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	resp, err := client.Search(ctx, &toolkitpb.IndexSearchRequest{Query: wire.QueryToProto(q)})
	if err != nil {
		return nil, failed(ctx, "search", err)
	}
	return wire.HitsFromProto(resp.GetHits()), nil
}

// Forget removes a source and its chunks (Index.Forget).
func (x *Index) Forget(ctx context.Context, ref ports.KnowledgeRef) error {
	client, ctx, release, err := x.call(ctx)
	if err != nil {
		return err
	}
	defer release()
	if _, err := client.Forget(ctx, &toolkitpb.IndexForgetRequest{Ref: wire.RefToProto(ref)}); err != nil {
		return failed(ctx, "forget", err)
	}
	return nil
}

// Sources lists the indexed sources (Index.Sources).
func (x *Index) Sources(ctx context.Context) ([]ports.KnowledgeSource, error) {
	client, ctx, release, err := x.call(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	resp, err := client.Sources(ctx, &toolkitpb.IndexSourcesRequest{})
	if err != nil {
		return nil, failed(ctx, "sources", err)
	}
	return wire.SourcesFromProto(resp.GetSources()), nil
}

// Check is the gateway's read-only Check of this installation's index.
func (x *Index) Check(ctx context.Context) error {
	client, ctx, release, err := x.call(ctx)
	if err != nil {
		return err
	}
	defer release()
	if _, err := client.Check(ctx, &toolkitpb.IndexCheckRequest{}); err != nil {
		return failed(ctx, "check", err)
	}
	return nil
}
