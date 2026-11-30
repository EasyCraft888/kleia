// Package remotetranscriber implements ports.Transcriber on a provider of
// the settings that speaks the OpenAI audio API (E38-2): a recording goes
// to <BaseURL>/audio/transcriptions with the chosen model and the
// provider's key from the keychain.
//
// A Transcriber prepares what is sent (the format sniffed, the system
// ffmpeg's measure and decode, the choice to send a file as it is, the
// chunks, and the duration limit checked on the answer), then hands the
// pieces to its Sender: the built-in HTTP sender of the OpenAI audio API,
// or, for the Kleia toolkit, the one Options.Toolkit builds (the gateway's
// jobs, toolkitgrpc.TranscriptionSender, E45-4).
//
// A recording the provider takes as it is (flac, m4a, mp3, mp4, mpeg, mpga,
// ogg, wav, webm, recognised from its bytes) and no larger than the upload
// limit is sent as it is, in one request, unless a system ffmpeg is there
// and its container can carry a picture (mp4, m4v, mov, webm, mkv): the
// sound alone is then sent, so that the picture of a video never leaves
// the computer (E38-3). Any other one needs a system
// ffmpeg (ports.BinaryLocator, run by ports.ProcessRunner): it decodes the
// sound alone to 16 kHz mono WAV, cut into chunks sent one after another,
// whose answers are merged with the true offset of each chunk. Without a
// system ffmpeg such a recording is refused before anything is sent.
//
// The Kleia toolkit (ADR 0065, 0084) transcribes long files whole: for its
// provider nothing is split, whatever the upload limit, and a recording it
// takes is sent as it is or as its sound alone, decoded to 16 kHz mono
// FLAC rather than WAV, in one piece.
//
// The HTTP sender asks for timed segments are asked for (verbose_json); a model that refuses it on
// the first request is asked for plain text (json) for the rest of the
// call. Nothing is retried, nor sent to another provider.
package remotetranscriber

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

const (
	// DefaultMaxUploadBytes is the upload limit of OpenAI's endpoint.
	DefaultMaxUploadBytes = 25 << 20
	// Decoder is Transcript.Decoder when the system ffmpeg decoded what
	// was sent.
	Decoder = "ffmpeg-system"
	// maxChunk is the longest chunk of decoded sound sent in one request.
	maxChunk = 10 * time.Minute
	// wavReserve is what a request holds beyond the sound of its chunk
	// (the WAV header, the form's other fields).
	wavReserve = 64 << 10
	// wavBytesPerSecond is 16 kHz mono 16-bit PCM.
	wavBytesPerSecond = 32000
)

// Piece is one part of a recording as a Sender sends it: its bytes, their
// format ("wav", "flac", "mp3"…), where it starts in the recording and how
// long it lasts (zero: unknown, sent as it is without a local decoder).
type Piece struct {
	Data     []byte
	Format   string
	Offset   time.Duration
	Duration time.Duration
}

// Sender sends the prepared pieces of a recording to a provider and
// returns their transcript, merged, its times those of the recording.
// progress receives 0 to 100, never decreasing. Its errors keep a sentinel
// of the port; the Transcriber sets the transcript's Decoder and Provider.
type Sender interface {
	Send(ctx context.Context, pieces []Piece, request ports.TranscribeRequest, progress func(int)) (ports.Transcript, error)
}

// Options configure a Transcriber.
type Options struct {
	// Provider is the provider of the settings; only the "openai" kind with
	// an address can transcribe.
	Provider ports.ProviderConfig
	// Model is the transcription model ("whisper-1", "gpt-4o-transcribe").
	Model string
	// MaxUploadBytes is the provider's upload limit; zero is
	// DefaultMaxUploadBytes.
	MaxUploadBytes int64
	// Secrets holds the provider's key (Provider.APIKey); no reference: no
	// authentication.
	Secrets ports.Secrets
	// HTTP sends the requests; nil is http.DefaultClient.
	HTTP *http.Client
	// Locator finds the system ffmpeg; Runner runs it. Either nil: no
	// system ffmpeg.
	Locator ports.BinaryLocator
	Runner  ports.ProcessRunner
	// Sender sends the pieces; nil is the HTTP sender of the OpenAI audio
	// API on Provider, with Secrets and HTTP. Its failures are logged once.
	Sender Sender
	// Toolkit builds the sender of the Kleia toolkit at toolkit, for model
	// (toolkitgrpc.Client.TranscriptionSender): Select uses it for
	// kleia_toolkit. Nil: the toolkit cannot transcribe.
	Toolkit func(toolkit ports.ToolkitSettings, model string) Sender
}

// Transcriber is the remote transcriber.
type Transcriber struct {
	options   Options
	maxUpload int64
	chunk     time.Duration
	// whole: the provider is the Kleia toolkit, sent every recording in
	// one piece, decoded to FLAC.
	whole  bool
	sender Sender
}

var _ ports.Transcriber = (*Transcriber)(nil)

// New returns the transcriber of a provider. A provider that cannot
// transcribe (another kind than "openai", no address) is
// settings.provider_unsupported {id, capability}.
func New(options Options) (*Transcriber, error) {
	// A sender of its own (the Kleia toolkit's gateway) needs no OpenAI
	// endpoint: the provider is only its identity.
	if options.Sender == nil && (options.Provider.Kind != "openai" || strings.TrimSpace(options.Provider.BaseURL) == "") {
		return nil, unsupported(options.Provider.ID, fmt.Errorf("remotetranscriber: provider of kind %q at %q: %w",
			options.Provider.Kind, options.Provider.BaseURL, ports.ErrTranscriberUnavailable))
	}
	limit := options.MaxUploadBytes
	if limit <= 0 {
		limit = DefaultMaxUploadBytes
	}
	chunk := chunkLength(limit)
	if chunk < time.Second {
		return nil, fmt.Errorf("remotetranscriber: an upload limit of %d bytes holds no chunk: %w", limit, ports.ErrTranscriberUnavailable)
	}
	if options.HTTP == nil {
		options.HTTP = http.DefaultClient
	}
	var sender Sender = &httpSender{options: options, maxUpload: limit}
	if options.Sender != nil {
		sender = logged{Sender: options.Sender, id: options.Provider.ID}
	}
	return &Transcriber{options: options, maxUpload: limit, chunk: chunk, whole: options.Provider.ID == ports.KleiaToolkit, sender: sender}, nil
}

// logged is a sender whose failures are logged once, never a cancel.
type logged struct {
	Sender
	id string
}

func (logging logged) Send(ctx context.Context, pieces []Piece, request ports.TranscribeRequest, progress func(int)) (ports.Transcript, error) {
	transcript, err := logging.Sender.Send(ctx, pieces, request, progress)
	if err != nil && ctx.Err() == nil {
		warn(logging.id, 0, err)
	}
	return transcript, err //nolint:wrapcheck // the sender's error, coded by it
}

// chunkLength is the longest chunk of decoded sound a request of at most
// limit bytes holds: min(10 min, (limit − 64 KiB) / 32 000 B/s), in whole
// samples.
func chunkLength(limit int64) time.Duration {
	samples := (limit - wavReserve) / 2
	if samples <= 0 {
		return 0
	}
	return min(maxChunk, time.Duration(samples)*time.Second/16000)
}

// Transcribe prepares the recording, has the sender send it, and checks
// the answer.
func (transcriber *Transcriber) Transcribe(ctx context.Context, request ports.TranscribeRequest, progress func(percent int)) (ports.Transcript, error) {
	format, err := sniff(request.Data)
	if err != nil {
		return ports.Transcript{}, err
	}
	report := monotonic(progress)
	report(0)
	planned, err := transcriber.plan(ctx, request, format)
	if err != nil {
		return ports.Transcript{}, err
	}
	transcript, err := transcriber.sender.Send(ctx, planned.pieces, request, report)
	if err != nil {
		return ports.Transcript{}, err //nolint:wrapcheck // the sender's error, coded by it
	}
	transcript.Decoder = planned.decoder
	transcript.Provider = transcriber.options.Provider.ID
	switch {
	case planned.measured > 0:
		transcript.Duration = planned.measured
	case request.MaxDuration > 0 && transcript.Duration > request.MaxDuration:
		// Without a local decoder, the length is known only from the
		// provider's answer: the text of a recording too long is dropped,
		// and logged, since the recording has left the machine.
		err := fmt.Errorf("remotetranscriber: the provider measured %s, more than %s: %w", transcript.Duration, request.MaxDuration, ports.ErrAudioTooLong)
		warn(transcriber.options.Provider.ID, http.StatusOK, err)
		return ports.Transcript{}, err
	}
	return transcript, nil
}

// uploads is what a transcription sends.
type uploads struct {
	pieces []Piece
	// measured is the length the system ffmpeg found; zero without it.
	measured time.Duration
	// decoder is Transcript.Decoder: Decoder when the pieces are its WAV
	// or FLAC.
	decoder string
}

// plan is what is uploaded: the recording as it is when the provider takes
// it, else its sound decoded by the system ffmpeg, in chunks. With a
// duration limit, the system ffmpeg measures the recording first. With a
// system ffmpeg, a container that can carry a picture is always decoded to
// its sound: the picture of a video never leaves the computer (E38-3,
// ADR 0057). The Kleia toolkit gets everything whole: no upload limit, the
// decoded sound in one piece, as FLAC.
func (transcriber *Transcriber) plan(ctx context.Context, request ports.TranscribeRequest, format string) (uploads, error) {
	ffmpeg, found := transcriber.ffmpeg()
	asIs := accepted[format] && (transcriber.whole || int64(len(request.Data)) <= transcriber.maxUpload) && (!found || !carriesVideo[format])
	switch {
	case found && (!asIs || request.MaxDuration > 0):
		sound, duration, err := transcriber.decode(ctx, ffmpeg, request)
		if err != nil {
			return uploads{}, err
		}
		if asIs {
			return uploads{pieces: []Piece{{Data: request.Data, Format: format, Duration: duration}}, measured: duration}, nil
		}
		return uploads{pieces: transcriber.pieces(sound, duration), measured: duration, decoder: Decoder}, nil
	case asIs:
		return uploads{pieces: []Piece{{Data: request.Data, Format: format}}}, nil
	case !accepted[format]:
		return uploads{}, errcode.Wrap(errcode.TranscriptionFormatUnsupported,
			fmt.Errorf("remotetranscriber: %s without a system ffmpeg: %w", format, ports.ErrTranscriberUnavailable),
			"format", format)
	default:
		return uploads{}, errcode.Wrap(errcode.TranscriptionFileTooLarge,
			fmt.Errorf("remotetranscriber: %d bytes without a system ffmpeg: %w", len(request.Data), ports.ErrTranscriberUnavailable),
			"limit", limitMiB(transcriber.maxUpload))
	}
}

// pieces is the decoded sound as it is sent: the FLAC file whole for the
// Kleia toolkit, else its PCM in WAV chunks.
func (transcriber *Transcriber) pieces(sound []byte, duration time.Duration) []Piece {
	if transcriber.whole {
		return []Piece{{Data: sound, Format: "flac", Duration: duration}}
	}
	return chunks(sound, transcriber.chunk)
}

// limitMiB is an upload limit in MiB, as the user reads it.
func limitMiB(limit int64) string {
	return strconv.FormatInt(limit>>20, 10)
}

func keyMissing(id string, cause error) error {
	return errcode.Wrap(errcode.SettingsProviderKeyMissing,
		fmt.Errorf("remotetranscriber: key: %w: %w", ports.ErrTranscriberUnavailable, cause), "id", id)
}

func unsupported(id string, cause error) *errcode.Error {
	return errcode.Wrap(errcode.SettingsProviderUnsupported, cause,
		"id", id, "capability", string(ports.CapabilityTranscription))
}

// ffmpeg is the path of the system ffmpeg, if one is installed.
func (transcriber *Transcriber) ffmpeg() (string, bool) {
	if transcriber.options.Locator == nil || transcriber.options.Runner == nil {
		return "", false
	}
	path, err := transcriber.options.Locator.Locate("ffmpeg")
	return path, err == nil && path != ""
}

// monotonic forwards a progress that never decreases.
func monotonic(progress func(int)) func(int) {
	last := -1
	return func(percent int) {
		if progress == nil || percent <= last {
			return
		}
		last = percent
		progress(percent)
	}
}
