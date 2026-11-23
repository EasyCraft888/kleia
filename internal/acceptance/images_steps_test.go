package acceptance_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/imageconv"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/attachment/imageprep"
	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// Image steps (E17-8): real images are attached through the interface's
// ChatService, prepared by the agent and sent to the scripted model, or to
// the real Anthropic and OpenAI-compatible adapters over a replaying
// transport (no network). The HEIC converter is a double that returns a
// fixed JPEG, or the converter of a platform without one.

// The fixtures of the images, made at run time.

// picture is an opaque w×h image whose pixels differ.
func picture(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{R: uint8(x * 5), G: uint8(y * 3), B: 120, A: 255})
		}
	}
	return img
}

// noisy is an opaque w×h image that does not compress, the same at each run.
func noisy(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	seed := uint32(2463534242)
	for i := range img.Pix {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		img.Pix[i] = uint8(seed)
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	return img
}

func encodedPNG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}

func encodedJPEG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	return b.Bytes(), err
}

// exifCamera is the camera model written in the EXIF fixtures.
const exifCamera = "KleiaCam X1"

// withExif inserts after the SOI of a JPEG an APP1 Exif segment holding the
// orientation, the camera model and a GPS latitude, as a phone writes them.
func withExif(jpg []byte, orientation uint16) []byte {
	be := binary.BigEndian
	var tiff bytes.Buffer
	tiff.WriteString("MM")
	_ = binary.Write(&tiff, be, uint16(42))
	_ = binary.Write(&tiff, be, uint32(8))
	const entries = 3
	camera := exifCamera + "\x00"
	dataAt := uint32(8 + 2 + 12*entries + 4)
	_ = binary.Write(&tiff, be, uint16(entries))
	// Model (0x0110), ASCII, at dataAt.
	_ = binary.Write(&tiff, be, []uint16{0x0110, 2})
	_ = binary.Write(&tiff, be, []uint32{uint32(len(camera)), dataAt})
	// Orientation (0x0112), SHORT.
	_ = binary.Write(&tiff, be, []uint16{0x0112, 3})
	_ = binary.Write(&tiff, be, uint32(1))
	_ = binary.Write(&tiff, be, []uint16{orientation, 0})
	// GPSInfo (0x8825), LONG: the offset of the GPS IFD, after the model.
	gpsAt := dataAt + uint32(len(camera))
	_ = binary.Write(&tiff, be, []uint16{0x8825, 4})
	_ = binary.Write(&tiff, be, []uint32{1, gpsAt})
	_ = binary.Write(&tiff, be, uint32(0)) // no next IFD
	tiff.WriteString(camera)
	// GPS IFD: GPSLatitudeRef "N".
	_ = binary.Write(&tiff, be, uint16(1))
	_ = binary.Write(&tiff, be, []uint16{0x0001, 2})
	_ = binary.Write(&tiff, be, uint32(2))
	tiff.WriteString("N\x00\x00\x00")
	_ = binary.Write(&tiff, be, uint32(0))
	body := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	seg := []byte{0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2))
	out := append(append([]byte{}, jpg[:2]...), seg...)
	out = append(out, body...)
	return append(out, jpg[2:]...)
}

// animatedGIF has two frames of one colour each.
func animatedGIF(w, h int, first, second color.Color) ([]byte, error) {
	frame := func(c color.Color) *image.Paletted {
		img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{c})
		return img
	}
	var b bytes.Buffer
	err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{frame(first), frame(second)}, Delay: []int{20, 20}})
	return b.Bytes(), err
}

// pngHeader is the start of a PNG claiming w×h pixels, without its data.
func pngHeader(w, h uint32) ([]byte, error) {
	data, err := encodedPNG(picture(1, 1))
	if err != nil {
		return nil, err
	}
	header := data[:33]
	binary.BigEndian.PutUint32(header[16:], w)
	binary.BigEndian.PutUint32(header[20:], h)
	binary.BigEndian.PutUint32(header[29:], crc32.ChecksumIEEE(header[12:29]))
	return header, nil
}

// tinyWebP is a 1×1 lossless WebP.
const tinyWebP = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="

var (
	sizedImage = regexp.MustCompile(`^(PNG image|noisy PNG image|JPEG photo|animated GIF) of (\d+)×(\d+) pixels(?: with the EXIF orientation (\d))?$`)
	claimedPNG = regexp.MustCompile(`^PNG header claiming (\d+)×(\d+) pixels$`)
)

// imageContent makes the bytes of an image fixture; ok is false for a
// description that is not one.
func imageContent(desc string) (data []byte, ok bool, err error) {
	if m := sizedImage.FindStringSubmatch(desc); m != nil {
		w, _ := strconv.Atoi(m[2])
		h, _ := strconv.Atoi(m[3])
		switch m[1] {
		case "PNG image":
			data, err = encodedPNG(picture(w, h))
		case "noisy PNG image":
			data, err = encodedPNG(noisy(w, h))
		case "animated GIF":
			data, err = animatedGIF(w, h, color.White, color.Black)
		default:
			data, err = encodedJPEG(picture(w, h))
			if m[4] != "" && err == nil {
				o, _ := strconv.Atoi(m[4])
				data = withExif(data, uint16(o))
			}
		}
		return data, true, err
	}
	if m := claimedPNG.FindStringSubmatch(desc); m != nil {
		w, _ := strconv.ParseUint(m[1], 10, 32)
		h, _ := strconv.ParseUint(m[2], 10, 32)
		data, err = pngHeader(uint32(w), uint32(h))
		return data, true, err
	}
	switch desc {
	case "PNG image":
		data, err = encodedPNG(picture(8, 6))
	case "JPEG image":
		data, err = encodedJPEG(picture(8, 6))
	case "JPEG photo with a GPS location and the camera model":
		data, err = encodedJPEG(picture(64, 48))
		data = withExif(data, 1)
	case "WebP image":
		data, err = base64.StdEncoding.DecodeString(tinyWebP)
	case "opaque lossy WebP photo":
		// 150×100, VP8 without alpha: a fixture of golang.org/x/image.
		data, err = os.ReadFile(filepath.Join("testdata", "opaque.lossy.webp"))
	case "animated GIF whose first frame is red and second blue":
		data, err = animatedGIF(16, 16, color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255})
	case "HEIC photo":
		data = []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic kleia heic photo")
	case "AVIF image":
		data = []byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1 kleia avif")
	case "PNG signature over garbage":
		data = []byte("\x89PNG\r\n\x1a\nthis is no image at all")
	default:
		return nil, false, nil
	}
	return data, true, err
}

// failingConverter fails on every photo, as sips on a damaged one.
type failingConverter struct{}

func (failingConverter) ToJPEG(context.Context, []byte) ([]byte, error) {
	return nil, errors.New("sips: exit status 1")
}

// fixedConverter converts any HEIC photo to the same JPEG.
type fixedConverter struct{ jpeg []byte }

func (c fixedConverter) ToJPEG(context.Context, []byte) ([]byte, error) { return c.jpeg, nil }

// withConverter rebuilds the Keeper with an image converter, before the
// services are wired.
func (w *sendWorld) withConverter(c ports.ImageConverter) {
	w.keeper = attachment.NewKeeper(w.db, w.blobs, func() ports.AttachmentLimits { return w.limits },
		attachment.WithOnDelete(w.copies.Forget), attachment.WithImageConverter(c), attachment.WithTextExtractor(w.extractor))
	w.manager = nil
}

// model is what the session calls: the scripted model, or a real adapter.
func (w *sendWorld) model() ports.LLM {
	if w.provider != nil {
		return w.provider
	}
	return w.llm
}

// imageLimits are the limits the agent prepares an image for.
func (w *sendWorld) imageLimits() imageprep.Limits {
	caps := w.model().Capabilities()
	return imageprep.Limits{MaxSide: caps.MaxImageSide, MaxBytes: caps.MaxImageBytes}
}

// original returns the stored bytes of a registered attachment.
func (w *sendWorld) original(ctx context.Context, name string) ([]byte, error) {
	info, ok := w.registered[name]
	if !ok {
		return nil, fmt.Errorf("%s is not registered", name)
	}
	return w.blobs.Get(ctx, info.ID)
}

// requestParts are the parts of every message of the last request, in
// order.
func (w *sendWorld) requestParts() ([]ports.Part, error) {
	req, ok := w.llm.LastRequest()
	if !ok {
		return nil, fmt.Errorf("the model received no request (%w)", w.sendErr)
	}
	var parts []ports.Part
	for _, m := range req.Messages {
		parts = append(parts, m.Parts...)
	}
	return parts, nil
}

// sentImage is the image of the named file in the last user message the
// model received: the image part right after its label.
func (w *sendWorld) sentImage(name string) (ports.ImagePart, error) {
	parts, err := w.lastUserParts()
	if err != nil {
		return ports.ImagePart{}, err
	}
	for i, p := range parts {
		if t, ok := p.(ports.TextPart); ok && t.Text == agent.Label(name) && i+1 < len(parts) {
			if img, ok := parts[i+1].(ports.ImagePart); ok {
				return img, nil
			}
		}
	}
	return ports.ImagePart{}, fmt.Errorf("no image after the label of %s in %q", name, parts)
}

func decodedSize(data []byte) (int, int, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return cfg.Width, cfg.Height, err
}

// expectOrdered checks the parts of the last user message against a table
// of (text, value) and (image, file name) rows.
func (w *sendWorld) expectOrdered(ctx context.Context, table *godog.Table) error {
	got, err := w.lastUserParts()
	if err != nil {
		return err
	}
	if len(got) != len(table.Rows) {
		return fmt.Errorf("the model received %d parts, want %d: %q", len(got), len(table.Rows), got)
	}
	for i, row := range table.Rows {
		kind, value := row.Cells[0].Value, row.Cells[1].Value
		switch kind {
		case "text":
			if t, ok := got[i].(ports.TextPart); !ok || t.Text != value {
				return fmt.Errorf("part %d: %q, want the text %q", i, got[i], value)
			}
		case "image":
			data, err := w.original(ctx, value)
			if err != nil {
				return err
			}
			want, err := imageprep.Prepare(data, w.imageLimits())
			if err != nil {
				return err
			}
			img, ok := got[i].(ports.ImagePart)
			if !ok || img.MediaType != want.MediaType || !bytes.Equal(img.Data, want.Data) {
				return fmt.Errorf("part %d is not the prepared image of %s", i, value)
			}
		default:
			return fmt.Errorf("unknown part kind %q", kind)
		}
	}
	return nil
}

// useAdapter serves the model by a real adapter over a replaying transport.
func (w *sendWorld) useAdapter(name string) error {
	transport := &replayTransport{routes: map[string]replay{}}
	client := &http.Client{Transport: transport}
	vault := fakeSecrets{"provider/key": secretValue}
	var fixture string
	switch name {
	case "Anthropic":
		a, err := anthropic.New(vault, anthropic.Config{APIKey: "provider/key", Model: "claude-sonnet-5-5", HTTPClient: client})
		if err != nil {
			return err
		}
		w.provider, transport.adapter, fixture = a, adapterAnthropic, filepath.Join(testdataDirs[adapterAnthropic], "text.sse")
	default:
		caps := openai.DefaultCapabilities()
		// The model declares images and PDF documents.
		caps.Images, caps.PDF = true, true
		a, err := openai.New(vault, openai.Config{BaseURL: openai.LMStudioURL, Model: "local-vision", HTTPClient: client, Capabilities: &caps})
		if err != nil {
			return err
		}
		w.provider, transport.adapter, fixture = a, adapterOpenAI, filepath.Join(testdataDirs[adapterOpenAI], "lmstudio_text.sse")
	}
	body, err := os.ReadFile(fixture) //nolint:gosec // G304: a fixture of the repository
	if err != nil {
		return err
	}
	transport.responses = []replay{{status: http.StatusOK, contentType: "text/event-stream", body: body}}
	w.transport = transport
	w.scripted = true // the adapter answers, not the scripted model
	return nil
}

// sentContent is the content of the last user message of the request the
// adapter sent, as JSON.
func (w *sendWorld) sentContent() ([]any, error) {
	if w.transport == nil {
		return nil, errors.New("no adapter")
	}
	reqs := w.transport.received()
	if len(reqs) == 0 {
		return nil, fmt.Errorf("the provider received no request (%w)", w.sendErr)
	}
	msgs, _ := reqs[len(reqs)-1].body["messages"].([]any)
	for i := len(msgs) - 1; i >= 0; i-- {
		m, _ := msgs[i].(map[string]any)
		if m["role"] == "user" {
			content, ok := m["content"].([]any)
			if !ok {
				return nil, fmt.Errorf("content %v", m["content"])
			}
			return content, nil
		}
	}
	return nil, errors.New("no user message sent")
}

// sentBlock describes one part of the content sent: "text <text>",
// "image block <media type>" (Anthropic) or "data URL <media type>"
// (OpenAI-compatible).
func sentBlock(block any) string {
	b, _ := block.(map[string]any)
	switch b["type"] {
	case "text":
		return fmt.Sprint("text ", b["text"])
	case "image":
		src, _ := b["source"].(map[string]any)
		if src["type"] != "base64" {
			return fmt.Sprint("image block of source ", src["type"])
		}
		return fmt.Sprint("image block ", src["media_type"])
	case "document":
		src, _ := b["source"].(map[string]any)
		return fmt.Sprint("document block ", src["media_type"])
	case "file":
		f, _ := b["file"].(map[string]any)
		data, _ := f["file_data"].(string)
		if !strings.HasPrefix(data, "data:application/pdf;base64,") {
			return fmt.Sprint("file part of data ", data[:min(len(data), 32)])
		}
		return fmt.Sprint("file part ", f["filename"])
	case "image_url":
		u, _ := b["image_url"].(map[string]any)
		url, _ := u["url"].(string)
		mediaType, _, ok := strings.Cut(strings.TrimPrefix(url, "data:"), ";base64,")
		if !ok || !strings.HasPrefix(url, "data:") {
			return "image_url " + url
		}
		return "data URL " + mediaType
	}
	return fmt.Sprint(b)
}

func imageSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	step(sc, `^the user's disk holds the image "([^"]+)" with (.+)$`, func(name, desc string) error {
		return world().writeFile(name, desc)
	})
	step(sc, `^the platform converts HEIC photos to JPEG$`, func() error {
		data, err := encodedJPEG(picture(48, 36))
		world().withConverter(fixedConverter{jpeg: data})
		world().converted = data
		return err
	})
	step(sc, `^the platform cannot convert HEIC photos$`, func() {
		world().withConverter(imageconv.Unavailable{})
	})
	step(sc, `^the blob of "([^"]+)" holds the converted JPEG$`, func(ctx context.Context, name string) error {
		data, err := world().original(ctx, name)
		if err != nil || !bytes.Equal(data, world().converted) {
			return fmt.Errorf("the blob of %s is not the converted JPEG (%w)", name, err)
		}
		return nil
	})
	step(sc, `^the model is (a Claude model|an OpenAI-compatible model)$`, func(which string) {
		caps := anthropic.ModelCapabilities("claude-sonnet-5-5")
		if which != "a Claude model" {
			caps = openai.DefaultCapabilities()
			caps.Images = true
		}
		world().llm.WithCapabilities(caps)
	})
	step(sc, `^the model takes images of at most (\d+) KB$`, func(kb int) {
		world().llm.WithCapabilities(ports.Capabilities{Tools: true, Images: true, MaxImageBytes: int64(kb) << 10, ContextWindow: 200_000})
	})
	step(sc, `^the model takes at most (\d+) KB of images per request$`, func(kb int) {
		world().llm.WithCapabilities(ports.Capabilities{Tools: true, Images: true, MaxRequestImageBytes: int64(kb) << 10, ContextWindow: 200_000})
	})
	step(sc, `^the platform fails to convert HEIC photos$`, func() {
		world().withConverter(failingConverter{})
	})
	step(sc, `^"([^"]+)" reaches the model as the text "([^"]+)"$`, func(name, text string) error {
		parts, err := world().requestParts()
		if err != nil {
			return err
		}
		found := false
		for _, p := range parts {
			if t, ok := p.(ports.TextPart); ok {
				found = found || t.Text == "\n"+text+"\n"
				if t.Text == agent.Label(name) {
					return fmt.Errorf("the image of %s still reaches the model", name)
				}
			}
		}
		if !found {
			return fmt.Errorf("no text %q in %q", text, parts)
		}
		return nil
	})
	step(sc, `^the image of "([^"]+)" reaches the model$`, func(name string) error {
		parts, err := world().requestParts()
		if err != nil {
			return err
		}
		for i, p := range parts {
			if t, ok := p.(ports.TextPart); ok && t.Text == agent.Label(name) && i+1 < len(parts) {
				if _, ok := parts[i+1].(ports.ImagePart); ok {
					return nil
				}
			}
		}
		return fmt.Errorf("no image of %s in %q", name, parts)
	})
	step(sc, `^the message is sent to the model$`, func() error {
		if w := world(); w.sendErr != nil || len(w.llm.Requests()) == 0 {
			return fmt.Errorf("not sent: %w", w.sendErr)
		}
		return nil
	})
	step(sc, `^the model takes at most (\d+) images? per request$`, func(n int) {
		world().llm.WithCapabilities(ports.Capabilities{Tools: true, Images: true, MaxImages: n, ContextWindow: 200_000})
	})
	step(sc, `^the model is served by the (Anthropic|OpenAI-compatible) adapter$`, func(name string) error {
		return world().useAdapter(name)
	})
	step(sc, `^the user sends "([^"]*)" with "([^"]+)", "([^"]+)" and "([^"]+)"$`, func(ctx context.Context, text, a, b, c string) error {
		return world().sendNames(ctx, sendConv, text, a, b, c)
	})
	step(sc, `^the model receives, in order:$`, func(ctx context.Context, table *godog.Table) error {
		return world().expectOrdered(ctx, table)
	})
	step(sc, `^the image of "([^"]+)" reaches the model as "([^"]+)", of (\d+)×(\d+) pixels$`, func(name, mediaType string, width, height int) error {
		img, err := world().sentImage(name)
		if err != nil {
			return err
		}
		w, h, err := decodedSize(img.Data)
		if err != nil || img.MediaType != mediaType || w != width || h != height {
			return fmt.Errorf("%s of %d×%d (%w), want %s of %d×%d", img.MediaType, w, h, err, mediaType, width, height)
		}
		return nil
	})
	step(sc, `^the image of "([^"]+)" that reaches the model is red$`, func(name string) error {
		img, err := world().sentImage(name)
		if err != nil {
			return err
		}
		m, _, err := image.Decode(bytes.NewReader(img.Data))
		if err != nil {
			return err
		}
		if r, g, b, _ := m.At(8, 8).RGBA(); r>>8 < 250 || g>>8 > 5 || b>>8 > 5 {
			return fmt.Errorf("the pixel is %d,%d,%d", r>>8, g>>8, b>>8)
		}
		return nil
	})
	step(sc, `^the image of "([^"]+)" reaches the model in at most (\d+) KB, base64-encoded$`, func(name string, kb int) error {
		img, err := world().sentImage(name)
		if err != nil {
			return err
		}
		if n := base64.StdEncoding.EncodedLen(len(img.Data)); n > kb<<10 {
			return fmt.Errorf("%d bytes base64-encoded", n)
		}
		return nil
	})
	step(sc, `^the image of "([^"]+)" that reaches the model keeps the aspect ratio of (\d+)×(\d+)$`, func(name string, ow, oh int) error {
		img, err := world().sentImage(name)
		if err != nil {
			return err
		}
		w, h, err := decodedSize(img.Data)
		if err != nil {
			return err
		}
		if d := w*oh - h*ow; w >= ow || d < -ow || d > ow {
			return fmt.Errorf("%d×%d is not a downscaled %d×%d", w, h, ow, oh)
		}
		return nil
	})
	step(sc, `^the image of "([^"]+)" that reaches the model carries no EXIF metadata$`, func(name string) error {
		img, err := world().sentImage(name)
		if err != nil {
			return err
		}
		if bytes.Contains(img.Data, []byte("Exif")) || bytes.Contains(img.Data, []byte(exifCamera)) || hasAPP1(img.Data) {
			return errors.New("the image sent carries EXIF metadata")
		}
		return nil
	})
	step(sc, `^the blob of "([^"]+)" still holds the original bytes with their EXIF metadata$`, func(ctx context.Context, name string) error {
		data, err := world().original(ctx, name)
		if err != nil {
			return err
		}
		if !bytes.Equal(data, world().contents[name]) || !bytes.Contains(data, []byte(exifCamera)) {
			return errors.New("the stored original changed")
		}
		return nil
	})
	step(sc, `^the model was called once only$`, func() error {
		if n := len(world().llm.Requests()); n != 1 {
			return fmt.Errorf("the model was called %d times", n)
		}
		return nil
	})
	step(sc, `^the request sent to the provider holds, in order:$`, func(table *godog.Table) error {
		content, err := world().sentContent()
		if err != nil {
			return err
		}
		if len(content) != len(table.Rows) {
			return fmt.Errorf("sent %d parts, want %d: %v", len(content), len(table.Rows), content)
		}
		for i, row := range table.Rows {
			if got, want := sentBlock(content[i]), row.Cells[0].Value+" "+row.Cells[1].Value; got != want {
				return fmt.Errorf("part %d: %s, want %s", i, got, want)
			}
		}
		return nil
	})
}

// hasAPP1 tells whether a JPEG holds an APP1 segment (EXIF, XMP) before its
// image data.
func hasAPP1(data []byte) bool {
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return false
	}
	for pos := 2; pos+4 <= len(data) && data[pos] == 0xff; {
		marker := data[pos+1]
		if marker == 0xda {
			return false
		}
		if marker == 0xe1 {
			return true
		}
		pos += 2 + int(binary.BigEndian.Uint16(data[pos+2:pos+4]))
	}
	return false
}
