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
	Send(ctx context.Context, pieces []Piece, req ports.TranscribeRequest, progress func(int)) (ports.Transcript, error)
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
	// Toolkit builds the sender of the Kleia toolkit at t, for model
	// (toolkitgrpc.Client.TranscriptionSender): Select uses it for
	// kleia_toolkit. Nil: the toolkit cannot transcribe.
	Toolkit func(t ports.ToolkitSettings, model string) Sender
}

// Transcriber is the remote transcriber.
type Transcriber struct {
	opts      Options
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
func New(o Options) (*Transcriber, error) {
	// A sender of its own (the Kleia toolkit's gateway) needs no OpenAI
	// endpoint: the provider is only its identity.
	if o.Sender == nil && (o.Provider.Kind != "openai" || strings.TrimSpace(o.Provider.BaseURL) == "") {
		return nil, unsupported(o.Provider.ID, fmt.Errorf("remotetranscriber: provider of kind %q at %q: %w",
			o.Provider.Kind, o.Provider.BaseURL, ports.ErrTranscriberUnavailable))
	}
	limit := o.MaxUploadBytes
	if limit <= 0 {
		limit = DefaultMaxUploadBytes
	}
	chunk := chunkLength(limit)
	if chunk < time.Second {
		return nil, fmt.Errorf("remotetranscriber: an upload limit of %d bytes holds no chunk: %w", limit, ports.ErrTranscriberUnavailable)
	}
	if o.HTTP == nil {
		o.HTTP = http.DefaultClient
	}
	var sender Sender = &httpSender{opts: o, maxUpload: limit}
	if o.Sender != nil {
		sender = logged{Sender: o.Sender, id: o.Provider.ID}
	}
	return &Transcriber{opts: o, maxUpload: limit, chunk: chunk, whole: o.Provider.ID == ports.KleiaToolkit, sender: sender}, nil
}

// logged is a sender whose failures are logged once, never a cancel.
type logged struct {
	Sender
	id string
}

func (l logged) Send(ctx context.Context, pieces []Piece, req ports.TranscribeRequest, progress func(int)) (ports.Transcript, error) {
	tr, err := l.Sender.Send(ctx, pieces, req, progress)
	if err != nil && ctx.Err() == nil {
		warn(l.id, 0, err)
	}
	return tr, err //nolint:wrapcheck // the sender's error, coded by it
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
func (t *Transcriber) Transcribe(ctx context.Context, req ports.TranscribeRequest, progress func(percent int)) (ports.Transcript, error) {
	format, err := sniff(req.Data)
	if err != nil {
		return ports.Transcript{}, err
	}
	report := monotonic(progress)
	report(0)
	up, err := t.plan(ctx, req, format)
	if err != nil {
		return ports.Transcript{}, err
	}
	tr, err := t.sender.Send(ctx, up.pieces, req, report)
	if err != nil {
		return ports.Transcript{}, err //nolint:wrapcheck // the sender's error, coded by it
	}
	tr.Decoder = up.decoder
	tr.Provider = t.opts.Provider.ID
	switch {
	case up.measured > 0:
		tr.Duration = up.measured
	case req.MaxDuration > 0 && tr.Duration > req.MaxDuration:
		// Without a local decoder, the length is known only from the
		// provider's answer: the text of a recording too long is dropped,
		// and logged, since the recording has left the machine.
		err := fmt.Errorf("remotetranscriber: the provider measured %s, more than %s: %w", tr.Duration, req.MaxDuration, ports.ErrAudioTooLong)
		warn(t.opts.Provider.ID, http.StatusOK, err)
		return ports.Transcript{}, err
	}
	return tr, nil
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
func (t *Transcriber) plan(ctx context.Context, req ports.TranscribeRequest, format string) (uploads, error) {
	ffmpeg, found := t.ffmpeg()
	asIs := accepted[format] && (t.whole || int64(len(req.Data)) <= t.maxUpload) && (!found || !carriesVideo[format])
	switch {
	case found && (!asIs || req.MaxDuration > 0):
		sound, d, err := t.decode(ctx, ffmpeg, req)
		if err != nil {
			return uploads{}, err
		}
		if asIs {
			return uploads{pieces: []Piece{{Data: req.Data, Format: format, Duration: d}}, measured: d}, nil
		}
		return uploads{pieces: t.pieces(sound, d), measured: d, decoder: Decoder}, nil
	case asIs:
		return uploads{pieces: []Piece{{Data: req.Data, Format: format}}}, nil
	case !accepted[format]:
		return uploads{}, errcode.Wrap(errcode.TranscriptionFormatUnsupported,
			fmt.Errorf("remotetranscriber: %s without a system ffmpeg: %w", format, ports.ErrTranscriberUnavailable),
			"format", format)
	default:
		return uploads{}, errcode.Wrap(errcode.TranscriptionFileTooLarge,
			fmt.Errorf("remotetranscriber: %d bytes without a system ffmpeg: %w", len(req.Data), ports.ErrTranscriberUnavailable),
			"limit", limitMiB(t.maxUpload))
	}
}

// pieces is the decoded sound as it is sent: the FLAC file whole for the
// Kleia toolkit, else its PCM in WAV chunks.
func (t *Transcriber) pieces(sound []byte, d time.Duration) []Piece {
	if t.whole {
		return []Piece{{Data: sound, Format: "flac", Duration: d}}
	}
	return chunks(sound, t.chunk)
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
func (t *Transcriber) ffmpeg() (string, bool) {
	if t.opts.Locator == nil || t.opts.Runner == nil {
		return "", false
	}
	path, err := t.opts.Locator.Locate("ffmpeg")
	return path, err == nil && path != ""
}

// monotonic forwards a progress that never decreases.
func monotonic(progress func(int)) func(int) {
	last := -1
	return func(p int) {
		if progress == nil || p <= last {
			return
		}
		last = p
		progress(p)
	}
}
