package toolkitgrpc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/grpc"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/pandoc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

const (
	// defaultDocumentCap bounds a document's upload, queue and conversion.
	defaultDocumentCap = 30 * time.Minute
	// maxDocumentBytes is the gateway's limit of a document.
	maxDocumentBytes = 100 << 20
)

// DocumentModule is the document module "kleia_toolkit" of the toolkit t
// (ADR 0065, 0067, 0084): PDFs, images, Office documents and EPUB books
// read by the gateway, through an upload and a job (runJob). It is remote
// when the documents leave the machine (t.LeavesMachine): off loopback,
// unless t is trusted. A book protected by DRM (pandoc.Protected) and a
// document over 100 MiB are refused here: nothing is uploaded.
func (c *Client) DocumentModule(t ports.ToolkitSettings) docrouter.Module {
	return docrouter.Module{
		ID: ports.KleiaToolkit,
		Supports: func(dt ports.DocumentType) bool {
			return dt == ports.DocumentPDF || dt == ports.DocumentImage || dt == ports.DocumentOffice || dt == ports.DocumentEbook
		},
		Remote: t.LeavesMachine(),
		Extract: func(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
			text, err := c.document(ctx, t, data, mediaType)
			if err != nil && ctx.Err() == nil && !errors.Is(err, ports.ErrDocumentNoText) && !errors.Is(err, ports.ErrDocumentEncrypted) {
				warn(err)
			}
			return text, err
		},
	}
}

func (c *Client) document(ctx context.Context, t ports.ToolkitSettings, data []byte, mediaType string) (ports.ExtractedText, error) {
	if docrouter.TypeOf(mediaType) == ports.DocumentEbook {
		if err := pandoc.Protected(data); err != nil {
			return ports.ExtractedText{}, fmt.Errorf("toolkit: %w", err)
		}
	}
	if len(data) > maxDocumentBytes {
		return ports.ExtractedText{}, fmt.Errorf("toolkit: %d bytes: %w", len(data), errcode.Wrap(errcode.DocumentAnalysisTooLarge,
			ports.ErrDocumentUnreadable, "limit", "100", "unit", "mib"))
	}
	res, err := c.runJob(ctx, t, jobSpec{
		capability: ports.CapabilityDocumentAnalysis,
		purpose:    toolkitpb.UploadPurpose_UPLOAD_PURPOSE_DOCUMENT,
		data:       data,
		cap:        c.opts.Jobs.withDefaults().DocumentCap,
		submit: func(ctx context.Context, conn *grpc.ClientConn, jobID, uploadID string) error {
			_, err := toolkitpb.NewDocumentsClient(conn).Submit(ctx, &toolkitpb.DocumentsSubmitRequest{
				JobId: jobID, UploadId: uploadID, MediaType: mediaType,
			})
			return err //nolint:wrapcheck // read by the job flow
		},
	})
	if err != nil {
		return ports.ExtractedText{}, err
	}
	doc := res.GetDocument()
	if doc == nil {
		return ports.ExtractedText{}, fmt.Errorf("toolkit: an outcome that is no document: %w",
			errcode.New(errcode.SettingsProviderUnreachable, "id", ports.KleiaToolkit))
	}
	text := wire.ExtractedTextFromProto(doc)
	if !hasText(text) {
		return text, fmt.Errorf("toolkit: %w", ports.ErrDocumentNoText)
	}
	return text, nil
}

func hasText(t ports.ExtractedText) bool {
	if strings.TrimSpace(t.Text) != "" {
		return true
	}
	for _, p := range t.Pages {
		if strings.TrimSpace(p) != "" {
			return true
		}
	}
	for _, c := range t.Chapters {
		if strings.TrimSpace(c.Text) != "" {
			return true
		}
	}
	return false
}

// warn logs a failed read: the capability, the module and the code; never
// the document nor its text.
func warn(err error) {
	attrs := []any{"capability", string(ports.CapabilityDocumentAnalysis), "module", ports.KleiaToolkit, "provider", ports.KleiaToolkit}
	if coded, ok := errcode.As(err); ok {
		attrs = append(attrs, "code", string(coded.Code))
	}
	slog.Warn("document analysis: toolkit failed", attrs...)
}
