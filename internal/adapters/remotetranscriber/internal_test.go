package remotetranscriber

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// The chunk length is min(10 min, (limit − 64 KiB) / 32 000 B/s).
func TestChunkLength(t *testing.T) {
	for _, testCase := range []struct {
		limit int64
		want  time.Duration
	}{
		{DefaultMaxUploadBytes, 10 * time.Minute},
		{wavReserve + 32000*300, 300 * time.Second},
		{wavReserve + 32000*90 + 1, 90 * time.Second},
		{wavReserve + 16000, 500 * time.Millisecond},
		{wavReserve, 0},
		{1000, 0},
	} {
		if got := chunkLength(testCase.limit); got != testCase.want {
			t.Errorf("chunkLength(%d) = %s, want %s", testCase.limit, got, testCase.want)
		}
	}
}

func TestLanguageCode(t *testing.T) {
	for name, want := range map[string]string{
		"english": "en", "French": "fr", "GERMAN": "de", "cantonese": "yue", "burmese": "my",
		"fr": "fr", "en": "en", "klingon": "", "": "", "xx": "",
	} {
		if got := languageCode(name); got != want {
			t.Errorf("languageCode(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestChunksCoverTheSoundWithoutOverlap(t *testing.T) {
	pcm := make([]byte, 2*16000*25) // 25 s
	got := chunks(pcm, 10*time.Second)
	if len(got) != 3 {
		t.Fatalf("%d chunks", len(got))
	}
	for i, want := range []struct{ offset, duration time.Duration }{
		{0, 10 * time.Second}, {10 * time.Second, 10 * time.Second}, {20 * time.Second, 5 * time.Second},
	} {
		piece := got[i]
		if piece.Offset != want.offset || piece.Duration != want.duration || piece.Format != "wav" {
			t.Errorf("chunk %d: %+v", i, piece)
		}
		back, err := wavPCM(piece.Data)
		if err != nil || len(back) != int(piece.Duration/time.Second)*32000 {
			t.Errorf("chunk %d: %d bytes %v", i, len(back), err)
		}
	}
}

func TestWAVPCMRefusesOtherFormats(t *testing.T) {
	good := wavFile(make([]byte, 64))
	stereo := append([]byte(nil), good...)
	stereo[22] = 2
	noData := append([]byte(nil), good[:36]...)
	unknownSize := append([]byte(nil), good...)
	unknownSize[40], unknownSize[41], unknownSize[42], unknownSize[43] = 0, 0, 0, 0
	for name, testCase := range map[string]struct {
		data []byte
		ok   bool
		size int
	}{
		"good":         {good, true, 64},
		"unknown size": {unknownSize, true, 64},
		"stereo":       {stereo, false, 0},
		"no data":      {noData, false, 0},
		"not riff":     {[]byte("OggS0000000000000000"), false, 0},
		"short":        {[]byte("RIFF"), false, 0},
	} {
		pcm, err := wavPCM(testCase.data)
		if testCase.ok != (err == nil) || len(pcm) != testCase.size {
			t.Errorf("%s: %d bytes, %v", name, len(pcm), err)
		}
		if err != nil && !errors.Is(err, ports.ErrAudioUnreadable) {
			t.Errorf("%s: %v is not unreadable", name, err)
		}
	}
}

func TestSniffNamesTheFormat(t *testing.T) {
	for magic, want := range map[string]string{
		"ID3\x04\x00\x00\x00\x00\x00\x00":          "mp3",
		"\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00": "mov",
		"RIFF\x24\x00\x00\x00AVI LIST":             "avi",
		"\xff\xf1\x50\x80\x00\x1f\xfc":             "aac",
		"\x1a\x45\xdf\xa3\x01\x00\x00\x00matroska": "matroska",
	} {
		data := append([]byte(magic), make([]byte, 64)...)
		got, err := sniff(data)
		if err != nil || got != want {
			t.Errorf("sniff(%q) = %q %v, want %q", magic, got, err, want)
		}
	}
	if _, err := sniff([]byte("%PDF-1.7 not a recording")); !errors.Is(err, ports.ErrAudioUnreadable) {
		t.Errorf("a PDF: %v", err)
	}
}

func TestDecodeArgsAreFixedWithTheOutputLast(t *testing.T) {
	arguments := decodeArguments("/tmp/in", "/tmp/out.wav", 15*time.Minute, codecWAV)
	if arguments[len(arguments)-1] != "/tmp/out.wav" {
		t.Errorf("output not last: %v", arguments)
	}
	found := false
	for i, argument := range arguments {
		if argument == "-t" && arguments[i+1] == "901" {
			found = true
		}
	}
	if !found {
		t.Errorf("no -t 901: %v", arguments)
	}
	for _, argument := range decodeArguments("/tmp/in", "/tmp/out.wav", 0, codecWAV) {
		if argument == "-t" {
			t.Errorf("a cap without a limit")
		}
	}
	// FLAC for the toolkit: the same sound, another codec and container.
	wav := strings.Join(decodeArguments("/tmp/in", "/tmp/out", 0, codecWAV), " ")
	flac := strings.Join(decodeArguments("/tmp/in", "/tmp/out", 0, codecFLAC), " ")
	for _, want := range []string{"-vn -map 0:a:0 -ac 1 -ar 16000 -sample_fmt s16"} {
		if !strings.Contains(wav, want) || !strings.Contains(flac, want) {
			t.Errorf("both keep %q: %s / %s", want, wav, flac)
		}
	}
	if !strings.Contains(wav, "-c:a pcm_s16le -f wav") || !strings.Contains(flac, "-c:a flac -f flac") {
		t.Errorf("codecs: %s / %s", wav, flac)
	}
}

// flacHead is the start of a FLAC file: its STREAMINFO with rate,
// channels and samples.
func flacHead(rate, channels, samples uint64) []byte {
	flac := make([]byte, 8+34)
	copy(flac, "fLaC")
	flac[4], flac[7] = 0x80, 34 // last block, STREAMINFO, 34 bytes
	streamInfo := rate<<44 | (channels-1)<<41 | 15<<36 | samples
	binary.BigEndian.PutUint64(flac[18:], streamInfo)
	return flac
}

func TestFLACDurationReadsTheStreamInfo(t *testing.T) {
	if duration, err := flacDuration(flacHead(16000, 1, 16000*90)); err != nil || duration != 90*time.Second {
		t.Errorf("90 s: %s %v", duration, err)
	}
	for name, data := range map[string][]byte{
		"stereo":   flacHead(16000, 2, 16000),
		"44.1 kHz": flacHead(44100, 1, 44100),
		"short":    []byte("fLaC"),
		"not flac": append([]byte("OggS"), make([]byte, 64)...),
	} {
		if _, err := flacDuration(data); !errors.Is(err, ports.ErrAudioUnreadable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
