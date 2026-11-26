package files

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// noReaderReason tells the model a document no module of document analysis
// reads, and to stop trying.
const noReaderReason = "this format cannot be read: no document converter is set up for it; do not try other tools to read it"

// unreadableReason tells the model a document it cannot read (protected by
// a password, no text, damaged), and to stop trying.
const unreadableReason = "this file cannot be read; do not try other tools to read it"

// readDocument reads a binary file for the model (E42-46): a PDF, an Office
// document or an image, recognised from its bytes, goes through the
// extractor exactly like an attachment (attachment.ReadDocument), within
// the attachment size limit checked before it is read whole; the text is
// capped at MaxReadBytes. Any other binary file is errBinary. The failures
// are re-coded for a file read (documentError).
func (d Deps) readDocument(ctx context.Context, path string) (ReadResult, error) {
	info, err := os.Stat(path)
	if err != nil {
		return ReadResult{}, fmt.Errorf("cannot read the file: %w", err)
	}
	name := filepath.Base(path)
	var limits ports.AttachmentLimits
	if d.Settings != nil {
		limits = d.Settings().Attachments
	}
	if err := attachment.CheckSize(limits, name, info.Size()); err != nil {
		return ReadResult{}, documentError(name, err)
	}
	data, err := readWhole(path, maxFileBytes(limits))
	if err != nil {
		return ReadResult{}, err
	}
	if err := attachment.CheckSize(limits, name, int64(len(data))); err != nil {
		return ReadResult{}, documentError(name, err)
	}
	mediaType, kind, _ := attachment.Detect(data)
	switch kind {
	case ports.AttachmentPDF, ports.AttachmentOffice, ports.AttachmentImage:
	default:
		return ReadResult{}, errBinary
	}
	if d.Extractor == nil {
		return ReadResult{}, noReader(name, "", nil)
	}
	part := ports.AttachmentPart{Name: name, MediaType: mediaType, Kind: kind}
	doc, err := attachment.ReadDocument(ctx, d.Extractor, limits, part, data)
	if err != nil {
		return ReadResult{}, documentError(name, err)
	}
	text := []byte(doc.Text)
	res := ReadResult{Path: path, Size: info.Size(), TextSize: int64(len(text))}
	if len(text) > MaxReadBytes {
		text, res.Truncated = trimRune(text[:MaxReadBytes]), true
	}
	res.Content = string(text)
	return res, nil
}

// maxFileBytes is the size limit of a file of these attachment limits, the
// default one when unset.
func maxFileBytes(limits ports.AttachmentLimits) int64 {
	if limits.MaxFileBytes > 0 {
		return limits.MaxFileBytes
	}
	return attachment.DefaultLimits().MaxFileBytes
}

// readWhole reads the file, at most limit+1 bytes: one more than the limit
// tells a file that grew over it since it was measured.
func readWhole(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- path checked by fsguard
	if err != nil {
		return nil, fmt.Errorf("cannot read the file: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read the file: %w", err)
	}
	return data, nil
}

// documentError re-codes, for a file read, the failures whose attachment
// code speaks of an attachment: too large, protected by a password, no
// text, unreadable, no module for its type. The original error stays
// wrapped (errors.Is still finds it); the outermost code wins. A document
// over what its module takes stays document_analysis.too_large, taken out
// of the attachment.document_unreadable extractionFailure wraps it in. Any
// other failure (a module failure, a cancellation) is returned as is.
func documentError(name string, err error) error {
	if tooLarge, found := innerCode(err, errcode.DocumentAnalysisTooLarge); found {
		return tooLarge
	}
	coded, ok := errcode.As(err)
	if !ok {
		return err
	}
	switch coded.Code {
	case errcode.AttachmentTooLarge:
		return recode("document", errcode.FilesDocumentTooLarge, err, "name", name, "limit", mebibytes(coded.Params["limit"]))
	case errcode.AttachmentEncrypted:
		return recode(unreadableReason, errcode.FilesDocumentEncrypted, err, "name", name)
	case errcode.AttachmentNoTextLayer:
		return recode(unreadableReason, errcode.FilesDocumentNoText, err, "name", name)
	case errcode.AttachmentOfficeUnreadable, errcode.AttachmentDocumentUnreadable:
		return recode(unreadableReason, errcode.FilesDocumentUnreadable, err, "name", name)
	case errcode.DocumentAnalysisNotConfigured:
		return noReader(name, coded.Params["type"], err)
	default:
		return err
	}
}

// noReader is the refusal of a document no module reads: the stop sentence
// for the model, over files.document_no_reader {name, type}.
func noReader(name, docType string, cause error) error {
	return fmt.Errorf("%s: %w", noReaderReason, errcode.Wrap(errcode.FilesDocumentNoReader, cause, "name", name, "type", docType))
}

// recode wraps cause in the code, under the text for the model.
func recode(reason string, code errcode.Code, cause error, params ...string) error {
	return fmt.Errorf("%s: %w", reason, errcode.Wrap(code, cause, params...))
}

// innerCode is the coded error of this code anywhere down err's chain, not
// only the outermost one errcode.As finds.
func innerCode(err error, code errcode.Code) (*errcode.Error, bool) {
	for coded, ok := errcode.As(err); ok; coded, ok = errcode.As(coded.Unwrap()) {
		if coded.Code == code {
			return coded, true
		}
	}
	return nil, false
}

// mebibytes is a size in bytes, written in MiB ("25", "1.5").
func mebibytes(bytes string) string {
	n, err := strconv.ParseInt(bytes, 10, 64)
	if err != nil {
		return bytes
	}
	return strconv.FormatFloat(float64(n)/(1<<20), 'f', -1, 64)
}
