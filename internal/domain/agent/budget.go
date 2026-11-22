package agent

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// OverLimit is the text the model reads in place of an earlier image left
// out of a request over the model's image limits ("" for an inline image,
// which has no name).
func OverLimit(name string) string {
	if name == "" {
		return "[image — not shown, over the model's image limit]"
	}
	return fmt.Sprintf("[image: %s — not shown, over the model's image limit]", name)
}

// sentSize is the size an image counts for in a request: base64-encoded, as
// it is sent.
func sentSize(img ports.ImagePart) int64 {
	return int64(base64.StdEncoding.EncodedLen(len(img.Data)))
}

// checkNewImages refuses a new message whose images alone break a limit of
// the model: more than MaxImages (attachment.too_many_images), or, once
// prepared, more than MaxRequestImageBytes (attachment.images_too_large).
// The history never refuses a message: its oldest images are left out of
// the request instead (trim).
func checkNewImages(parts []ports.Part, caps ports.Capabilities, model string) error {
	if !caps.Images {
		return nil
	}
	count, size := 0, int64(0)
	for _, p := range parts {
		if img, ok := p.(ports.ImagePart); ok {
			count++
			size += sentSize(img)
		}
	}
	if caps.MaxImages > 0 && count > caps.MaxImages {
		return fmt.Errorf("agent : %w", errcode.New(errcode.AttachmentTooManyImages,
			"count", strconv.Itoa(count), "limit", strconv.Itoa(caps.MaxImages), "model", model))
	}
	if caps.MaxRequestImageBytes > 0 && size > caps.MaxRequestImageBytes {
		return fmt.Errorf("agent : %w", errcode.New(errcode.AttachmentImagesTooLarge,
			"size", strconv.FormatInt(size, 10), "limit", strconv.FormatInt(caps.MaxRequestImageBytes, 10), "model", model))
	}
	return nil
}

// resolvedPart is a part of a message once resolved: what the model reads
// (an image is its label then its ImagePart). image is set for an image.
type resolvedPart struct {
	parts []ports.Part
	image *ports.ImagePart
	name  string
}

// trim keeps, from the newest, the images of a request within the model's
// image count and byte budget; the older ones are replaced, label
// included, by their placeholder (OverLimit), in the request only. The new
// message fits on its own (checkNewImages), so its images are kept. It
// returns the names of the images left out.
func trim(msgs [][]resolvedPart, caps ports.Capabilities) []string {
	if caps.MaxImages <= 0 && caps.MaxRequestImageBytes <= 0 {
		return nil
	}
	var left []string
	count, size, over := 0, int64(0), false
	for i := len(msgs) - 1; i >= 0; i-- {
		for j := len(msgs[i]) - 1; j >= 0; j-- {
			rp := &msgs[i][j]
			if rp.image == nil {
				continue
			}
			n := sentSize(*rp.image)
			over = over || (caps.MaxImages > 0 && count+1 > caps.MaxImages) ||
				(caps.MaxRequestImageBytes > 0 && size+n > caps.MaxRequestImageBytes)
			if !over {
				count, size = count+1, size+n
				continue
			}
			// On its own line: adapters join the text parts of a message.
			rp.parts = []ports.Part{ports.TextPart{Text: "\n" + OverLimit(rp.name) + "\n"}}
			if rp.name != "" {
				left = append(left, rp.name)
			}
		}
	}
	// Oldest first, as the user attached them.
	for a, b := 0, len(left)-1; a < b; a, b = a+1, b-1 {
		left[a], left[b] = left[b], left[a]
	}
	return left
}

// trimmedNotice tells which earlier images the model does not get.
func trimmedNotice(model string, names []string) Notice {
	return Notice{Code: errcode.AttachmentImagesTrimmed, Params: map[string]string{
		"model": model, "count": strconv.Itoa(len(names)), "names": strings.Join(names, ", "),
	}}
}
