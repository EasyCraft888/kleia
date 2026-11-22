// Package imageprep turns an attached image into what a vision model
// accepts (ADR 0030): decoded from PNG, JPEG, GIF (first frame) or WebP,
// downscaled to the provider's long side and byte limits with its aspect
// ratio kept, its EXIF orientation applied, then always re-encoded, so no
// metadata (location, device) reaches the model. Pure computation: no I/O,
// no clock.
package imageprep

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"

	// The decoders image.Decode knows, beside png and jpeg.
	_ "image/gif"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// The defaults, when the model does not tell its limits.
const (
	// DefaultMaxSide is the long side of an image sent to a model that
	// does not tell its own.
	DefaultMaxSide = 2048
	// DefaultMaxBytes is the size of an image sent to a model that does
	// not tell its own.
	DefaultMaxBytes int64 = 20 << 20
	// MaxPixels bounds the images Kleia decodes: a bigger one (a
	// decompression bomb, a gigapixel scan) is refused from its header.
	MaxPixels = 40_000_000
	// MaxDecodes is how many images are decoded at once, process-wide: a
	// decoded image takes up to 4 bytes per pixel.
	MaxDecodes = 2
	// Quality is the JPEG quality of an image sent to a model.
	Quality = 85
)

// Bounds of the search for an encoding under the byte limit: the JPEG
// quality goes down by qualityStep to minQuality, then the sides shrink by
// a quarter, maxAttempts encodings at most.
const (
	minQuality  = 55
	qualityStep = 15
	maxAttempts = 10
)

// decodes are the slots of the images being prepared.
var decodes = make(chan struct{}, MaxDecodes)

// ErrUnreadable reports bytes that are not an image of a format Kleia
// decodes, or are corrupt.
var ErrUnreadable = errors.New("imageprep: unreadable image")

// TooLargeError reports an image of more than MaxPixels pixels, or one
// that no encoding fits within the byte limit.
type TooLargeError struct{ Width, Height int }

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("imageprep: image of %d×%d too large", e.Width, e.Height)
}

// Limits are the limits of a model on one image; a zero field takes its
// default.
type Limits struct {
	MaxSide  int   // long side, in pixels
	MaxBytes int64 // size, counted base64-encoded as it is sent
}

func (l Limits) withDefaults() Limits {
	if l.MaxSide <= 0 {
		l.MaxSide = DefaultMaxSide
	}
	if l.MaxBytes <= 0 {
		l.MaxBytes = DefaultMaxBytes
	}
	return l
}

// Image is an image prepared for a model.
type Image struct {
	MediaType     string
	Data          []byte
	Width, Height int
}

// Check reads the header of an image only: its size and format. An image
// over MaxPixels is a TooLargeError, one Kleia cannot decode ErrUnreadable.
func Check(data []byte) (width, height int, err error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, ErrUnreadable
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return cfg.Width, cfg.Height, &TooLargeError{Width: cfg.Width, Height: cfg.Height}
	}
	return cfg.Width, cfg.Height, nil
}

// Prepare decodes an image and re-encodes it within the limits: its long
// side at most MaxSide, its encoded size at most MaxBytes. A JPEG keeps
// JPEG (quality Quality); a PNG, a GIF (its first frame) and a WebP with
// transparency become PNG, an opaque WebP JPEG. A PNG over the byte limit
// becomes JPEG when it is opaque; then the JPEG quality goes down, then the
// sides, a bounded number of times. The image is scaled and oriented once
// per size tried; only the encoding is redone as the quality goes down. At
// most MaxDecodes images are prepared at once, process-wide.
func Prepare(data []byte, limits Limits) (Image, error) {
	limits = limits.withDefaults()
	w, h, err := Check(data)
	if err != nil {
		return Image{}, err
	}
	decodes <- struct{}{}
	defer func() { <-decodes }()
	src, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Image{}, ErrUnreadable
	}
	orientation := 1
	if format == "jpeg" {
		orientation = Orientation(data)
	}
	asPNG := format != "jpeg" && (format != "webp" || !opaque(src))
	tw, th := fit(w, h, limits.MaxSide)
	quality := Quality
	attempts := 0
	for attempts < maxAttempts {
		out := orient(scale(src, tw, th), orientation)
		for attempts < maxAttempts {
			attempts++
			encoded, mediaType, err := encode(out, asPNG, quality)
			if err != nil {
				return Image{}, err
			}
			if int64(base64.StdEncoding.EncodedLen(len(encoded))) <= limits.MaxBytes {
				b := out.Bounds()
				return Image{MediaType: mediaType, Data: encoded, Width: b.Dx(), Height: b.Dy()}, nil
			}
			if asPNG && opaque(out) {
				asPNG = false
				continue
			}
			if !asPNG && quality > minQuality {
				quality -= qualityStep
				continue
			}
			break
		}
		tw, th = max(tw*3/4, 1), max(th*3/4, 1)
	}
	return Image{}, &TooLargeError{Width: w, Height: h}
}

// PreparedSize is the size Prepare gives a w×h image within the limits,
// before any downscaling for the byte limit: its long side at most
// MaxSide.
func PreparedSize(w, h int, limits Limits) (int, int) {
	return fit(w, h, limits.withDefaults().MaxSide)
}

// fit returns the sides of a w×h image whose long side is at most side,
// with its aspect ratio kept.
func fit(w, h, side int) (int, int) {
	long := max(w, h)
	if long <= side {
		return w, h
	}
	return max((w*side+long/2)/long, 1), max((h*side+long/2)/long, 1)
}

// scale resizes src to w×h; an image already of that size is returned as is.
func scale(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	if b.Dx() == w && b.Dy() == h {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

func opaque(img image.Image) bool {
	o, ok := img.(interface{ Opaque() bool })
	return ok && o.Opaque()
}

// encode writes an image as PNG or JPEG: never its metadata, which the
// encoders do not write.
func encode(img image.Image, asPNG bool, quality int) ([]byte, string, error) {
	var b bytes.Buffer
	if asPNG {
		if err := png.Encode(&b, img); err != nil {
			return nil, "", fmt.Errorf("imageprep: %w", err)
		}
		return b.Bytes(), "image/png", nil
	}
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, "", fmt.Errorf("imageprep: %w", err)
	}
	return b.Bytes(), "image/jpeg", nil
}
