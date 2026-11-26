package acceptance_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/ports"
)

// toolkitTimeout bounds one call to the real stack: a first call loads the
// model it needs.
const toolkitTimeout = 5 * time.Minute

// toolkitStackWorld is the state of a smoke scenario of the toolkit stack
// (E38-20, @network).
type toolkitStackWorld struct {
	settings   ports.ToolkitSettings
	status     int
	dimensions int
	transcript ports.Transcript
	text       string
	err        error
}

var stackW *toolkitStackWorld

func initToolkitStack(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		stackW = &toolkitStackWorld{}
		return ctx, nil
	})
	step(sc, `^the Kleia toolkit stack running at KLEIA_TOOLKIT_URL$`, func() {
		// Empty is ports.DefaultToolkitURL, the stack of compose.yaml.
		stackW.settings = ports.ToolkitSettings{URL: os.Getenv("KLEIA_TOOLKIT_URL")}
	})
	step(sc, `^the toolkit's health route is asked$`, toolkitHealth)
	step(sc, `^it answers 200$`, func() error {
		if err := toolkitCalled(); err != nil {
			return err
		}
		if stackW.status != http.StatusOK {
			return fmt.Errorf("%s answered %d, want 200", stackW.settings.HealthURL(), stackW.status)
		}
		return nil
	})
	step(sc, `^Kleia's embedder asks the toolkit for the vector of "([^"]*)" with the toolkit's model$`, toolkitEmbed)
	step(sc, `^a vector of (\d+) dimensions comes back$`, func(want int) error {
		if err := toolkitCalled(); err != nil {
			return err
		}
		if stackW.dimensions != want {
			return fmt.Errorf("a vector of %d dimensions, want %d", stackW.dimensions, want)
		}
		return nil
	})
	step(sc, `^Kleia's transcriber sends the toolkit a (\d+)-second WAV recording with the toolkit's model$`, toolkitTranscribe)
	step(sc, `^the toolkit answers a transcript of about (\d+) seconds, from the provider "([^"]*)"$`, checkToolkitTranscript)
	step(sc, `^the docling module reads on the toolkit a one-page PDF saying "([^"]*)"$`, toolkitConvert)
	step(sc, `^the text it returns contains "([^"]*)"$`, func(want string) error {
		if err := toolkitCalled(); err != nil {
			return err
		}
		if !strings.Contains(stackW.text, want) {
			return fmt.Errorf("the text %q does not contain %q", stackW.text, want)
		}
		return nil
	})
}

// toolkitCalled is the failure of the scenario's call to the stack, if any.
func toolkitCalled() error {
	if stackW.err != nil {
		return fmt.Errorf("the toolkit at %s (task toolkit:up): %w", stackW.settings.BaseURL(), stackW.err)
	}
	return nil
}

func toolkitHealth() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, stackW.settings.HealthURL(), nil)
	if err != nil {
		stackW.err = err
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		stackW.err = err
		return
	}
	_ = resp.Body.Close()
	stackW.status = resp.StatusCode
}

func toolkitEmbed(text string) {
	if text != "Kleia" {
		// embedder.Probe sends the one word "Kleia".
		stackW.err = fmt.Errorf("the probe sends \"Kleia\", not %q", text)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolkitTimeout)
	defer cancel()
	stackW.dimensions, stackW.err = embedder.Probe(ctx, embedder.ProbeOptions{
		Provider: stackW.settings.Provider(), Model: ports.ToolkitEmbeddingModel,
	})
}

func toolkitTranscribe(secs int) {
	t, err := remotetranscriber.New(remotetranscriber.Options{
		Provider: stackW.settings.Provider(), Model: ports.ToolkitTranscriptionModel,
		HTTP: &http.Client{Timeout: toolkitTimeout},
	})
	if err != nil {
		stackW.err = err
		return
	}
	stackW.transcript, stackW.err = t.Transcribe(context.Background(),
		ports.TranscribeRequest{Data: toneWAV(time.Duration(secs) * time.Second), Language: "en"}, func(int) {})
}

func checkToolkitTranscript(secs int, provider string) error {
	if err := toolkitCalled(); err != nil {
		return err
	}
	want := time.Duration(secs) * time.Second
	if d := stackW.transcript.Duration; d < want-time.Second/2 || d > want+time.Second/2 {
		return fmt.Errorf("a transcript of %s, want about %s", d, want)
	}
	if stackW.transcript.Provider != provider {
		return fmt.Errorf("transcribed by %q, want %q", stackW.transcript.Provider, provider)
	}
	return nil
}

func toolkitConvert(text string) {
	base := stackW.settings.BaseURL()
	m := docling.Module(docling.Options{
		Config:  func() docling.Config { return docling.Config{URL: base} },
		Timeout: toolkitTimeout,
	})
	got, err := m.Extract(context.Background(), onePagePDF(text), "application/pdf")
	if err != nil && !errors.Is(err, ports.ErrDocumentNoText) {
		stackW.err = err
		return
	}
	stackW.text, stackW.err = got.Text, err
}

// toneWAV is a 16 kHz mono 16-bit PCM WAV of a 440 Hz tone lasting d.
func toneWAV(d time.Duration) []byte {
	const rate = 16000
	n := int(d.Seconds() * rate)
	var pcm bytes.Buffer
	for i := range n {
		s := int16(8000 * math.Sin(2*math.Pi*440*float64(i)/rate))
		_ = binary.Write(&pcm, binary.LittleEndian, s)
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+pcm.Len()))
	b.WriteString("WAVEfmt ")
	// fmt chunk: PCM, mono, rate, byte rate, block align, bits per sample.
	_ = binary.Write(&b, binary.LittleEndian, struct {
		Size                   uint32
		Format, Channels       uint16
		Rate, ByteRate         uint32
		BlockAlign, SampleBits uint16
	}{16, 1, 1, rate, rate * 2, 2, 16})
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(pcm.Len()))
	b.Write(pcm.Bytes())
	return b.Bytes()
}

// onePagePDF is a PDF of one A4 page with text in Helvetica, its text
// layer readable without OCR.
func onePagePDF(text string) []byte {
	stream := fmt.Sprintf("BT /F1 24 Tf 72 720 Td (%s) Tj ET", text)
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return b.Bytes()
}
