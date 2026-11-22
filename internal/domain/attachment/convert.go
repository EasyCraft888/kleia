package attachment

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// mediaHEIC is what Detect reports for a HEIC or HEIF photo.
const mediaHEIC = "image/heic"

// WithImageConverter converts the HEIC/HEIF photos the user attaches to
// JPEG, where the platform has a converter: the blob is the JPEG, named
// after the photo with a ".jpg" extension, so the interface shows it and
// every model reads it. Without a converter, or where it is unavailable,
// such a photo is attachment.unsupported_type; a conversion that fails or
// times out is attachment.conversion_failed.
func WithImageConverter(c ports.ImageConverter) KeeperOption {
	return func(k *Keeper) { k.converter = c }
}

// convert returns the files with their HEIC photos converted to JPEG; any
// other file is kept as is. It runs before the Keeper's lock: a conversion
// takes a moment.
func (k *Keeper) convert(ctx context.Context, files []File) ([]File, error) {
	if k.converter == nil {
		return files, nil
	}
	out := make([]File, len(files))
	for i, f := range files {
		out[i] = f
		if sniff(f.Data) != mediaHEIC {
			continue
		}
		data, err := k.converter.ToJPEG(ctx, f.Data)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("attachment: %w", ctxErr)
		}
		if errors.Is(err, ports.ErrConversionUnavailable) {
			return nil, fmt.Errorf("attachment: %w", errcode.Wrap(errcode.AttachmentUnsupportedType, err, "name", f.Name, "mediaType", mediaHEIC))
		}
		if err != nil || sniff(data) != "image/jpeg" {
			// The converter failed (or timed out) on this photo.
			return nil, fmt.Errorf("attachment: %w", errcode.Wrap(errcode.AttachmentConversionFailed, err, "name", f.Name))
		}
		out[i] = File{Name: JPEGName(f.Name), Data: data}
	}
	return out, nil
}

// JPEGName is the name of a photo converted to JPEG: its HEIC or HEIF
// extension replaced by ".jpg", or ".jpg" appended.
func JPEGName(name string) string {
	ext := filepath.Ext(name)
	switch strings.ToLower(ext) {
	case ".heic", ".heif", ".hif":
		return strings.TrimSuffix(name, ext) + ".jpg"
	}
	return name + ".jpg"
}
