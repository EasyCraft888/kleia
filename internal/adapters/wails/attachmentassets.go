package wails

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

// AttachmentRoute is the path under which Kleia's asset handler serves the
// bytes of an attachment, by id: /attachments/<id>, with an optional
// ?name=<file name> for the name the WebView gives the file. It is served
// in-process, as the frontend assets are: no network listener (ADR 0006).
const AttachmentRoute = "/attachments/"

// attachmentCSP confines a served attachment that is not an image: no
// script, no style, no request, in a sandbox.
const attachmentCSP = "default-src 'none'; sandbox"

// Blobs reads the bytes of an attachment (ports.AttachmentStore).
type Blobs interface {
	Get(ctx context.Context, id string) ([]byte, error)
}

// AttachmentHandler serves GET and HEAD /attachments/<id> from the store,
// with the media type detected from the bytes. Anything but a well-formed
// id of a stored blob is not found: a path is never read.
func AttachmentHandler(blobs Blobs) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		id, ok := strings.CutPrefix(r.URL.Path, AttachmentRoute)
		if !ok || !attachment.IsID(id) {
			http.NotFound(w, r)
			return
		}
		data, err := blobs.Get(r.Context(), id)
		if errors.Is(err, ports.ErrAttachmentNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			slog.Error("attachment asset", "id", id, "err", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		mediaType, kind, known := attachment.Detect(data)
		if !known {
			mediaType = "application/octet-stream"
		}
		name := r.URL.Query().Get("name")
		if name == "" {
			name = id
		}
		h := w.Header()
		h.Set("Content-Type", mediaType)
		h.Set("Content-Disposition", "inline; filename*=UTF-8''"+extValue(name))
		h.Set("X-Content-Type-Options", "nosniff")
		// Content-addressed: the bytes of an id never change.
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
		if kind != ports.AttachmentImage {
			h.Set("Content-Security-Policy", attachmentCSP)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	})
}

// extValue encodes a file name for filename* (RFC 8187): every byte but
// the attr-char ones is percent-encoded, so the name never ends the header
// parameter.
func extValue(name string) string {
	var b strings.Builder
	for _, c := range []byte(name) {
		if c < 0x80 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("!#$&+-.^_`|~", c) >= 0) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// AssetMiddleware routes AttachmentRoute to the attachment handler, and
// everything else to the frontend assets (application.AssetOptions); nil
// without attachments. While the gate is closed (Kleia locked), the route
// answers not found (ADR 0042).
func AssetMiddleware(attachments http.Handler, gate Gate) application.Middleware {
	if attachments == nil {
		return nil
	}
	if gate == nil {
		gate = LockGate(nil)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, AttachmentRoute) {
				if gate() != nil {
					http.NotFound(w, r)
					return
				}
				attachments.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
