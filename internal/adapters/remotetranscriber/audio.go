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
	if format, ok := formats[mediaType]; ok {
		return format, nil
	}
	_, subtype, _ := strings.Cut(mediaType, "/")
	return strings.TrimPrefix(subtype, "x-"), nil
}

// decode runs the system ffmpeg on the recording, capped a second past the
// duration limit, and returns its sound and length: the PCM of the 16 kHz
// mono WAV it wrote, or for the Kleia toolkit the 16 kHz mono FLAC file
// whole, its length read from its STREAMINFO. One over the limit is
// ports.ErrAudioTooLong.
func (transcriber *Transcriber) decode(ctx context.Context, ffmpeg string, request ports.TranscribeRequest) (sound []byte, duration time.Duration, err error) {
	work, err := os.MkdirTemp("", "kleia-remote-transcribe-")
	if err != nil {
		return nil, 0, fmt.Errorf("remotetranscriber: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	codec := codecWAV
	if transcriber.whole {
		codec = codecFLAC
	}
	input, output := filepath.Join(work, "input"), filepath.Join(work, "audio."+codec)
	if err := os.WriteFile(input, request.Data, 0o600); err != nil {
		return nil, 0, fmt.Errorf("remotetranscriber: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	response, err := transcriber.options.Runner.Run(ctx, ports.ProcessRequest{
		Path: ffmpeg, Args: decodeArguments(input, output, request.MaxDuration, codec), Dir: work, Env: baseEnv(), MaxOutput: 4096,
	})
	switch {
	case ctx.Err() != nil:
		return nil, 0, fmt.Errorf("remotetranscriber: %w", ctx.Err())
	case err != nil:
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg: %w: %w", ports.ErrTranscriberUnavailable, err)
	case response.ExitCode != 0:
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg exited %d: %w", response.ExitCode, ports.ErrAudioUnreadable)
	}
	data, err := os.ReadFile(output) //nolint:gosec // a file of our own temporary folder
	if err != nil {
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg wrote nothing: %w: %w", ports.ErrAudioUnreadable, err)
	}
	if codec == codecFLAC {
		sound = data
		duration, err = flacDuration(data)
	} else {
		sound, err = wavPCM(data)
		duration = samplesDuration(len(sound) / 2)
	}
	if err != nil {
		return nil, 0, err
	}
	if duration <= 0 {
		return nil, 0, fmt.Errorf("remotetranscriber: ffmpeg decoded no sound: %w", ports.ErrAudioUnreadable)
	}
	if request.MaxDuration > 0 && duration > request.MaxDuration {
		return nil, 0, fmt.Errorf("%w: more than %s", ports.ErrAudioTooLong, request.MaxDuration)
	}
	return sound, duration, nil
}

// decodeArguments is the ffmpeg command line, a fixed argv run without a shell:
// the first audio track only (a video's picture never leaves), 16 kHz
// mono, as 16-bit PCM in a WAV file or as FLAC (codec), at most limit and
// a second (zero: all of it), the output last. Only the file protocol is
// allowed.
func decodeArguments(input, output string, limit time.Duration, codec string) []string {
	encoder, format := "pcm_s16le", "wav"
	if codec == codecFLAC {
		encoder, format = "flac", "flac"
	}
	arguments := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-protocol_whitelist", "file", "-i", "file:" + input,
		// 16-bit samples for both codecs: left free, ffmpeg gives FLAC the
		// decoder's float as 24 bits, about twice the size for no gain.
		"-vn", "-map", "0:a:0", "-ac", "1", "-ar", "16000", "-sample_fmt", "s16", "-c:a", encoder,
	}
	if limit > 0 {
		arguments = append(arguments, "-t", strconv.FormatFloat((limit+time.Second).Seconds(), 'f', -1, 64))
	}
	return append(arguments, "-f", format, output)
}

var errBadFLAC = errors.New("remotetranscriber: not a 16 kHz mono FLAC with its length")

// flacDuration is the length of a 16 kHz mono FLAC file, from its
// STREAMINFO block (its total samples and sample rate).
func flacDuration(data []byte) (time.Duration, error) {
	bad := fmt.Errorf("%w: %w", ports.ErrAudioUnreadable, errBadFLAC)
	// "fLaC", a block header whose type is STREAMINFO (0), then 34 bytes.
	if len(data) < 8+34 || string(data[:4]) != "fLaC" || data[4]&0x7f != 0 {
		return 0, bad
	}
	streamInfo := binary.BigEndian.Uint64(data[18:26])
	rate, channels, samples := streamInfo>>44, (streamInfo>>41)&0x7+1, streamInfo&(1<<36-1)
	if rate != 16000 || channels != 1 {
		return 0, bad
	}
	return time.Duration(samples) * time.Second / 16000, nil //nolint:gosec // 36 bits of samples
}

// baseEnv is what ffmpeg inherits: nothing of Kleia's environment but what
// it needs to run.
func baseEnv() []string {
	var environment []string
	for _, key := range []string{"PATH", "HOME", "USERPROFILE", "SystemRoot", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL"} {
		if value, ok := os.LookupEnv(key); ok {
			environment = append(environment, key+"="+value)
		}
	}
	return environment
}

var errBadWAV = errors.New("remotetranscriber: not a 16 kHz mono 16-bit WAV")

// wavPCM is the sound of a 16 kHz mono 16-bit WAV file. A data chunk whose
// size is unknown (a decoder that could not seek back) runs to the end.
func wavPCM(data []byte) ([]byte, error) {
	bad := fmt.Errorf("%w: %w", ports.ErrAudioUnreadable, errBadWAV)
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, bad
	}
	pcmFormat := false
	for off := 12; off+8 <= len(data); {
		id, size := string(data[off:off+4]), int(binary.LittleEndian.Uint32(data[off+4:off+8]))
		body := off + 8
		switch id {
		case "fmt ":
			if size < 16 || body+16 > len(data) {
				return nil, bad
			}
			channels := binary.LittleEndian.Uint16(data[body+2:])
			rate := binary.LittleEndian.Uint32(data[body+4:])
			bits := binary.LittleEndian.Uint16(data[body+14:])
			pcmFormat = channels == 1 && rate == 16000 && bits == 16
		case "data":
			if !pcmFormat {
				return nil, bad
			}
			end := body + size
			if size == 0 || end > len(data) || end < body {
				end = len(data)
			}
			return data[body : end-(end-body)%2], nil
		}
		off = body + size + size%2
		if off < body {
			return nil, bad
		}
	}
	return nil, bad
}

// samplesDuration is how long that many samples of 16 kHz sound last.
func samplesDuration(samples int) time.Duration {
	return time.Duration(samples) * time.Second / 16000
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
	wav := make([]byte, 44+len(pcm))
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(36+len(pcm))) //nolint:gosec // a chunk, far below 4 GiB
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1) // PCM
	binary.LittleEndian.PutUint16(wav[22:], 1) // mono
	binary.LittleEndian.PutUint32(wav[24:], 16000)
	binary.LittleEndian.PutUint32(wav[28:], wavBytesPerSecond)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(len(pcm))) //nolint:gosec // a chunk, far below 4 GiB
	copy(wav[44:], pcm)
	return wav
}
