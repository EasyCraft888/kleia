package acceptance_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/google/uuid"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/ports"
)

// toolkitTimeout bounds one call to the real stack: a first call loads the
// model it needs.
const toolkitTimeout = 5 * time.Minute

// toolkitStackWorld is the state of a smoke scenario of the toolkit stack
// (E38-20, E45-7, @network): every capability through the gateway's
// client, over gRPC, with the key of KLEIA_TOOLKIT_API_KEY in an in-memory
// keychain.
type toolkitStackWorld struct {
	settings   ports.ToolkitSettings
	keychain   fakeSecrets
	client     *toolkitgrpc.Client
	serving    bool
	info       toolkitgrpc.Info
	dimensions int
	transcript ports.Transcript
	text       string
	err        error

	// The index scenario: the toolkit store under an installation id of
	// its own, the note it indexed and what the search found.
	index *toolkitgrpc.Index
	note  ports.KnowledgeRef
	hits  []ports.KnowledgeHit
}

var stackW *toolkitStackWorld

func initToolkitStack(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		stackW = &toolkitStackWorld{keychain: fakeSecrets{}}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if stackW != nil && stackW.client != nil {
			stackW.forgetNote()
			_ = stackW.client.Close()
		}
		return ctx, nil
	})
	step(sc, `^the Kleia toolkit stack running at KLEIA_TOOLKIT_URL, with the key KLEIA_TOOLKIT_API_KEY$`, func() {
		stackW.open(uuid.NewString())
	})
	step(sc, `^the gateway's grpc\.health\.v1 is asked$`, func() {
		stackW.serving = stackW.client.Health(context.Background(), stackW.settings)
	})
	step(sc, `^the gateway's Toolkit\.Info is asked$`, func() {
		stackW.info, stackW.err = stackW.client.Info(context.Background(), stackW.settings)
	})
	step(sc, `^it serves embedding, document_analysis, transcription and vector_store$`, func() error {
		if err := toolkitCalled(); err != nil {
			return err
		}
		for _, c := range []ports.Capability{ports.CapabilityEmbedding, ports.CapabilityDocumentAnalysis,
			ports.CapabilityTranscription, ports.CapabilityVectorStore} {
			if !slices.Contains(stackW.info.Capabilities, c) {
				return fmt.Errorf("the gateway %s serves %v, not %s (the index needs PROFILES=qdrant)",
					stackW.info.Version, stackW.info.Capabilities, c)
			}
		}
		return nil
	})
	step(sc, `^its API revision is the one this Kleia needs, or later$`, func() error {
		if stackW.info.APIRevision < toolkitgrpc.RequiredAPIRevision {
			return fmt.Errorf("the gateway %s serves API revision %d, this Kleia needs %d: rebuild it (task toolkit:up)",
				stackW.info.Version, stackW.info.APIRevision, toolkitgrpc.RequiredAPIRevision)
		}
		return nil
	})
	step(sc, `^Kleia checks its key with the gateway$`, func() {
		stackW.err = stackW.client.CheckKey(context.Background(), stackW.settings)
	})
	step(sc, `^the gateway accepts it$`, toolkitCalled)
	step(sc, `^it answers SERVING$`, func() error {
		if !stackW.serving {
			return fmt.Errorf("the gateway at %s (task toolkit:up) is not SERVING", stackW.settings.BaseURL())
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
	step(sc, `^Kleia's document module reads on the toolkit a one-page PDF saying "([^"]*)"$`, func(text string) {
		toolkitConvert(onePagePDF(text), "application/pdf")
	})
	step(sc, `^Kleia's document module reads on the toolkit an EPUB whose chapter "([^"]*)" says "([^"]*)"$`, func(title, text string) error {
		book, err := stackBook(title, text)
		if err != nil {
			return err
		}
		toolkitConvert(book, ports.EPUBMediaType)
		return nil
	})
	step(sc, `^the text it returns contains "([^"]*)"$`, func(want string) error {
		if err := toolkitCalled(); err != nil {
			return err
		}
		if !strings.Contains(stackW.text, want) {
			return fmt.Errorf("the text %q does not contain %q", stackW.text, want)
		}
		return nil
	})
	initToolkitStackIndex(sc)
}

// open points the scenario at the stack: KLEIA_TOOLKIT_URL (empty is
// ports.DefaultToolkitURL, the stack of compose.yaml), and the key of
// KLEIA_TOOLKIT_API_KEY saved for that address, as the settings save it
// (E45-2). installation is the id the Index calls carry.
func (w *toolkitStackWorld) open(installation string) {
	w.settings = ports.ToolkitSettings{URL: os.Getenv("KLEIA_TOOLKIT_URL")}
	if key := os.Getenv("KLEIA_TOOLKIT_API_KEY"); key != "" {
		base := w.settings.BaseURL()
		w.settings.APIKey, w.settings.APIKeyFor = ports.ToolkitKeyRef(base), base
		w.keychain[w.settings.APIKey] = key
	}
	w.client = toolkitgrpc.New(toolkitgrpc.Options{Secrets: w.keychain, Installation: installation})
}

// toolkitCalled is the failure of the scenario's call to the stack, if any.
func toolkitCalled() error {
	if stackW.err != nil {
		return fmt.Errorf("the toolkit at %s (task toolkit:up): %w", stackW.settings.BaseURL(), stackW.err)
	}
	return nil
}

func toolkitEmbed(text string) {
	ctx, cancel := context.WithTimeout(context.Background(), toolkitTimeout)
	defer cancel()
	// No size expected: the vector's size is what the scenario reads.
	vectors, err := stackW.client.Embedder(stackW.settings, ports.ToolkitEmbeddingModel, 0).Embed(ctx, ports.EmbedQuery, []string{text})
	if err != nil {
		stackW.err = err
		return
	}
	stackW.dimensions = len(vectors[0])
}

func toolkitTranscribe(secs int) {
	// Through the gateway's jobs (E45-4), as Kleia selects the toolkit's
	// transcriber for the choice kleia_toolkit.
	s := ports.Settings{Toolkit: stackW.settings}
	s.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: ports.KleiaToolkit}
	t, err := remotetranscriber.Select(s, remotetranscriber.Options{Toolkit: stackW.client.TranscriptionSender})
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

func toolkitConvert(data []byte, mediaType string) {
	ctx, cancel := context.WithTimeout(context.Background(), toolkitTimeout)
	defer cancel()
	got, err := stackW.client.DocumentModule(stackW.settings).Extract(ctx, data, mediaType)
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
