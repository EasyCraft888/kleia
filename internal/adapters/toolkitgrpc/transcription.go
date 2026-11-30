package toolkitgrpc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// defaultTranscriptionCap bounds a recording with no duration limit:
// upload, queue and transcription.
const defaultTranscriptionCap = 2 * time.Hour

// TranscriptionSender is the sender of the Kleia toolkit at toolkit for model
// (ADR 0084, E45-4), which remotetranscriber's Transcriber uses for
// kleia_toolkit (Options.Toolkit): the one prepared piece uploaded with the
// purpose AUDIO, its transcription job submitted, watched and acknowledged
// through the shared job flow (runJob). It takes twice the request's
// MaxDuration at most (two hours without one): past it,
// settings.provider_timeout {id: kleia_toolkit, capability:
// transcription}, the job cancelled. Its progress is 0, then 100 with the
// transcript. Its failures keep a sentinel of the transcription port: a
// gateway out of reach is settings.provider_unreachable {id:
// kleia_toolkit}.
func (client *Client) TranscriptionSender(toolkit ports.ToolkitSettings, model string) remotetranscriber.Sender {
	return transcriptionSender{client: client, toolkit: toolkit, model: model}
}

type transcriptionSender struct {
	client  *Client
	toolkit ports.ToolkitSettings
	model   string
}

func (sender transcriptionSender) Send(ctx context.Context, pieces []remotetranscriber.Piece, request ports.TranscribeRequest, progress func(int)) (ports.Transcript, error) {
	if len(pieces) != 1 {
		return ports.Transcript{}, fmt.Errorf("toolkit: %d pieces, the toolkit takes one: %w", len(pieces), ports.ErrTranscriberUnavailable)
	}
	if progress == nil {
		progress = func(int) {}
	}
	progress(0)
	limit := 2 * request.MaxDuration
	if limit <= 0 {
		limit = defaultTranscriptionCap
	}
	language := strings.ToLower(strings.TrimSpace(request.Language))
	response, err := sender.client.runJob(ctx, sender.toolkit, jobSpec{
		capability: ports.CapabilityTranscription,
		purpose:    toolkitpb.UploadPurpose_UPLOAD_PURPOSE_AUDIO,
		data:       pieces[0].Data,
		cap:        limit,
		submit: func(ctx context.Context, conn *grpc.ClientConn, jobID, uploadID string) error {
			_, err := toolkitpb.NewTranscriptionClient(conn).Submit(ctx, &toolkitpb.TranscriptionSubmitRequest{
				JobId: jobID, UploadId: uploadID, Language: language, Model: sender.model,
				MaxDuration: durationpb.New(max(request.MaxDuration, 0)),
			})
			return err //nolint:wrapcheck // read by the job flow
		},
	})
	if err != nil {
		return ports.Transcript{}, transcriptionFailure(err)
	}
	message := response.GetTranscript()
	if message == nil {
		return ports.Transcript{}, fmt.Errorf("toolkit: an outcome that is no transcript: %w", errcode.Wrap(errcode.SettingsProviderUnreachable,
			ports.ErrTranscriberUnavailable, "id", ports.KleiaToolkit))
	}
	transcript := wire.TranscriptFromProto(message)
	if transcript.Language == "" {
		transcript.Language = language
	}
	progress(100)
	return transcript, nil
}

// transcriptionFailure is a failure of the job flow as the transcriber
// returns it: a cancel and the port's sentinels as they are; a coded
// error wrapping no sentinel of the port wraps ErrTranscriberUnavailable;
// the transcriber unavailable with no code (the gateway out of reach) is
// settings.provider_unreachable {id: kleia_toolkit}, as an HTTP provider
// out of reach is.
func transcriptionFailure(err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	for _, sentinel := range []error{ports.ErrAudioUnreadable, ports.ErrLanguageUnsupported, ports.ErrAudioTooLong} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	_, coded := errcode.As(err)
	switch {
	case coded && errors.Is(err, ports.ErrTranscriberUnavailable):
		return err
	case coded:
		return fmt.Errorf("%w: %w", err, ports.ErrTranscriberUnavailable)
	}
	return errcode.Wrap(errcode.SettingsProviderUnreachable, fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err), "id", ports.KleiaToolkit)
}
