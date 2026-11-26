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

// wavName is the file name of a chunk of decoded sound.
const wavName = "audio.wav"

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
// duration limit, and returns the PCM of the 16 kHz mono WAV it wrote and
// its length; one over the limit is ports.ErrAudioTooLong.
func (t *Transcriber) decode(ctx context.Context, ffmpeg string, req ports.TranscribeRequest) (pcm []byte, d time.Duration, err error) {
	work, err := os.MkdirTemp("", "kleia-remote-transcribe-")
	if err != nil {
		return nil, 0, fmt.Errorf("remotetranscriber: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	in, wav := filepath.Join(work, "input"), filepath.Join(work, wavName)
	if err := os.WriteFile(in, req.Data, 0o600); err != nil {
		return nil, 0, fmt.Errorf("remotetranscriber: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	res, err := t.opts.Runner.Run(ctx, ports.ProcessRequest{
		Path: ffmpeg, Args: decodeArgs(in, wav, req.MaxDuration), Dir: work, Env: baseEnv(), MaxOutput: 4096,
	})
	switch {
	case ctx.Err() != nil:
		return nil, 0, fmt.Errorf("remotetranscriber: %w", ctx.Err())
	case err != nil:
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg: %w: %w", ports.ErrTranscriberUnavailable, err)
	case res.ExitCode != 0:
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg exited %d: %w", res.ExitCode, ports.ErrAudioUnreadable)
	}
	data, err := os.ReadFile(wav) //nolint:gosec // a file of our own temporary folder
	if err != nil {
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg wrote nothing: %w: %w", ports.ErrAudioUnreadable, err)
	}
	pcm, err = wavPCM(data)
	if err != nil {
		return nil, 0, err
	}
	if len(pcm) < 2 {
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg decoded no sound: %w", ports.ErrAudioUnreadable)
	}
	d = samplesDuration(len(pcm) / 2)
	if req.MaxDuration > 0 && d > req.MaxDuration {
		return nil, 0, fmt.Errorf("%w: more than %s", ports.ErrAudioTooLong, req.MaxDuration)
	}
	return pcm, d, nil
}

// decodeArgs is the ffmpeg command line, a fixed argv run without a shell:
// the first audio track only (a video's picture never leaves), 16 kHz mono
// 16-bit PCM in a WAV file, at most limit and a second (zero: all of it),
// the output last. Only the file protocol is allowed.
func decodeArgs(in, wav string, limit time.Duration) []string {
	args := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-protocol_whitelist", "file", "-i", "file:" + in,
		"-vn", "-map", "0:a:0", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le",
	}
	if limit > 0 {
		args = append(args, "-t", strconv.FormatFloat((limit+time.Second).Seconds(), 'f', -1, 64))
	}
	return append(args, "-f", "wav", wav)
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
func chunks(pcm []byte, length time.Duration) []piece {
	per := max(1, int(int64(length)*16000/int64(time.Second))) * 2
	var out []piece
	for start := 0; start < len(pcm); start += per {
		part := pcm[start:min(start+per, len(pcm))]
		out = append(out, piece{
			data:     wavFile(part),
			name:     wavName,
			offset:   samplesDuration(start / 2),
			duration: samplesDuration(len(part) / 2),
		})
	}
	return out
}

// wavFile is a 16 kHz mono 16-bit WAV file of this sound.
func wavFile(pcm []byte) []byte {
	b := make([]byte, 44+len(pcm))
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+len(pcm))) //nolint:gosec // a chunk, or a recording within the duration limit, far below 4 GiB
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1) // PCM
	binary.LittleEndian.PutUint16(b[22:], 1) // mono
	binary.LittleEndian.PutUint32(b[24:], 16000)
	binary.LittleEndian.PutUint32(b[28:], wavBytesPerSecond)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(len(pcm))) //nolint:gosec // a chunk, or a recording within the duration limit, far below 4 GiB
	copy(b[44:], pcm)
	return b
}
