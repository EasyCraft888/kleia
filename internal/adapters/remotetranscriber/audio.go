package remotetranscriber

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

// sniffSize is how much of a file is looked at to recognise its format.
const sniffSize = 4096

// The codecs ffmpeg decodes to: WAV chunks for a provider, FLAC whole for
// the Kleia toolkit.
const (
	codecWAV  = "wav"
	codecFLAC = "flac"
)

// accepted are the formats the OpenAI endpoint takes as they are.
var accepted = map[string]bool{
	"flac": true, "m4a": true, "mp3": true, "mp4": true, "mpeg": true,
	"mpga": true, "ogg": true, "wav": true, "webm": true,
}

// carriesVideo are the formats the provider takes as they are that can
// carry a picture: with a system ffmpeg, only their sound is sent (E38-3).
// M4V is recognised as mp4; MOV and Matroska are not taken as they are, so
// their sound alone is always sent.
var carriesVideo = map[string]bool{"mp4": true, "webm": true}

// formats names the media types attachment.Detect finds by the short
// lowercase name of their format; another audio or video type is named by
// its subtype.
var formats = map[string]string{
	"audio/mpeg":      "mp3",
	"audio/mp4":       "m4a",
	"video/mp4":       "mp4",
	"audio/wav":       "wav",
	"audio/ogg":       "ogg",
	"audio/flac":      "flac",
	"video/webm":      "webm",
	"video/quicktime": "mov",
	"video/x-msvideo": "avi",
	"video/3gpp":      "3gp",
	"audio/aiff":      "aiff",
}

// sniff is the format of a recording, from its bytes and never a name; a
// file that is not audio or video is ports.ErrAudioUnreadable.
func sniff(data []byte) (string, error) {
	mediaType, kind, ok := attachment.Detect(data[:min(len(data), sniffSize)])
	if !ok || (kind != ports.AttachmentAudio && kind != ports.AttachmentVideo) {
		return "", fmt.Errorf("remotetranscriber: %w: not an audio or video file", ports.ErrAudioUnreadable)
	}
	if f, ok := formats[mediaType]; ok {
		return f, nil
	}
	_, sub, _ := strings.Cut(mediaType, "/")
	return strings.TrimPrefix(sub, "x-"), nil
}

// decode runs the system ffmpeg on the recording, capped a second past the
// duration limit, and returns its sound and length: the PCM of the 16 kHz
// mono WAV it wrote, or for the Kleia toolkit the 16 kHz mono FLAC file
// whole, its length read from its STREAMINFO. One over the limit is
// ports.ErrAudioTooLong.
func (t *Transcriber) decode(ctx context.Context, ffmpeg string, req ports.TranscribeRequest) (sound []byte, d time.Duration, err error) {
	work, err := os.MkdirTemp("", "kleia-remote-transcribe-")
	if err != nil {
		return nil, 0, fmt.Errorf("remotetranscriber: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	codec := codecWAV
	if t.whole {
		codec = codecFLAC
	}
	in, out := filepath.Join(work, "input"), filepath.Join(work, "audio."+codec)
	if err := os.WriteFile(in, req.Data, 0o600); err != nil {
		return nil, 0, fmt.Errorf("remotetranscriber: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	res, err := t.opts.Runner.Run(ctx, ports.ProcessRequest{
		Path: ffmpeg, Args: decodeArgs(in, out, req.MaxDuration, codec), Dir: work, Env: baseEnv(), MaxOutput: 4096,
	})
	switch {
	case ctx.Err() != nil:
		return nil, 0, fmt.Errorf("remotetranscriber: %w", ctx.Err())
	case err != nil:
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg: %w: %w", ports.ErrTranscriberUnavailable, err)
	case res.ExitCode != 0:
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg exited %d: %w", res.ExitCode, ports.ErrAudioUnreadable)
	}
	data, err := os.ReadFile(out) //nolint:gosec // a file of our own temporary folder
	if err != nil {
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg wrote nothing: %w: %w", ports.ErrAudioUnreadable, err)
	}
	if codec == codecFLAC {
		sound = data
		d, err = flacDuration(data)
	} else {
		sound, err = wavPCM(data)
		d = samplesDuration(len(sound) / 2)
	}
	if err != nil {
		return nil, 0, err
	}
	if d <= 0 {
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg decoded no sound: %w", ports.ErrAudioUnreadable)
	}
	if req.MaxDuration > 0 && d > req.MaxDuration {
		return nil, 0, fmt.Errorf("%w: more than %s", ports.ErrAudioTooLong, req.MaxDuration)
	}
	return sound, d, nil
}

// decodeArgs is the ffmpeg command line, a fixed argv run without a shell:
// the first audio track only (a video's picture never leaves), 16 kHz
// mono, as 16-bit PCM in a WAV file or as FLAC (codec), at most limit and
// a second (zero: all of it), the output last. Only the file protocol is
// allowed.
func decodeArgs(in, out string, limit time.Duration, codec string) []string {
	enc, format := "pcm_s16le", "wav"
	if codec == codecFLAC {
		enc, format = "flac", "flac"
	}
	args := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-protocol_whitelist", "file", "-i", "file:" + in,
		// 16-bit samples for both codecs: left free, ffmpeg gives FLAC the
		// decoder's float as 24 bits, about twice the size for no gain.
		"-vn", "-map", "0:a:0", "-ac", "1", "-ar", "16000", "-sample_fmt", "s16", "-c:a", enc,
	}
	if limit > 0 {
		args = append(args, "-t", strconv.FormatFloat((limit+time.Second).Seconds(), 'f', -1, 64))
	}
	return append(args, "-f", format, out)
}

var errBadFLAC = errors.New("remotetranscriber: not a 16 kHz mono FLAC with its length")

// flacDuration is the length of a 16 kHz mono FLAC file, from its
// STREAMINFO block (its total samples and sample rate).
func flacDuration(b []byte) (time.Duration, error) {
	bad := fmt.Errorf("%w: %w", ports.ErrAudioUnreadable, errBadFLAC)
	// "fLaC", a block header whose type is STREAMINFO (0), then 34 bytes.
	if len(b) < 8+34 || string(b[:4]) != "fLaC" || b[4]&0x7f != 0 {
		return 0, bad
	}
	v := binary.BigEndian.Uint64(b[18:26])
	rate, channels, samples := v>>44, (v>>41)&0x7+1, v&(1<<36-1)
	if rate != 16000 || channels != 1 {
		return 0, bad
	}
	return time.Duration(samples) * time.Second / 16000, nil //nolint:gosec // 36 bits of samples
}

// baseEnv is what ffmpeg inherits: nothing of Kleia's environment but what
// it needs to run.
func baseEnv() []string {
	var env []string
	for _, k := range []string{"PATH", "HOME", "USERPROFILE", "SystemRoot", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

var errBadWAV = errors.New("remotetranscriber: not a 16 kHz mono 16-bit WAV")

// wavPCM is the sound of a 16 kHz mono 16-bit WAV file. A data chunk whose
// size is unknown (a decoder that could not seek back) runs to the end.
func wavPCM(b []byte) ([]byte, error) {
	bad := fmt.Errorf("%w: %w", ports.ErrAudioUnreadable, errBadWAV)
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, bad
	}
	pcmFormat := false
	for off := 12; off+8 <= len(b); {
		id, size := string(b[off:off+4]), int(binary.LittleEndian.Uint32(b[off+4:off+8]))
		body := off + 8
		switch id {
		case "fmt ":
			if size < 16 || body+16 > len(b) {
				return nil, bad
			}
			channels := binary.LittleEndian.Uint16(b[body+2:])
			rate := binary.LittleEndian.Uint32(b[body+4:])
			bits := binary.LittleEndian.Uint16(b[body+14:])
			pcmFormat = channels == 1 && rate == 16000 && bits == 16
		case "data":
			if !pcmFormat {
				return nil, bad
			}
			end := body + size
			if size == 0 || end > len(b) || end < body {
				end = len(b)
			}
			return b[body : end-(end-body)%2], nil
		}
		off = body + size + size%2
		if off < body {
			return nil, bad
		}
	}
	return nil, bad
}

// samplesDuration is how long n samples of 16 kHz sound last.
func samplesDuration(n int) time.Duration {
	return time.Duration(n) * time.Second / 16000
}

// chunks cuts the sound in WAV files of at most length each, one after
// another, without overlap.
func chunks(pcm []byte, length time.Duration) []Piece {
	per := max(1, int(int64(length)*16000/int64(time.Second))) * 2
	var out []Piece
	for start := 0; start < len(pcm); start += per {
		part := pcm[start:min(start+per, len(pcm))]
		out = append(out, Piece{
			Data:     wavFile(part),
			Format:   codecWAV,
			Offset:   samplesDuration(start / 2),
			Duration: samplesDuration(len(part) / 2),
		})
	}
	return out
}

// wavFile is a 16 kHz mono 16-bit WAV file of this sound.
func wavFile(pcm []byte) []byte {
	b := make([]byte, 44+len(pcm))
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+len(pcm))) //nolint:gosec // a chunk, far below 4 GiB
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1) // PCM
	binary.LittleEndian.PutUint16(b[22:], 1) // mono
	binary.LittleEndian.PutUint32(b[24:], 16000)
	binary.LittleEndian.PutUint32(b[28:], wavBytesPerSecond)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(len(pcm))) //nolint:gosec // a chunk, far below 4 GiB
	copy(b[44:], pcm)
	return b
}
