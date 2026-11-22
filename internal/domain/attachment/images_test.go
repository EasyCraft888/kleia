package attachment_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// bomb is the header of a PNG claiming w×h pixels, without its data.
func bomb(t *testing.T, w, h uint32) []byte {
	t.Helper()
	header := pngBytes(t, 1, 1)[:33]
	binary.BigEndian.PutUint32(header[16:], w)
	binary.BigEndian.PutUint32(header[20:], h)
	binary.BigEndian.PutUint32(header[29:], crc32.ChecksumIEEE(header[12:29]))
	return header
}

// heic is the start of a HEIC photo, as Detect sees it.
var heic = []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic")

// An image is checked from its header when it is attached: a bomb or a
// corrupt header is refused with a code, and nothing is stored.
func TestAddChecksTheImageHeader(t *testing.T) {
	for _, tc := range []struct {
		data []byte
		want string
	}{
		{bomb(t, 10000, 6000), "attachment.image_too_large map[height:6000 name:x.png width:10000]"},
		{[]byte("\x89PNG\r\n\x1a\nnot an image"), "attachment.image_unreadable map[name:x.png]"},
	} {
		store := &memBlobs{blobs: map[string][]byte{}}
		_, err := attachment.Add(context.Background(), store, ports.AttachmentLimits{}, nil, attachment.File{Name: "x.png", Data: tc.data})
		coded, ok := errcode.As(err)
		if !ok || fmt.Sprint(coded.Code, " ", coded.Params) != tc.want || len(store.blobs) != 0 {
			t.Errorf("error %v, want %s", err, tc.want)
		}
	}
	if _, err := attachment.Add(context.Background(), &memBlobs{blobs: map[string][]byte{}}, ports.AttachmentLimits{}, nil, attachment.File{Name: "ok.png", Data: pngBytes(t, 3, 2)}); err != nil {
		t.Errorf("a valid image: %v", err)
	}
}

// fakeConverter converts to a fixed JPEG, or fails.
type fakeConverter struct {
	out   []byte
	err   error
	calls int
}

func (f *fakeConverter) ToJPEG(context.Context, []byte) ([]byte, error) {
	f.calls++
	return f.out, f.err
}

// A HEIC photo is stored converted to JPEG, named .jpg; without a
// converter, or when it fails, it is attachment.unsupported_type.
func TestRegisterConvertsHEIC(t *testing.T) {
	ctx := context.Background()
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 4, 3)), nil); err != nil {
		t.Fatal(err)
	}
	conv := &fakeConverter{out: jpg.Bytes()}
	blobs := newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(newMemConvs(), blobs, nil, attachment.WithImageConverter(conv))
	parts, err := k.Register(ctx, attachment.File{Name: "IMG_0001.HEIC", Data: heic}, text("a.txt", "a"))
	if err != nil {
		t.Fatal(err)
	}
	if p := parts[0]; p.Name != "IMG_0001.jpg" || p.MediaType != "image/jpeg" || p.Kind != ports.AttachmentImage || p.Size != int64(jpg.Len()) {
		t.Errorf("part %+v", p)
	}
	if conv.calls != 1 {
		t.Errorf("%d conversions", conv.calls)
	}
	for name, k := range map[string]*attachment.Keeper{
		"no converter": attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), nil),
		"unavailable":  attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), nil, attachment.WithImageConverter(&fakeConverter{err: ports.ErrConversionUnavailable})),
	} {
		_, err := k.Register(ctx, attachment.File{Name: "IMG_0001.HEIC", Data: heic})
		if c := code(t, err); c.Code != errcode.AttachmentUnsupportedType || c.Params["name"] != "IMG_0001.HEIC" || c.Params["mediaType"] != "image/heic" {
			t.Errorf("%s: %v", name, c)
		}
	}
	for name, k := range map[string]*attachment.Keeper{
		"failed":     attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), nil, attachment.WithImageConverter(&fakeConverter{err: errors.New("sips: exit status 1")})),
		"not a JPEG": attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), nil, attachment.WithImageConverter(&fakeConverter{out: []byte("garbage")})),
	} {
		_, err := k.Register(ctx, attachment.File{Name: "IMG_0001.HEIC", Data: heic})
		if c := code(t, err); c.Code != errcode.AttachmentConversionFailed || fmt.Sprint(c.Params) != "map[name:IMG_0001.HEIC]" {
			t.Errorf("%s: %v", name, c)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := k.Register(cancelled, attachment.File{Name: "b.heic", Data: heic}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestJPEGName(t *testing.T) {
	for in, want := range map[string]string{
		"IMG_0001.HEIC": "IMG_0001.jpg", "photo.heif": "photo.jpg", "a.hif": "a.jpg", "noext": "noext.jpg", "x.png": "x.png.jpg",
	} {
		if got := attachment.JPEGName(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
