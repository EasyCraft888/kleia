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
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			writer.Header().Set("Allow", "GET, HEAD")
			http.Error(writer, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		id, ok := strings.CutPrefix(request.URL.Path, AttachmentRoute)
		if !ok || !attachment.IsID(id) {
			http.NotFound(writer, request)
			return
		}
		data, err := blobs.Get(request.Context(), id)
		if errors.Is(err, ports.ErrAttachmentNotFound) {
			http.NotFound(writer, request)
			return
		}
		if err != nil {
			slog.Error("attachment asset", "id", id, "err", err)
			http.Error(writer, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		mediaType, kind, known := attachment.Detect(data)
		if !known {
			mediaType = "application/octet-stream"
		}
		name := request.URL.Query().Get("name")
		if name == "" {
			name = id
		}
		header := writer.Header()
		header.Set("Content-Type", mediaType)
		header.Set("Content-Disposition", "inline; filename*=UTF-8''"+extendedValue(name))
		header.Set("X-Content-Type-Options", "nosniff")
		// Content-addressed: the bytes of an id never change.
		header.Set("Cache-Control", "private, max-age=31536000, immutable")
		if kind != ports.AttachmentImage {
			header.Set("Content-Security-Policy", attachmentCSP)
		}
		http.ServeContent(writer, request, "", time.Time{}, bytes.NewReader(data))
	})
}

// extendedValue encodes a file name for filename* (RFC 8187): every byte but
// the attr-char ones is percent-encoded, so the name never ends the header
// parameter.
func extendedValue(name string) string {
	var builder strings.Builder
	for _, character := range []byte(name) {
		if character < 0x80 && (character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' || strings.IndexByte("!#$&+-.^_`|~", character) >= 0) {
			builder.WriteByte(character)
			continue
		}
		fmt.Fprintf(&builder, "%%%02X", character)
	}
	return builder.String()
}

// AssetMiddleware routes AttachmentRoute to the attachment handler,
// ArtifactViewRoute to the viewer's (ArtifactViewHandler), FileViewRoute to
// the side panel's (FileViewHandler), and everything else to the frontend
// assets (application.AssetOptions); a nil handler's route goes to the
// assets. Nil without any.
func AssetMiddleware(attachments, artifacts, fileViews http.Handler) application.Middleware {
	if attachments == nil && artifacts == nil && fileViews == nil {
		return nil
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			switch {
			case attachments != nil && strings.HasPrefix(request.URL.Path, AttachmentRoute):
				attachments.ServeHTTP(writer, request)
			case artifacts != nil && strings.HasPrefix(request.URL.Path, ArtifactViewRoute):
				artifacts.ServeHTTP(writer, request)
			case fileViews != nil && strings.HasPrefix(request.URL.Path, FileViewRoute):
				fileViews.ServeHTTP(writer, request)
			default:
				next.ServeHTTP(writer, request)
			}
		})
	}
}
