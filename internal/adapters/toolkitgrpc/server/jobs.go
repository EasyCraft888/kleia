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
	gateway *gateway.Gateway
}

// size is a wire size as the core takes it: one past int64 is refused as
// too large by the core's limits.
func size(value uint64) int64 {
	if value > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(value)
}

func (service uploadsService) Begin(ctx context.Context, request *toolkitpb.BeginRequest) (*toolkitpb.BeginResponse, error) {
	id, err := service.gateway.BeginUploadFor(ctx, wire.UploadPurposeFromProto(request.GetPurpose()), size(request.GetSize()), request.GetSha256())
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.BeginResponse{UploadId: id}, nil
}

func (service uploadsService) Append(ctx context.Context, request *toolkitpb.AppendRequest) (*toolkitpb.AppendResponse, error) {
	upload, err := service.gateway.AppendUpload(ctx, request.GetUploadId(), size(request.GetOffset()), request.GetChunk())
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.AppendResponse{Offset: uint64(upload.Offset), Complete: upload.State == gateway.UploadVerified}, nil //nolint:gosec // never negative
}

func (service uploadsService) Status(ctx context.Context, request *toolkitpb.StatusRequest) (*toolkitpb.StatusResponse, error) {
	upload, err := service.gateway.UploadStatus(ctx, request.GetUploadId())
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.StatusResponse{
		Offset: uint64(upload.Offset), Size: uint64(upload.Size), Complete: upload.State == gateway.UploadVerified, //nolint:gosec // never negative
	}, nil
}

func (service uploadsService) Abort(ctx context.Context, request *toolkitpb.AbortRequest) (*toolkitpb.AbortResponse, error) {
	if err := service.gateway.AbortUpload(ctx, request.GetUploadId()); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.AbortResponse{}, nil
}

// documentsService is kleia.toolkit.v1.Documents.
type documentsService struct {
	toolkitpb.UnimplementedDocumentsServer
	gateway *gateway.Gateway
}

func (service documentsService) Submit(ctx context.Context, request *toolkitpb.DocumentsSubmitRequest) (*toolkitpb.DocumentsSubmitResponse, error) {
	if _, err := service.gateway.SubmitDocument(ctx, request.GetJobId(), request.GetUploadId(), request.GetMediaType()); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.DocumentsSubmitResponse{}, nil
}

// transcriptionService is kleia.toolkit.v1.Transcription.
type transcriptionService struct {
	toolkitpb.UnimplementedTranscriptionServer
	gateway *gateway.Gateway
}

func (service transcriptionService) Submit(ctx context.Context, request *toolkitpb.TranscriptionSubmitRequest) (*toolkitpb.TranscriptionSubmitResponse, error) {
	_, err := service.gateway.SubmitTranscription(ctx, request.GetJobId(), request.GetUploadId(), request.GetLanguage(), request.GetModel(),
		request.GetMaxDuration().AsDuration())
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.TranscriptionSubmitResponse{}, nil
}

// jobsService is kleia.toolkit.v1.Jobs.
type jobsService struct {
	toolkitpb.UnimplementedJobsServer
	gateway *gateway.Gateway
}

// Watch streams the job's updates; the outcome is the last message, a
// failure included (as a google.rpc.Status), and the stream then ends OK.
func (service jobsService) Watch(request *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
	err := service.gateway.Watch(stream.Context(), request.GetJobId(), request.GetAfter(), func(update gateway.Update) error {
		return stream.Send(wire.UpdateToProto(update)) //nolint:wrapcheck // a gRPC status travels as is
	})
	if err != nil {
		return failure(err)
	}
	return nil
}

func (service jobsService) Cancel(ctx context.Context, request *toolkitpb.CancelRequest) (*toolkitpb.CancelResponse, error) {
	if err := service.gateway.Cancel(ctx, request.GetJobId()); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.CancelResponse{}, nil
}

func (service jobsService) Ack(ctx context.Context, request *toolkitpb.AckRequest) (*toolkitpb.AckResponse, error) {
	if err := service.gateway.Acknowledge(ctx, request.GetJobId()); err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.AckResponse{}, nil
}
