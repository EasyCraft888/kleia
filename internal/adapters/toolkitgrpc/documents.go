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

// DocumentModule is the document module "kleia_toolkit" of toolkit
// (ADR 0065, 0067, 0084): PDFs, images, Office documents and EPUB books
// read by the gateway, through an upload and a job (runJob). It is remote
// when the documents leave the machine (toolkit.LeavesMachine): off loopback,
// unless toolkit is trusted. A book protected by DRM (pandoc.Protected) and a
// document over 100 MiB are refused here: nothing is uploaded.
func (client *Client) DocumentModule(toolkit ports.ToolkitSettings) docrouter.Module {
	return docrouter.Module{
		ID: ports.KleiaToolkit,
		Supports: func(documentType ports.DocumentType) bool {
			return documentType == ports.DocumentPDF || documentType == ports.DocumentImage || documentType == ports.DocumentOffice || documentType == ports.DocumentEbook
		},
		Remote: toolkit.LeavesMachine(),
		Extract: func(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
			text, err := client.document(ctx, toolkit, data, mediaType)
			if err != nil && ctx.Err() == nil && !errors.Is(err, ports.ErrDocumentNoText) && !errors.Is(err, ports.ErrDocumentEncrypted) {
				warn(err)
			}
			return text, err
		},
	}
}

func (client *Client) document(ctx context.Context, toolkit ports.ToolkitSettings, data []byte, mediaType string) (ports.ExtractedText, error) {
	if docrouter.TypeOf(mediaType) == ports.DocumentEbook {
		if err := pandoc.Protected(data); err != nil {
			return ports.ExtractedText{}, fmt.Errorf("toolkit: %w", err)
		}
	}
	if len(data) > maxDocumentBytes {
		return ports.ExtractedText{}, fmt.Errorf("toolkit: %d bytes: %w", len(data), errcode.Wrap(errcode.DocumentAnalysisTooLarge,
			ports.ErrDocumentUnreadable, "limit", "100", "unit", "mib"))
	}
	response, err := client.runJob(ctx, toolkit, jobSpec{
		capability: ports.CapabilityDocumentAnalysis,
		purpose:    toolkitpb.UploadPurpose_UPLOAD_PURPOSE_DOCUMENT,
		data:       data,
		cap:        client.options.Jobs.withDefaults().DocumentCap,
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
	document := response.GetDocument()
	if document == nil {
		return ports.ExtractedText{}, fmt.Errorf("toolkit: an outcome that is no document: %w",
			errcode.New(errcode.SettingsProviderUnreachable, "id", ports.KleiaToolkit))
	}
	text := wire.ExtractedTextFromProto(document)
	if !hasText(text) {
		return text, fmt.Errorf("toolkit: %w", ports.ErrDocumentNoText)
	}
	return text, nil
}

func hasText(text ports.ExtractedText) bool {
	if strings.TrimSpace(text.Text) != "" {
		return true
	}
	for _, page := range text.Pages {
		if strings.TrimSpace(page) != "" {
			return true
		}
	}
	for _, chapter := range text.Chapters {
		if strings.TrimSpace(chapter.Text) != "" {
			return true
		}
	}
	return false
}

// warn logs a failed read: the capability, the module and the code; never
// the document nor its text.
func warn(err error) {
	attributes := []any{"capability", string(ports.CapabilityDocumentAnalysis), "module", ports.KleiaToolkit, "provider", ports.KleiaToolkit}
	if coded, ok := errcode.As(err); ok {
		attributes = append(attributes, "code", string(coded.Code))
	}
	slog.Warn("document analysis: toolkit failed", attributes...)
}
