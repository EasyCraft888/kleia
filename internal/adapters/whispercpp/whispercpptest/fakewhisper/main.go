// Command fakewhisper stands in for whisper-cli and for ffmpeg in the tests,
// according to the name it is run under ("whisper-cli" or "ffmpeg"). It is
// never shipped.
//
// ffmpeg writes six seconds of silent WAV in the format its -ar and -ac ask
// for, whatever the input, cut to its -t if shorter; whisper-cli reads that WAV's format, then writes the
// two segments of the tests as whisper's -oj JSON, reporting its progress on
// stderr as --print-progress does. Both refuse a command line that does not
// look like the one Kleia builds. The environment sets their behaviour:
//
//	FAKE_RECORD_DIR    folder where each appends what it saw to <name>.jsonl
//	                   and writes its pid into <name>.pid
//	FAKE_FFMPEG_FAIL   ffmpeg exits with status 1
//	FAKE_FFMPEG_SLOW   ffmpeg waits an hour
//	FAKE_FFMPEG_NOAUDIO ffmpeg finds no audio track, as in a silent video
//	FAKE_WHISPER_FAIL  whisper-cli exits with status 1
//	FAKE_WHISPER_SLOW  whisper-cli reports 10 percent, then waits an hour
//	FAKE_WHISPER_NONSPEECH whisper-cli also writes the tokens whisper gives
//	                   what is not speech ([BLANK_AUDIO]) as segments
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	args := os.Args[1:]
	if dir := os.Getenv("FAKE_RECORD_DIR"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, name+".pid"), []byte(strconv.Itoa(os.Getpid())), 0o600) //nolint:gosec // a test double writing where its test says
	}
	switch name {
	case "ffmpeg":
		ffmpeg(args)
	case "whisper-cli":
		whisper(args)
	default:
		fatal(2, "unknown program "+name)
	}
}

func fatal(code int, msg string) {
	fmt.Fprintln(os.Stderr, "fakewhisper:", msg)
	os.Exit(code)
}

// flags returns the value after each flag, and whether a flag is present.
func flags(args []string) map[string]string {
	out := map[string]string{}
	for i, a := range args {
		if strings.HasPrefix(a, "-") {
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				out[a] = args[i+1]
			} else {
				out[a] = ""
			}
		}
	}
	return out
}

func record(name string, v map[string]any) {
	dir := os.Getenv("FAKE_RECORD_DIR")
	if dir == "" {
		return
	}
	line, _ := json.Marshal(v)
	f, err := os.OpenFile(filepath.Join(dir, name+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // a test double writing where its test says
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = f.Write(append(line, '\n'))
}

func ffmpeg(args []string) {
	f := flags(args)
	in := strings.TrimPrefix(f["-i"], "file:")
	out := args[len(args)-1]
	rate, _ := strconv.Atoi(f["-ar"])
	channels, _ := strconv.Atoi(f["-ac"])
	if rate == 0 {
		rate = 44100
	}
	if channels == 0 {
		channels = 2
	}
	content, err := os.ReadFile(in) //nolint:gosec // a test double reading what Kleia gives it
	sum := sha256.Sum256(content)
	record("ffmpeg", map[string]any{"input": in, "output": out, "rate": rate, "channels": channels, "args": args, "sum": hex.EncodeToString(sum[:])})
	if err != nil {
		fatal(1, "no such input")
	}
	if os.Getenv("FAKE_FFMPEG_FAIL") != "" {
		fatal(1, "Invalid data found when processing input")
	}
	if os.Getenv("FAKE_FFMPEG_NOAUDIO") != "" && f["-map"] == "0:a:0" {
		fatal(1, "Stream map '0:a:0' matches no streams.")
	}
	if os.Getenv("FAKE_FFMPEG_SLOW") != "" {
		time.Sleep(time.Hour)
	}
	seconds := 6.0
	if limit, err := strconv.ParseFloat(f["-t"], 64); err == nil && limit < seconds {
		seconds = limit
	}
	data := make([]byte, int(float64(rate)*seconds)*channels*2)
	// A few seconds of silence: the sizes fit in 32 bits.
	size := uint32(len(data)) //nolint:gosec // see above
	riff := 36 + size
	bytesPerSecond := uint32(rate * channels * 2) //nolint:gosec // see above
	var h []byte
	h = append(h, "RIFF"...)
	h = binary.LittleEndian.AppendUint32(h, riff)
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint16(h, uint16(channels))
	h = binary.LittleEndian.AppendUint32(h, uint32(rate))
	h = binary.LittleEndian.AppendUint32(h, bytesPerSecond)
	h = binary.LittleEndian.AppendUint16(h, uint16(channels*2))
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = append(h, "data"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(data)))           //nolint:gosec // a few seconds of silence
	if err := os.WriteFile(out, append(h, data...), 0o600); err != nil { //nolint:gosec // where Kleia asked
		fatal(1, err.Error())
	}
}

func whisper(args []string) {
	f := flags(args)
	for _, need := range []string{"-m", "-f", "-l", "-of", "-oj", "--print-progress"} {
		if _, ok := f[need]; !ok {
			fatal(2, "missing "+need)
		}
	}
	if _, err := os.Stat(f["-m"]); err != nil {
		fatal(2, "no model")
	}
	rate, channels := wavFormat(f["-f"])
	record("whisper-cli", map[string]any{
		"model": filepath.Base(f["-m"]), "language": f["-l"], "rate": rate, "channels": channels, "args": args,
	})
	if os.Getenv("FAKE_WHISPER_FAIL") != "" {
		fatal(1, "failed to process audio")
	}
	progress := func(p int) {
		fmt.Fprintf(os.Stderr, "whisper_print_progress_callback: progress = %3d%%\n", p)
	}
	progress(10)
	if os.Getenv("FAKE_WHISPER_SLOW") != "" {
		time.Sleep(time.Hour)
	}
	progress(50)
	lang := f["-l"]
	if lang == "auto" {
		lang = "en"
	}
	doc := map[string]any{
		"result": map[string]any{"language": lang},
		"transcription": []map[string]any{
			{"offsets": map[string]int{"from": 0, "to": 2500}, "text": " Hello everyone"},
			{"offsets": map[string]int{"from": 2500, "to": 6000}, "text": " Let us begin"},
			{"offsets": map[string]int{"from": 6000, "to": 6000}, "text": "  "},
		},
	}
	if os.Getenv("FAKE_WHISPER_NONSPEECH") != "" {
		doc["transcription"] = []map[string]any{
			{"offsets": map[string]int{"from": 0, "to": 2500}, "text": " Hello everyone"},
			{"offsets": map[string]int{"from": 2500, "to": 6000}, "text": " Let us begin"},
			{"offsets": map[string]int{"from": 6000, "to": 9000}, "text": " [BLANK_AUDIO]"},
		}
	}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(f["-of"]+".json", data, 0o600); err != nil {
		fatal(1, err.Error())
	}
	progress(100)
}

func wavFormat(path string) (rate, channels int) {
	file, err := os.Open(path) //nolint:gosec // a test double reading what Kleia gives it
	if err != nil {
		fatal(2, "no audio")
	}
	defer func() { _ = file.Close() }()
	head := make([]byte, 28)
	if _, err := io.ReadFull(file, head); err != nil || string(head[:4]) != "RIFF" {
		fatal(2, "not a WAV file")
	}
	return int(binary.LittleEndian.Uint32(head[24:])), int(binary.LittleEndian.Uint16(head[22:]))
}
