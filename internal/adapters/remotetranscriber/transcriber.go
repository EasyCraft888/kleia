// Package remotetranscriber implements ports.Transcriber on a provider of
// the settings that speaks the OpenAI audio API (E38-2): a recording goes
// to <BaseURL>/audio/transcriptions with the chosen model and the
// provider's key from the keychain.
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
// The Kleia toolkit (ADR 0065) transcribes long files whole: for its
// provider nothing is split, whatever the upload limit, and a recording it
// takes is sent as it is or as its sound alone, in one request.
//
// Timed segments are asked for (verbose_json); a model that refuses it on
// the first request is asked for plain text (json) for the rest of the
// call. Nothing is retried, nor sent to another provider.
package remotetranscriber

import (
	"context"
	"errors"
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
}

// Transcriber is the remote transcriber.
type Transcriber struct {
	opts      Options
	maxUpload int64
	chunk     time.Duration
	// whole: the provider is the Kleia toolkit, sent every recording in
	// one request.
	whole bool
}

var _ ports.Transcriber = (*Transcriber)(nil)

// New returns the transcriber of a provider. A provider that cannot
// transcribe (another kind than "openai", no address) is
// settings.provider_unsupported {id, capability}.
func New(o Options) (*Transcriber, error) {
	if o.Provider.Kind != "openai" || strings.TrimSpace(o.Provider.BaseURL) == "" {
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
	return &Transcriber{opts: o, maxUpload: limit, chunk: chunk, whole: o.Provider.ID == ports.KleiaToolkit}, nil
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

// piece is one upload: its bytes, its file name, where it starts in the
// recording and how long it lasts (zero: unknown, sent as it is without a
// local decoder).
type piece struct {
	data     []byte
	name     string
	offset   time.Duration
	duration time.Duration
}

// Transcribe sends the recording to the provider and merges the answers.
func (t *Transcriber) Transcribe(ctx context.Context, req ports.TranscribeRequest, progress func(percent int)) (ports.Transcript, error) {
	format, err := sniff(req.Data)
	if err != nil {
		return ports.Transcript{}, err
	}
	key, err := t.key(ctx)
	if err != nil {
		warn(t.opts.Provider.ID, 0, err)
		return ports.Transcript{}, err
	}
	report := monotonic(progress)
	report(0)
	up, err := t.plan(ctx, req, format)
	if err != nil {
		return ports.Transcript{}, err
	}
	tr, err := t.send(ctx, key, req, up.pieces, report)
	if err != nil {
		return ports.Transcript{}, err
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
	pieces []piece
	// measured is the length the system ffmpeg found; zero without it.
	measured time.Duration
	// decoder is Transcript.Decoder: Decoder when the pieces are its WAV.
	decoder string
}

// plan is what is uploaded: the recording as it is when the provider takes
// it, else its sound decoded by the system ffmpeg, in chunks. With a
// duration limit, the system ffmpeg measures the recording first. With a
// system ffmpeg, a container that can carry a picture is always decoded to
// its sound: the picture of a video never leaves the computer (E38-3,
// ADR 0057). The Kleia toolkit gets everything whole: no upload limit, the
// decoded sound in one piece.
func (t *Transcriber) plan(ctx context.Context, req ports.TranscribeRequest, format string) (uploads, error) {
	ffmpeg, found := t.ffmpeg()
	asIs := accepted[format] && (t.whole || int64(len(req.Data)) <= t.maxUpload) && (!found || !carriesVideo[format])
	switch {
	case found && (!asIs || req.MaxDuration > 0):
		pcm, d, err := t.decode(ctx, ffmpeg, req)
		if err != nil {
			return uploads{}, err
		}
		if asIs {
			return uploads{pieces: []piece{{data: req.Data, name: "audio." + format, duration: d}}, measured: d}, nil
		}
		return uploads{pieces: t.pieces(pcm, d), measured: d, decoder: Decoder}, nil
	case asIs:
		return uploads{pieces: []piece{{data: req.Data, name: "audio." + format}}}, nil
	case !accepted[format]:
		return uploads{}, errcode.Wrap(errcode.TranscriptionFormatUnsupported,
			fmt.Errorf("remotetranscriber: %s without a system ffmpeg: %w", format, ports.ErrTranscriberUnavailable),
			"format", format)
	default:
		return uploads{}, errcode.Wrap(errcode.TranscriptionFileTooLarge,
			fmt.Errorf("remotetranscriber: %d bytes without a system ffmpeg: %w", len(req.Data), ports.ErrTranscriberUnavailable),
			"limit", t.limitMiB())
	}
}

// pieces is the decoded sound as it is uploaded: in chunks, or whole for
// the Kleia toolkit.
func (t *Transcriber) pieces(pcm []byte, d time.Duration) []piece {
	if t.whole {
		return []piece{{data: wavFile(pcm), name: wavName, duration: d}}
	}
	return chunks(pcm, t.chunk)
}

// limitMiB is the upload limit in MiB, as the user reads it.
func (t *Transcriber) limitMiB() string {
	return strconv.FormatInt(t.maxUpload>>20, 10)
}

// key is the provider's key; "" when it has none to send.
func (t *Transcriber) key(ctx context.Context) (string, error) {
	ref := t.opts.Provider.APIKey
	if ref == "" {
		return "", nil
	}
	if t.opts.Secrets == nil {
		return "", keyMissing(t.opts.Provider.ID, errors.New("remotetranscriber: no keychain"))
	}
	key, err := t.opts.Secrets.Get(ctx, ref)
	if err != nil {
		return "", keyMissing(t.opts.Provider.ID, err)
	}
	return key, nil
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
