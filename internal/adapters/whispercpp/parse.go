package whispercpp

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// whisperOutput is the part of whisper-cli's -oj file Kleia reads.
type whisperOutput struct {
	Result struct {
		Language string `json:"language"`
	} `json:"result"`
	Transcription []struct {
		Offsets struct {
			From int64 `json:"from"`
			To   int64 `json:"to"`
		} `json:"offsets"`
		Text string `json:"text"`
	} `json:"transcription"`
}

// parseOutput reads the JSON of a transcription: segments in milliseconds,
// empty ones and those that only name what is not speech dropped, and the
// language.
func parseOutput(path string) (string, []ports.TranscriptSegment, error) {
	data, err := os.ReadFile(path) //nolint:gosec // a file of our own temporary folder
	if err != nil {
		return "", nil, fmt.Errorf("whispercpp: reading the transcript: %w", err)
	}
	var out whisperOutput
	if err := json.Unmarshal(data, &out); err != nil {
		return "", nil, fmt.Errorf("whispercpp: reading the transcript: %w", err)
	}
	segments := make([]ports.TranscriptSegment, 0, len(out.Transcription))
	for _, s := range out.Transcription {
		text := strings.TrimSpace(s.Text)
		if text == "" || nonSpeech(text) {
			continue
		}
		segments = append(segments, ports.TranscriptSegment{
			Start: time.Duration(s.Offsets.From) * time.Millisecond,
			End:   time.Duration(s.Offsets.To) * time.Millisecond,
			Text:  text,
		})
	}
	return out.Result.Language, segments, nil
}

// nonSpeechToken is a segment whisper writes for what is not speech: one
// short bracketed or parenthesized annotation of letters, as [BLANK_AUDIO],
// [MUSIC], [ Silence ] or (silence). A segment with anything else around it,
// or with digits or punctuation inside, is kept: it may be speech.
var nonSpeechToken = regexp.MustCompile(`^(\[\s*[\p{L}_ -]{1,30}\s*\]|\(\s*[\p{L}_ -]{1,30}\s*\))$`)

// nonSpeech tells whether a trimmed segment only names what is not speech.
func nonSpeech(text string) bool {
	return nonSpeechToken.MatchString(text)
}

// errBadWAV means the decoder did not write the WAV file Kleia asked for.
var errBadWAV = errors.New("whispercpp: not a usable WAV file")

var progressLine = regexp.MustCompile(`progress\s*=\s*(\d{1,3})\s*%`)

// progressOf reads the percentage of a --print-progress line of whisper-cli.
func progressOf(line string) (int, bool) {
	m := progressLine.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n > 100 {
		return 0, false
	}
	return n, true
}

// monotonic wraps a progress callback so that it never goes down and never
// repeats; nil stays nil-safe.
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

// wavInfo reads the format of a WAV file the decoder wrote: its sample rate,
// its channels and its duration.
func wavInfo(path string) (rate, channels int, duration time.Duration, err error) {
	f, err := os.Open(path) //nolint:gosec // a file of our own temporary folder
	if err != nil {
		return 0, 0, 0, fmt.Errorf("whispercpp: %w", err)
	}
	defer func() { _ = f.Close() }()
	stat, err := f.Stat()
	if err != nil {
		return 0, 0, 0, fmt.Errorf("whispercpp: %w", err)
	}
	var head [12]byte
	if _, err := io.ReadFull(f, head[:]); err != nil || string(head[:4]) != "RIFF" || string(head[8:]) != "WAVE" {
		return 0, 0, 0, errBadWAV
	}
	var bytesPerSecond uint32
	for {
		var chunk [8]byte
		if _, err := io.ReadFull(f, chunk[:]); err != nil {
			return 0, 0, 0, errBadWAV
		}
		size := binary.LittleEndian.Uint32(chunk[4:])
		switch string(chunk[:4]) {
		case "fmt ":
			var format [16]byte
			if size < 16 {
				return 0, 0, 0, errBadWAV
			}
			if _, err := io.ReadFull(f, format[:]); err != nil {
				return 0, 0, 0, errBadWAV
			}
			channels = int(binary.LittleEndian.Uint16(format[2:]))
			rate = int(binary.LittleEndian.Uint32(format[4:]))
			bytesPerSecond = binary.LittleEndian.Uint32(format[8:])
			if _, err := f.Seek(int64(size)-16+int64(size&1), io.SeekCurrent); err != nil {
				return 0, 0, 0, fmt.Errorf("whispercpp: %w", err)
			}
		case "data":
			pos, _ := f.Seek(0, io.SeekCurrent)
			// A decoder that could not seek back leaves the size unknown.
			if remaining := stat.Size() - pos; size == 0 || int64(size) > remaining {
				size = uint32(max(remaining, 0)) //nolint:gosec // bounded by the size of a file written by the decoder
			}
			if bytesPerSecond == 0 {
				return 0, 0, 0, errBadWAV
			}
			return rate, channels, time.Duration(float64(size) / float64(bytesPerSecond) * float64(time.Second)), nil
		default:
			if _, err := f.Seek(int64(size)+int64(size&1), io.SeekCurrent); err != nil {
				return 0, 0, 0, fmt.Errorf("whispercpp: %w", err)
			}
		}
	}
}

// languages are the ISO 639-1 codes whisper's multilingual models know.
var languages = map[string]bool{}

func init() {
	for _, l := range strings.Fields(`en zh de es ru ko fr ja pt tr pl ca nl ar sv it id hi fi vi he uk el ms cs ro
		da hu ta no th ur hr bg lt la mi ml cy sk te fa lv bn sr az sl kn et mk br eu is hy ne mn bs kk sq sw gl mr pa
		si km sn yo so af oc ka be tg sd gu am yi lo uz fo ht ps tk nn mt sa lb my bo tl mg as tt ln ha ba jw su`) {
		languages[l] = true
	}
}
