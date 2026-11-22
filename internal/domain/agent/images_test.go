package agent_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

func picture(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 90, A: 255})
		}
	}
	return img
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, picture(w, h)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, picture(w, h), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// describe names the parts of a request: "text <text>" or
// "<media type> <width>×<height>" for an image, decoded.
func describe(t *testing.T, parts []ports.Part) []string {
	t.Helper()
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		switch p := p.(type) {
		case ports.TextPart:
			out = append(out, "text "+p.Text)
		case ports.ImagePart:
			cfg, _, err := image.DecodeConfig(bytes.NewReader(p.Data))
			if err != nil {
				t.Fatalf("image not decodable: %v", err)
			}
			out = append(out, fmt.Sprintf("%s %d×%d", p.MediaType, cfg.Width, cfg.Height))
		default:
			out = append(out, fmt.Sprintf("%T", p))
		}
	}
	return out
}

func image1(id, name string) ports.AttachmentPart {
	return ports.AttachmentPart{ID: id, Name: name, MediaType: "image/png", Kind: ports.AttachmentImage}
}

// An image over the model's long side is downscaled; with no side known,
// the default applies.
func TestImagesAreDownscaledToTheModelsSide(t *testing.T) {
	for _, tc := range []struct {
		side int
		want string
	}{{100, "image/png 100×50"}, {0, "image/png 2048×1024"}} {
		llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{Images: true, MaxImageSide: tc.side})
		a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(memBlobs{"big": pngOf(t, 2400, 1200)}))
		if err := a.Send(context.Background(), &ports.Conversation{}, "", image1("big", "big.png")); err != nil {
			t.Fatal(err)
		}
		req, _ := llm.LastRequest()
		if got := describe(t, req.Messages[0].Parts); len(got) != 2 || got[1] != tc.want {
			t.Errorf("side %d: %v", tc.side, got)
		}
	}
}

// The new message alone over the model's image count, or once prepared
// over its byte budget, is refused before it is added; a model that does
// not tell its limits takes them all.
func TestNewImagesOverTheLimitsAreRefused(t *testing.T) {
	blobs := memBlobs{"a": pngOf(t, 2, 2), "b": pngOf(t, 3, 3), "c": pngOf(t, 4, 4)}
	for _, tc := range []struct {
		caps ports.Capabilities
		want string
	}{
		{ports.Capabilities{Images: true, MaxImages: 2}, "attachment.too_many_images map[count:3 limit:2 model:small-vision]"},
		{ports.Capabilities{Images: true, MaxRequestImageBytes: 100}, "attachment.images_too_large map[limit:100 model:small-vision size:"},
	} {
		llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(tc.caps)
		a, _ := agent.New(llm, nil, agent.Config{Model: "small-vision"}, agent.WithBlobs(blobs))
		conv := &ports.Conversation{}
		err := a.Send(context.Background(), conv, "", image1("a", "a.png"), image1("b", "b.png"), image1("c", "c.png"))
		coded, ok := errcode.As(err)
		if !ok || !strings.HasPrefix(fmt.Sprint(coded.Code, " ", coded.Params), tc.want) {
			t.Errorf("error %v, want %s", err, tc.want)
		}
		if len(conv.Messages) != 0 || len(llm.Requests()) != 0 {
			t.Errorf("messages %d, requests %d", len(conv.Messages), len(llm.Requests()))
		}
	}
	llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{Images: true})
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(blobs))
	if err := a.Send(context.Background(), &ports.Conversation{}, "", image1("a", "a.png"), image1("b", "b.png"), image1("c", "c.png")); err != nil {
		t.Errorf("no limit: %v", err)
	}
}

// Earlier images over the model's limits are left out of the request, the
// oldest first, as a placeholder; the user is told once per Send; the
// conversation keeps them.
func TestEarlierImagesOverTheLimitsAreTrimmed(t *testing.T) {
	blobs := memBlobs{"a": pngOf(t, 2, 2), "b": pngOf(t, 3, 3), "c": pngOf(t, 4, 4)}
	user := func(parts ...ports.Part) ports.Message {
		return ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: parts}
	}
	small := sentLen(t, blobs["b"]) + sentLen(t, blobs["c"])
	for name, caps := range map[string]ports.Capabilities{
		"count": {Images: true, MaxImages: 2},
		"bytes": {Images: true, MaxRequestImageBytes: small},
	} {
		llm := llmtest.New(llmtest.Calls("", llmtest.Call("t1", "x", `{}`)), llmtest.Text("ok")).WithCapabilities(caps)
		var notices []agent.Notice
		hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
			if n, ok := e.(agent.Notice); ok {
				notices = append(notices, n)
			}
		})
		a, _ := agent.New(llm, nil, agent.Config{Model: "vision"}, agent.WithBlobs(blobs), agent.WithHub(hub))
		conv := &ports.Conversation{Messages: []ports.Message{
			user(ports.TextPart{Text: "first"}, image1("a", "a.png"), ports.ImagePart{MediaType: "image/png", Data: blobs["a"]}),
			{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "seen"}}},
			user(image1("b", "b.png")),
		}}
		if err := a.Send(context.Background(), conv, "and this?", image1("c", "c.png")); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		req, _ := llm.LastRequest()
		want := [][]string{
			{"text first", "text \n" + agent.OverLimit("a.png") + "\n", "text \n" + agent.OverLimit("") + "\n"},
			{"text seen"},
			{"text [image: b.png]", "image/png 3×3"},
			{"text and this?", "text [image: c.png]", "image/png 4×4"},
		}
		for i := range want {
			if got := describe(t, req.Messages[i].Parts); fmt.Sprint(got) != fmt.Sprint(want[i]) {
				t.Errorf("%s: message %d: %q, want %q", name, i, got, want[i])
			}
		}
		if len(notices) != 1 || notices[0].Code != errcode.AttachmentImagesTrimmed ||
			fmt.Sprint(notices[0].Params) != "map[count:1 model:vision names:a.png]" {
			t.Errorf("%s: notices %+v", name, notices)
		}
		if !reflect.DeepEqual(conv.Messages[0].Parts[1], ports.Part(image1("a", "a.png"))) {
			t.Errorf("%s: the conversation lost its image", name)
		}
	}
}

// A text-only message goes through whatever the images of the history: a
// conversation switched to a model with fewer images is never stuck.
func TestTextAfterManyImagesGoesThrough(t *testing.T) {
	blobs := memBlobs{"a": pngOf(t, 2, 2), "b": pngOf(t, 3, 3)}
	llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{Images: true, MaxImages: 1})
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(blobs))
	conv := &ports.Conversation{Messages: []ports.Message{
		{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{image1("a", "a.png"), image1("b", "b.png")}},
	}}
	if err := a.Send(context.Background(), conv, "and now?"); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	if got := describe(t, req.Messages[0].Parts); fmt.Sprint(got) != fmt.Sprint([]string{"text \n" + agent.OverLimit("a.png") + "\n", "text [image: b.png]", "image/png 3×3"}) {
		t.Errorf("%q", got)
	}
}

func sentLen(t *testing.T, data []byte) int64 {
	t.Helper()
	return int64(base64.StdEncoding.EncodedLen(len(data)))
}

// An image Kleia cannot decode, or one too large to fit, refuses the
// message with a code naming the file.
func TestUnpreparableImagesAreRefused(t *testing.T) {
	for _, tc := range []struct {
		data []byte
		caps ports.Capabilities
		want string
	}{
		{[]byte("\x89PNG\r\n\x1a\nnot really"), ports.Capabilities{Images: true}, "attachment.image_unreadable map[name:x.png]"},
		{pngOf(t, 60, 40), ports.Capabilities{Images: true, MaxImageBytes: 8}, "attachment.image_too_large map[height:40 name:x.png width:60]"},
	} {
		llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(tc.caps)
		a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(memBlobs{"x": tc.data}))
		err := a.Send(context.Background(), &ports.Conversation{}, "", image1("x", "x.png"))
		coded, ok := errcode.As(err)
		if !ok || fmt.Sprint(coded.Code, " ", coded.Params) != tc.want {
			t.Errorf("error %v, want %s", err, tc.want)
		}
	}
}

// counting counts the reads of a store.
type counting struct {
	memBlobs
	gets int
}

func (c *counting) Get(ctx context.Context, id string) ([]byte, error) {
	c.gets++
	return c.memBlobs.Get(ctx, id)
}

// A prepared image is kept across Sends: the history does not read its
// blob again. A blob deleted since is not sent from the cache.
func TestPreparedImagesAreCachedAcrossSends(t *testing.T) {
	blobs := &counting{memBlobs: memBlobs{"a": pngOf(t, 4, 4)}}
	cache := agent.NewImageCache(agent.DefaultImageCacheBytes)
	llm := llmtest.New(llmtest.Text("ok"), llmtest.Text("ok"), llmtest.Text("ok"))
	conv := &ports.Conversation{}
	for i, att := range [][]ports.Part{{image1("a", "a.png")}, nil} {
		a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(blobs), agent.WithImageCache(cache))
		if err := a.Send(context.Background(), conv, fmt.Sprint("turn ", i), att...); err != nil {
			t.Fatal(err)
		}
	}
	if blobs.gets != 1 {
		t.Errorf("%d reads of the blob", blobs.gets)
	}
	delete(blobs.memBlobs, "a")
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(blobs), agent.WithImageCache(cache))
	if err := a.Send(context.Background(), conv, "again"); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	if got := describe(t, req.Messages[0].Parts); fmt.Sprint(got) != fmt.Sprint([]string{"text turn 0", "text \n" + agent.Missing("a.png") + "\n"}) {
		t.Errorf("deleted blob: %q", got)
	}
	blobs.memBlobs["broken"] = nil
	a, _ = agent.New(llm, nil, agent.Config{}, agent.WithBlobs(memBlobs{}), agent.WithImageCache(cache))
	if err := a.Send(context.Background(), &ports.Conversation{}, "", image1("broken", "b.png")); err == nil {
		t.Error("a store failure is not an error")
	}
}

// The cache keeps the most recently used images within its size.
func TestImageCacheEvictsTheLeastRecentlyUsed(t *testing.T) {
	small := pngOf(t, 2, 2)
	noise := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	_, _ = rand.Read(noise.Pix) // incompressible
	var big bytes.Buffer
	if err := png.Encode(&big, noise); err != nil {
		t.Fatal(err)
	}
	blobs := &counting{memBlobs: memBlobs{"a": small, "b": small, "huge": big.Bytes()}}
	cache := agent.NewImageCache(int64(len(small)) * 3)
	send := func(id string) {
		t.Helper()
		a, _ := agent.New(llmtest.New(llmtest.Text("ok")), nil, agent.Config{}, agent.WithBlobs(blobs), agent.WithImageCache(cache))
		if err := a.Send(context.Background(), &ports.Conversation{}, "", image1(id, id+".png")); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"a", "b", "a", "huge", "a", "b"} {
		send(id)
	}
	// a, b: read once each; huge: larger than the cache, never kept, but
	// prepared once for its Send all the same.
	if blobs.gets != 3 {
		t.Errorf("%d reads", blobs.gets)
	}
}
