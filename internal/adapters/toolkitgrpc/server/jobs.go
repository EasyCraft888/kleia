package server

import (
	"context"
	"math"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// uploadsService is kleia.toolkit.v1.Uploads.
type uploadsService struct {
	toolkitpb.UnimplementedUploadsServer
	g *gateway.Gateway
}

// size is a wire size as the core takes it: one past int64 is refused as
// too large by the core's limits.
func size(n uint64) int64 {
	if n > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(n)
}

func (s uploadsService) Begin(ctx context.Context, req *toolkitpb.BeginRequest) (*toolkitpb.BeginResponse, error) {
	id, err := s.g.BeginUploadFor(ctx, wire.UploadPurposeFromProto(req.GetPurpose()), size(req.GetSize()), req.GetSha256())
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.BeginResponse{UploadId: id}, nil
}

func (s uploadsService) Append(ctx context.Context, req *toolkitpb.AppendRequest) (*toolkitpb.AppendResponse, error) {
	u, err := s.g.AppendUpload(ctx, req.GetUploadId(), size(req.GetOffset()), req.GetChunk())
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.AppendResponse{Offset: uint64(u.Offset), Complete: u.State == gateway.UploadVerified}, nil //nolint:gosec // never negative
}

func (s uploadsService) Status(ctx context.Context, req *toolkitpb.StatusRequest) (*toolkitpb.StatusResponse, error) {
	u, err := s.g.UploadStatus(ctx, req.GetUploadId())
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.StatusResponse{
		Offset: uint64(u.Offset), Size: uint64(u.Size), Complete: u.State == gateway.UploadVerified, //nolint:gosec // never negative
	}, nil
}

func (s uploadsService) Abort(ctx context.Context, req *toolkitpb.AbortRequest) (*toolkitpb.AbortResponse, error) {
	if err := s.g.AbortUpload(ctx, req.GetUploadId()); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.AbortResponse{}, nil
}

// documentsService is kleia.toolkit.v1.Documents.
type documentsService struct {
	toolkitpb.UnimplementedDocumentsServer
	g *gateway.Gateway
}

func (s documentsService) Submit(ctx context.Context, req *toolkitpb.DocumentsSubmitRequest) (*toolkitpb.DocumentsSubmitResponse, error) {
	if _, err := s.g.SubmitDocument(ctx, req.GetJobId(), req.GetUploadId(), req.GetMediaType()); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.DocumentsSubmitResponse{}, nil
}

// transcriptionService is kleia.toolkit.v1.Transcription.
type transcriptionService struct {
	toolkitpb.UnimplementedTranscriptionServer
	g *gateway.Gateway
}

func (s transcriptionService) Submit(ctx context.Context, req *toolkitpb.TranscriptionSubmitRequest) (*toolkitpb.TranscriptionSubmitResponse, error) {
	_, err := s.g.SubmitTranscription(ctx, req.GetJobId(), req.GetUploadId(), req.GetLanguage(), req.GetModel(),
		req.GetMaxDuration().AsDuration())
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.TranscriptionSubmitResponse{}, nil
}

// jobsService is kleia.toolkit.v1.Jobs.
type jobsService struct {
	toolkitpb.UnimplementedJobsServer
	g *gateway.Gateway
}

// Watch streams the job's updates; the outcome is the last message, a
// failure included (as a google.rpc.Status), and the stream then ends OK.
func (s jobsService) Watch(req *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
	err := s.g.Watch(stream.Context(), req.GetJobId(), req.GetAfter(), func(u gateway.Update) error {
		return stream.Send(wire.UpdateToProto(u)) //nolint:wrapcheck // a gRPC status travels as is
	})
	if err != nil {
		return failure(err)
	}
	return nil
}

func (s jobsService) Cancel(ctx context.Context, req *toolkitpb.CancelRequest) (*toolkitpb.CancelResponse, error) {
	if err := s.g.Cancel(ctx, req.GetJobId()); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.CancelResponse{}, nil
}

func (s jobsService) Ack(ctx context.Context, req *toolkitpb.AckRequest) (*toolkitpb.AckResponse, error) {
	if err := s.g.Acknowledge(ctx, req.GetJobId()); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.AckResponse{}, nil
}
