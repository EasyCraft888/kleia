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
	incoming, _ := metadata.FromIncomingContext(ctx)
	values := incoming.Get(InstallationKey)
	if len(values) != 1 {
		return "", errcode.Wrap(errcode.KnowledgeStoreRejected, gateway.ErrInvalidInstallation)
	}
	caller, err := gateway.ParseInstallation(values[0])
	if err != nil {
		return "", fmt.Errorf("server: %w", err)
	}
	return caller, nil
}

// indexOf is the caller's index.
func (service indexService) indexOf(ctx context.Context) (gateway.Index, error) {
	caller, err := installation(ctx)
	if err != nil {
		return nil, err
	}
	index, err := service.gateway.IndexFor(ctx, caller)
	if err != nil {
		return nil, fmt.Errorf("server: %w", err)
	}
	return index, nil
}

// indexService is kleia.toolkit.v1.Index.
type indexService struct {
	toolkitpb.UnimplementedIndexServer
	gateway *gateway.Gateway
}

func (service indexService) SetModel(ctx context.Context, request *toolkitpb.IndexSetModelRequest) (*toolkitpb.IndexSetModelResponse, error) {
	index, err := service.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	rebuild, err := index.SetModel(ctx, wire.ModelFromProto(request.GetModel()))
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexSetModelResponse{Rebuild: rebuild}, nil
}

func (service indexService) Model(ctx context.Context, _ *toolkitpb.IndexModelRequest) (*toolkitpb.IndexModelResponse, error) {
	index, err := service.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	model, err := index.Model(ctx)
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexModelResponse{Model: wire.ModelToProto(model)}, nil
}

// Upsert gathers the stream, then writes once at its end: a stream broken
// or cancelled before its end writes nothing.
func (service indexService) Upsert(stream toolkitpb.Index_UpsertServer) error {
	ctx := stream.Context()
	caller, err := installation(ctx)
	if err != nil {
		return failure(err)
	}
	upsert, err := service.gateway.BeginUpsert(ctx, caller)
	if err != nil {
		return failure(err)
	}
	for {
		request, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err //nolint:wrapcheck // the stream's own status, nothing is written
		}
		switch part := request.GetPart().(type) {
		case *toolkitpb.IndexUpsertRequest_Source:
			err = upsert.Source(wire.UpsertSourceFromProto(part.Source))
		case *toolkitpb.IndexUpsertRequest_Chunks:
			err = upsert.Chunks(wire.ChunksFromProto(part.Chunks.GetChunks()), proto.Size(part.Chunks))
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
	if err := upsert.Commit(ctx); err != nil {
		return failure(err)
	}
	return stream.SendAndClose(&toolkitpb.IndexUpsertResponse{}) //nolint:wrapcheck // the stream's own status
}

func (service indexService) Search(ctx context.Context, request *toolkitpb.IndexSearchRequest) (*toolkitpb.IndexSearchResponse, error) {
	index, err := service.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	hits, err := index.Search(ctx, wire.QueryFromProto(request.GetQuery()))
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexSearchResponse{Hits: wire.HitsToProto(hits)}, nil
}

func (service indexService) Forget(ctx context.Context, request *toolkitpb.IndexForgetRequest) (*toolkitpb.IndexForgetResponse, error) {
	index, err := service.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	if err := index.Forget(ctx, wire.RefFromProto(request.GetRef())); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexForgetResponse{}, nil
}

func (service indexService) Sources(ctx context.Context, _ *toolkitpb.IndexSourcesRequest) (*toolkitpb.IndexSourcesResponse, error) {
	index, err := service.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	sources, err := index.Sources(ctx)
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexSourcesResponse{Sources: wire.SourcesToProto(sources)}, nil
}

func (service indexService) Check(ctx context.Context, _ *toolkitpb.IndexCheckRequest) (*toolkitpb.IndexCheckResponse, error) {
	index, err := service.indexOf(ctx)
	if err != nil {
		return nil, failure(err)
	}
	if err := index.Check(ctx); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.IndexCheckResponse{}, nil
}
