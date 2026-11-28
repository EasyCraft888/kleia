package server

import (
	"context"
	"errors"
	"fmt"
	"io"

	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// InstallationKey is the metadata carrying the caller's installation id on
// every Index call (ADR 0084 § Index).
const InstallationKey = "kleia-installation"

// installation reads the caller's installation id: exactly one, canonical.
// Anything else is knowledge.store_rejected, and the core is not called.
func installation(ctx context.Context) (gateway.Installation, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get(InstallationKey)
	if len(values) != 1 {
		return "", errcode.Wrap(errcode.KnowledgeStoreRejected, gateway.ErrInvalidInstallation)
	}
	inst, err := gateway.ParseInstallation(values[0])
	if err != nil {
		return "", fmt.Errorf("server: %w", err)
	}
	return inst, nil
}

// indexOf is the caller's index.
func (s indexService) indexOf(ctx context.Context) (gateway.Index, error) {
	inst, err := installation(ctx)
	if err != nil {
		return nil, err
	}
	x, err := s.g.IndexFor(ctx, inst)
	if err != nil {
		return nil, fmt.Errorf("server: %w", err)
	}
	return x, nil
}

// indexService is kleia.toolkit.v1.Index.
type indexService struct {
	toolkitpb.UnimplementedIndexServer
	g *gateway.Gateway
}

func (s indexService) SetModel(ctx context.Context, req *toolkitpb.IndexSetModelRequest) (*toolkitpb.IndexSetModelResponse, error) {
	x, err := s.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	rebuild, err := x.SetModel(ctx, wire.ModelFromProto(req.GetModel()))
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexSetModelResponse{Rebuild: rebuild}, nil
}

func (s indexService) Model(ctx context.Context, _ *toolkitpb.IndexModelRequest) (*toolkitpb.IndexModelResponse, error) {
	x, err := s.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	m, err := x.Model(ctx)
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexModelResponse{Model: wire.ModelToProto(m)}, nil
}

// Upsert gathers the stream, then writes once at its end: a stream broken
// or cancelled before its end writes nothing.
func (s indexService) Upsert(stream toolkitpb.Index_UpsertServer) error {
	ctx := stream.Context()
	inst, err := installation(ctx)
	if err != nil {
		return failure(err)
	}
	u, err := s.g.BeginUpsert(ctx, inst)
	if err != nil {
		return failure(err)
	}
	for {
		req, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err //nolint:wrapcheck // the stream's own status, nothing is written
		}
		switch part := req.GetPart().(type) {
		case *toolkitpb.IndexUpsertRequest_Source:
			err = u.Source(wire.UpsertSourceFromProto(part.Source))
		case *toolkitpb.IndexUpsertRequest_Chunks:
			err = u.Chunks(wire.ChunksFromProto(part.Chunks.GetChunks()), proto.Size(part.Chunks))
		default:
			err = errcode.Wrap(errcode.KnowledgeStoreRejected, errors.New("server: upsert: an empty part"))
		}
		if err != nil {
			return failure(err)
		}
	}
	if err := ctx.Err(); err != nil {
		return failure(err)
	}
	if err := u.Commit(ctx); err != nil {
		return failure(err)
	}
	return stream.SendAndClose(&toolkitpb.IndexUpsertResponse{}) //nolint:wrapcheck // the stream's own status
}

func (s indexService) Search(ctx context.Context, req *toolkitpb.IndexSearchRequest) (*toolkitpb.IndexSearchResponse, error) {
	x, err := s.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	hits, err := x.Search(ctx, wire.QueryFromProto(req.GetQuery()))
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexSearchResponse{Hits: wire.HitsToProto(hits)}, nil
}

func (s indexService) Forget(ctx context.Context, req *toolkitpb.IndexForgetRequest) (*toolkitpb.IndexForgetResponse, error) {
	x, err := s.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	if err := x.Forget(ctx, wire.RefFromProto(req.GetRef())); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexForgetResponse{}, nil
}

func (s indexService) Sources(ctx context.Context, _ *toolkitpb.IndexSourcesRequest) (*toolkitpb.IndexSourcesResponse, error) {
	x, err := s.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	sources, err := x.Sources(ctx)
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexSourcesResponse{Sources: wire.SourcesToProto(sources)}, nil
}

func (s indexService) Check(ctx context.Context, _ *toolkitpb.IndexCheckRequest) (*toolkitpb.IndexCheckResponse, error) {
	x, err := s.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	if err := x.Check(ctx); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexCheckResponse{}, nil
}
