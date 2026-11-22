package imageprep_test

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/easycraft/kleia/internal/domain/attachment/imageprep"
)

// gradient is an opaque w×h image whose pixels all differ: it does not
// compress to nothing.
func gradient(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{R: uint8(x * 7), G: uint8(y * 13), B: uint8((x ^ y) * 3), A: 255})
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// withExif inserts after the SOI of a JPEG an APP1 Exif segment holding
// the orientation and a camera make, as a phone writes them.
func withExif(jpg []byte, orientation uint16, order binary.ByteOrder) []byte {
	var tiff bytes.Buffer
	if order == binary.LittleEndian {
		tiff.WriteString("II")
	} else {
		tiff.WriteString("MM")
	}
	_ = binary.Write(&tiff, order, uint16(42))
	_ = binary.Write(&tiff, order, uint32(8))
	_ = binary.Write(&tiff, order, uint16(2)) // two entries
	// Make (0x010f), ASCII, 4 bytes inline: "Acme".
	_ = binary.Write(&tiff, order, []uint16{0x010f, 2})
	_ = binary.Write(&tiff, order, uint32(4))
	tiff.WriteString("Acme")
	// Orientation (0x0112), SHORT, 1 value.
	_ = binary.Write(&tiff, order, []uint16{0x0112, 3})
	_ = binary.Write(&tiff, order, uint32(1))
	_ = binary.Write(&tiff, order, []uint16{orientation, 0})
	_ = binary.Write(&tiff, order, uint32(0))
	body := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	seg := []byte{0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2))
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	out = append(out, body...)
	return append(out, jpg[2:]...)
}

func decode(t *testing.T, img imageprep.Image) image.Image {
	t.Helper()
	m, format, err := image.Decode(bytes.NewReader(img.Data))
	if err != nil {
		t.Fatal(err)
	}
	if "image/"+format != img.MediaType {
		t.Errorf("format %s, media type %s", format, img.MediaType)
	}
	if b := m.Bounds(); b.Dx() != img.Width || b.Dy() != img.Height {
		t.Errorf("decoded %v, reported %d×%d", b, img.Width, img.Height)
	}
	return m
}

// An image over the long side is downscaled with its aspect ratio kept; one
// within the limits keeps its size. Both are re-encoded.
func TestPrepareDownscalesToTheLongSide(t *testing.T) {
	for _, tc := range []struct {
		name          string
		w, h, side    int
		wantW, wantH  int
		wantMediaType string
	}{
		{"landscape", 400, 300, 200, 200, 150, "image/png"},
		{"portrait", 300, 400, 200, 150, 200, "image/png"},
		{"within", 120, 80, 200, 120, 80, "image/png"},
	} {
		data := encodePNG(t, gradient(tc.w, tc.h))
		got, err := imageprep.Prepare(data, imageprep.Limits{MaxSide: tc.side})
		if err != nil {
			t.Fatal(err)
		}
		if got.Width != tc.wantW || got.Height != tc.wantH || got.MediaType != tc.wantMediaType {
			t.Errorf("%s: %d×%d %s", tc.name, got.Width, got.Height, got.MediaType)
		}
		decode(t, got)
	}
}

// The EXIF orientation is applied, whatever the byte order, and the bytes
// sent carry no EXIF segment.
func TestPrepareAppliesTheOrientationAndDropsExif(t *testing.T) {
	src := gradient(40, 20)
	// A marker pixel in the top-left corner.
	src.Set(0, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	for _, tc := range []struct {
		orientation  uint16
		order        binary.ByteOrder
		wantW, wantH int
		corner       image.Point // where the marker lands
	}{
		{1, binary.BigEndian, 40, 20, image.Pt(0, 0)},
		{2, binary.LittleEndian, 40, 20, image.Pt(39, 0)},
		{3, binary.BigEndian, 40, 20, image.Pt(39, 19)},
		{4, binary.LittleEndian, 40, 20, image.Pt(0, 19)},
		{5, binary.BigEndian, 20, 40, image.Pt(0, 0)},
		{6, binary.LittleEndian, 20, 40, image.Pt(19, 0)},
		{7, binary.BigEndian, 20, 40, image.Pt(19, 39)},
		{8, binary.LittleEndian, 20, 40, image.Pt(0, 39)},
	} {
		data := withExif(encodeJPEG(t, src), tc.orientation, tc.order)
		if got := imageprep.Orientation(data); got != int(tc.orientation) {
			t.Fatalf("orientation %d read as %d", tc.orientation, got)
		}
		got, err := imageprep.Prepare(data, imageprep.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		if got.Width != tc.wantW || got.Height != tc.wantH || got.MediaType != "image/jpeg" {
			t.Errorf("orientation %d: %d×%d %s", tc.orientation, got.Width, got.Height, got.MediaType)
		}
		if bytes.Contains(got.Data, []byte("Exif")) || bytes.Contains(got.Data, []byte("Acme")) {
			t.Errorf("orientation %d: EXIF sent", tc.orientation)
		}
		m := decode(t, got)
		if r, g, b, _ := m.At(tc.corner.X, tc.corner.Y).RGBA(); r>>8 < 200 || g>>8 < 200 || b>>8 < 200 {
			t.Errorf("orientation %d: the marker is not at %v", tc.orientation, tc.corner)
		}
	}
}

// Headers that do not hold a readable orientation give 1.
func TestOrientationOfOddHeaders(t *testing.T) {
	jpg := encodeJPEG(t, gradient(4, 4))
	valid := withExif(jpg, 6, binary.BigEndian)
	for name, data := range map[string][]byte{
		"not a JPEG":     []byte("\x89PNG\r\n\x1a\n"),
		"no EXIF":        jpg,
		"truncated":      valid[:20],
		"bad byte order": bytes.Replace(valid, []byte("MM"), []byte("XX"), 1),
		"bad value":      withExif(jpg, 9, binary.BigEndian),
		"bad segment":    append([]byte{0xff, 0xd8, 0xff, 0xe1, 0xff, 0xff}, jpg[2:]...),
	} {
		if got := imageprep.Orientation(data); got != 1 {
			t.Errorf("%s: %d", name, got)
		}
	}
}

// A GIF gives its first frame as PNG; transparency is kept.
func TestPrepareGIFAndTransparency(t *testing.T) {
	pal := color.Palette{color.Transparent, color.White, color.Black}
	first := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	first.SetColorIndex(1, 1, 1)
	second := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	second.SetColorIndex(1, 1, 2)
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{10, 10}}); err != nil {
		t.Fatal(err)
	}
	got, err := imageprep.Prepare(b.Bytes(), imageprep.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	m := decode(t, got)
	if got.MediaType != "image/png" {
		t.Errorf("media type %s", got.MediaType)
	}
	if r, _, _, _ := m.At(1, 1).RGBA(); r>>8 != 255 {
		t.Error("not the first frame")
	}
	if _, _, _, a := m.At(0, 0).RGBA(); a != 0 {
		t.Error("transparency lost")
	}
}

// A WebP is decoded; with transparency it becomes PNG.
func TestPrepareWebP(t *testing.T) {
	webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	got, err := imageprep.Prepare(webp, imageprep.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if got.MediaType != "image/png" || got.Width != 1 {
		t.Errorf("%+v", got)
	}
}

// Over the byte limit, an opaque PNG becomes JPEG, then the quality and the
// sides go down until it fits; when nothing fits, TooLargeError.
func TestPrepareFitsTheByteLimit(t *testing.T) {
	data := encodePNG(t, gradient(300, 200))
	// The limit follows the PNG: its size depends on the Go version's encoder.
	limit := int64(base64.StdEncoding.EncodedLen(len(data))) / 2
	got, err := imageprep.Prepare(data, imageprep.Limits{MaxBytes: limit})
	if err != nil {
		t.Fatal(err)
	}
	if got.MediaType != "image/jpeg" || int64(base64.StdEncoding.EncodedLen(len(got.Data))) > limit {
		t.Errorf("%s of %d bytes", got.MediaType, len(got.Data))
	}
	if d := got.Width*200 - got.Height*300; d < -300 || d > 300 {
		t.Errorf("aspect ratio lost: %d×%d", got.Width, got.Height)
	}
	var tooLarge *imageprep.TooLargeError
	if _, err := imageprep.Prepare(data, imageprep.Limits{MaxBytes: 10}); !errors.As(err, &tooLarge) || tooLarge.Width != 300 {
		t.Errorf("error %v", err)
	}
}

// The pixel cap is checked on the header, before decoding; what is not an
// image is ErrUnreadable.
func TestCheck(t *testing.T) {
	// A PNG header claiming 10000×10000 pixels, with no data.
	header := encodePNG(t, gradient(1, 1))[:33]
	binary.BigEndian.PutUint32(header[16:], 10000)
	binary.BigEndian.PutUint32(header[20:], 10000)
	binary.BigEndian.PutUint32(header[29:], crc32.ChecksumIEEE(header[12:29]))
	var tooLarge *imageprep.TooLargeError
	if _, _, err := imageprep.Check(header); !errors.As(err, &tooLarge) || tooLarge.Width != 10000 || tooLarge.Height != 10000 {
		t.Errorf("bomb: %v", err)
	}
	if _, err := imageprep.Prepare(header, imageprep.Limits{}); !errors.As(err, &tooLarge) {
		t.Errorf("bomb prepared: %v", err)
	}
	if _, _, err := imageprep.Check([]byte("\x89PNG\r\n\x1a\nnope")); !errors.Is(err, imageprep.ErrUnreadable) {
		t.Errorf("garbage: %v", err)
	}
	// A valid header over a corrupt body.
	truncated := encodePNG(t, gradient(50, 50))[:60]
	if _, err := imageprep.Prepare(truncated, imageprep.Limits{}); !errors.Is(err, imageprep.ErrUnreadable) {
		t.Errorf("truncated: %v", err)
	}
	if (&imageprep.TooLargeError{Width: 1, Height: 2}).Error() == "" {
		t.Error("no message")
	}
}

// Images prepared at once wait for a decode slot: all are prepared.
func TestPrepareConcurrently(t *testing.T) {
	data := encodePNG(t, gradient(300, 200))
	errs := make(chan error, 3*imageprep.MaxDecodes)
	for range cap(errs) {
		go func() {
			_, err := imageprep.Prepare(data, imageprep.Limits{MaxSide: 100})
			errs <- err
		}()
	}
	for range cap(errs) {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}
