package gateway

import (
	"context"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// SubmitTranscription queues the transcription job jobID of the caller's
// complete upload uploadID, begun for PurposeAudio, on the Transcriber
// upstream: the recording whole, in language ("" detects it), at most
// maxDuration long (zero: no limit; a longer one fails with
// ports.ErrAudioTooLong, its text dropped). model is the model the client
// expects: empty or the served one, otherwise settings.provider_unsupported
// and nothing is queued. The other rules are submit's: a known job id, an
// upload of another purpose, a full queue.
func (gateway *Gateway) SubmitTranscription(ctx context.Context, jobID, uploadID, language, model string, maxDuration time.Duration) (Job, error) {
	if gateway.engine != nil && gateway.engine.queues[upstreamSpeaches] == nil {
		return Job{}, notConfigured(ports.CapabilityTranscription)
	}
	if model != "" && model != gateway.upstreams.TranscriptionModel {
		return Job{}, fmt.Errorf("gateway: model not served: %w", unsupported(ports.CapabilityTranscription))
	}
	return gateway.submit(ctx, PurposeAudio, Job{
		ID: jobID, Upstream: upstreamSpeaches, UploadID: uploadID, Language: language, MaxDuration: max(maxDuration, 0),
	})
}
