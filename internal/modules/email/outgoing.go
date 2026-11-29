package email

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"strconv"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
)

// The attachments of email.send (ADR 0085): the model gives the paths of
// files of the user's allowed folders, never their content. Prepare checks
// each one through the files tools' guard, stats it and hashes it, and puts
// {path, size, sha256} in the fixed argument attachmentFiles, which the
// approval shows; Run reads each file once, after the approval, and sends
// those bytes only if they are the ones approved.

// MaxAttachments is the most files one email attaches (maxItems of the
// schema).
const MaxAttachments = 10

// MaxAttachmentsSize bounds the attachments of one email, once encoded in
// base64, all together: a single file may use all of it.
const MaxAttachmentsSize int64 = 20 << 20

// Errors of the attachments.
var (
	// ErrAttachmentFilesReserved: the model set attachmentFiles, which the
	// assistant fills in.
	ErrAttachmentFilesReserved = errors.New("email: attachmentFiles is filled in by the assistant from attachments; never set it")
	// ErrAttachmentTooLarge: one file is over the limit of the attachments.
	ErrAttachmentTooLarge = errors.New("email: an attachment is too large")
	// ErrAttachmentsTooLarge: the files together are over the limit.
	ErrAttachmentsTooLarge = errors.New("email: the attachments are too large together")
	// ErrAttachmentChanged: a file changed, moved or was deleted since the
	// user approved the email; nothing was sent.
	ErrAttachmentChanged = errors.New("email: an attachment changed since the user approved the email; nothing was sent")
	// ErrAttachmentNameTaken: two attachments share a file name (without
	// case) and the account's mail app attaches each under its own name.
	ErrAttachmentNameTaken = errors.New("email: two attachments have the same file name, which this account cannot send; " +
		"rename or drop one of them")
	// ErrAttachmentsTooLargeForAccount: the email with its attachments is
	// over the limit of the account's own server (requestLimit).
	ErrAttachmentsTooLargeForAccount = errors.New("email: the email with its attachments is too large for this account; " +
		"attach smaller files, or send it from another account")
)

// attachmentError is an error of one attachment, or of all of them (no
// name): the params of its code.
type attachmentError struct {
	err         error
	name        string
	size, limit int64
}

func (e *attachmentError) Error() string {
	switch {
	case e.size > 0 && e.name != "":
		return fmt.Sprintf("%s: %s weighs %d bytes in base64, over the limit of %d bytes", e.err, e.name, e.size, e.limit)
	case e.size > 0:
		return fmt.Sprintf("%s: %d bytes in base64, over the limit of %d bytes", e.err, e.size, e.limit)
	default:
		return fmt.Sprintf("%s: %s", e.err, e.name)
	}
}

func (e *attachmentError) Unwrap() error { return e.err }

// attachmentCode is the code of an error of the attachments, with its
// params, naming the account where the code takes one; nil for another
// error.
func attachmentCode(account string, err error) *errcode.Error {
	var ae *attachmentError
	if !errors.As(err, &ae) {
		return nil
	}
	size, limit := strconv.FormatInt(ae.size, 10), strconv.FormatInt(ae.limit, 10)
	switch {
	case errors.Is(err, ErrAttachmentTooLarge):
		return errcode.Wrap(errcode.EmailAttachmentTooLarge, err, "name", ae.name, "size", size, "limit", limit)
	case errors.Is(err, ErrAttachmentsTooLarge):
		return errcode.Wrap(errcode.EmailAttachmentsTooLarge, err, "size", size, "limit", limit)
	case errors.Is(err, ErrAttachmentChanged):
		return errcode.Wrap(errcode.EmailAttachmentChanged, err, "name", ae.name)
	case errors.Is(err, ErrAttachmentNameTaken):
		return errcode.Wrap(errcode.EmailAttachmentNameTaken, err, "name", ae.name)
	case errors.Is(err, ErrAttachmentsTooLargeForAccount):
		return errcode.Wrap(errcode.EmailAttachmentsTooLargeForAccount, err, "account", account, "size", size, "limit", limit)
	}
	return nil
}

// attachmentFile is one entry of the prepared argument attachmentFiles.
type attachmentFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// Downloaded: the file came from the Internet (Deps.Downloaded). The
	// approval view flags it; Run ignores it (ADR 0085).
	Downloaded bool `json:"downloaded,omitempty"`
}

// encodedSize is the size of n bytes in base64, without line breaks.
func encodedSize(n int64) int64 {
	return (n + 2) / 3 * 4
}

// guard is the files tools' guard of the running call; nil Deps.Guard
// refuses every path, as no allowed folder does.
func (in *Inbox) guard(ctx context.Context, path string) (*fsguard.Guard, error) {
	if in.deps.Guard == nil {
		return nil, pathRefused(path, fsguard.ErrNoFolder)
	}
	g, err := in.deps.Guard(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: attachments: %w", ToolSend, err)
	}
	return g, nil
}

// downloaded tells whether the file at a resolved path came from the
// Internet; nil Deps.Downloaded: no file did.
func (in *Inbox) downloaded(path string) bool {
	return in.deps.Downloaded != nil && in.deps.Downloaded(path)
}

// pathRefused is the refusal of an attachment's path, with the files
// tools' code, naming the path as the model wrote it.
func pathRefused(path string, err error) error {
	var code *errcode.Error
	var reason string
	switch {
	case errors.Is(err, fsguard.ErrNoFolder):
		code, reason = errcode.New(errcode.FilesNoFolder), "no folder is allowed; the user can allow folders in the settings"
	case errors.Is(err, fsguard.ErrProtected):
		code, reason = errcode.New(errcode.FilesProtectedZone, "path", path), "the path is in a protected zone of the application"
	case errors.Is(err, fs.ErrNotExist):
		code, reason = errcode.New(errcode.FilesNotFound, "path", path), "no such file"
	case errors.Is(err, errNotRegular):
		code, reason = errcode.New(errcode.FilesNotFound, "path", path), "not a file: only files can be attached"
	default:
		code, reason = errcode.New(errcode.FilesOutsideFolders, "path", path), "the path is outside the allowed folders"
	}
	return fmt.Errorf("%s: %w: attachments: %s: %s (%w)", ToolSend, command.ErrInvalidArgs, path, reason, code)
}

// errNotRegular: the path is a folder or a special file.
var errNotRegular = errors.New("not a regular file")

// statAttachment checks a path through the guard and stats it: a regular
// file of the allowed folders, by its resolved path.
func statAttachment(g *fsguard.Guard, path string) (string, int64, error) {
	resolved, err := g.Check(path, fsguard.Read)
	if err != nil {
		return "", 0, pathRefused(path, err)
	}
	info, err := os.Stat(resolved)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", 0, pathRefused(path, err)
	case err != nil:
		return "", 0, fmt.Errorf("%s: attachments: %s: %w", ToolSend, path, err)
	case !info.Mode().IsRegular():
		return "", 0, pathRefused(path, errNotRegular)
	}
	return resolved, info.Size(), nil
}

// checkLimits refuses attachments over MaxAttachmentsSize, one of them or
// together.
func checkLimits(names []string, sizes []int64) error {
	var total int64
	for i, size := range sizes {
		encoded := encodedSize(size)
		if encoded > MaxAttachmentsSize {
			return &attachmentError{err: ErrAttachmentTooLarge, name: names[i], size: encoded, limit: MaxAttachmentsSize}
		}
		total += encoded
	}
	if total > MaxAttachmentsSize {
		return &attachmentError{err: ErrAttachmentsTooLarge, size: total, limit: MaxAttachmentsSize}
	}
	return nil
}

// limitError is the refusal of attachments over the limit or changed:
// invalid arguments, with their code.
func limitError(err error) error {
	return toolError(ToolSend, "", err)
}

// prepareAttachments checks, stats and hashes the files of paths, sent
// from the account a, in this order: every path through the guard, a
// regular file, then the limits (the account's own included), then the
// hashes, so a file over a limit is never read. Hashing stops with ctx.
func (in *Inbox) prepareAttachments(ctx context.Context, a account, paths []string) ([]attachmentFile, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	g, err := in.guard(ctx, paths[0])
	if err != nil {
		return nil, err
	}
	files := make([]attachmentFile, 0, len(paths))
	names := make([]string, 0, len(paths))
	sizes := make([]int64, 0, len(paths))
	for _, p := range paths {
		resolved, size, err := statAttachment(g, p)
		if err != nil {
			return nil, err
		}
		files = append(files, attachmentFile{Path: resolved, Size: size, Downloaded: in.downloaded(resolved)})
		names, sizes = append(names, filepath.Base(resolved)), append(sizes, size)
	}
	if err := checkLimits(names, sizes); err != nil {
		return nil, limitError(err)
	}
	if err := checkAccountLimit(a.kind, sizes); err != nil {
		return nil, toolError(ToolSend, a.id, err)
	}
	if err := checkNames(a.kind, names); err != nil {
		return nil, limitError(err)
	}
	for i := range files {
		sum, err := hashFile(ctx, files[i].Path, files[i].Size)
		if errors.Is(err, errChanged) {
			return nil, limitError(&attachmentError{err: ErrAttachmentChanged, name: names[i]})
		}
		if err != nil {
			return nil, fmt.Errorf("%s: attachments: %s: %w", ToolSend, paths[i], err)
		}
		files[i].SHA256 = sum
	}
	return files, nil
}

// hashFile is the SHA-256 of a file of the size its stat gave, in hex, read
// until ctx ends and never past one byte more than size: a file that
// changed since its stat (errChanged) is neither hashed past the limit nor
// recorded with a size and a hash that do not match.
func hashFile(ctx context.Context, path string, size int64) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- path checked by fsguard
	if err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(ctxReader{ctx: ctx, r: f}, size+1))
	if err != nil {
		return "", fmt.Errorf("read: %w", err)
	}
	if n != size {
		return "", errChanged
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ctxReader stops reading once its context ends.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err //nolint:wrapcheck // the context's own error
	}
	return c.r.Read(p) //nolint:wrapcheck // the file's own error
}

// loadAttachments reads, after the approval, the files of paths: each path
// resolved again through the guard must have its entry in approved, the
// files within the limit, and each file the size and the hash approved.
// Any difference refuses the send with ErrAttachmentChanged, naming the
// file; an entry whose path is no longer in paths is ignored.
func (in *Inbox) loadAttachments(ctx context.Context, paths []string, approved []attachmentFile) ([]OutgoingAttachment, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	g, err := in.guard(ctx, paths[0])
	if err != nil {
		return nil, err
	}
	byPath := make(map[string]attachmentFile, len(approved))
	for _, a := range approved {
		byPath[a.Path] = a
	}
	entries := make([]attachmentFile, 0, len(paths))
	names := make([]string, 0, len(paths))
	sizes := make([]int64, 0, len(paths))
	for _, p := range paths {
		resolved, err := g.Check(p, fsguard.Read)
		if err != nil {
			return nil, pathRefused(p, err)
		}
		entry, ok := byPath[resolved]
		if !ok {
			return nil, limitError(&attachmentError{err: ErrAttachmentChanged, name: filepath.Base(resolved)})
		}
		entries = append(entries, entry)
		names, sizes = append(names, filepath.Base(resolved)), append(sizes, entry.Size)
	}
	if err := checkLimits(names, sizes); err != nil {
		return nil, limitError(err)
	}
	out := make([]OutgoingAttachment, 0, len(entries))
	for i, e := range entries {
		data, err := readApproved(ctx, e)
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %w", ToolSend, ctx.Err())
		}
		if err != nil {
			return nil, limitError(&attachmentError{err: ErrAttachmentChanged, name: names[i]})
		}
		out = append(out, OutgoingAttachment{Name: names[i], ContentType: contentType(names[i], data), Content: data})
	}
	return out, nil
}

// errChanged: the file is not the one approved.
var errChanged = errors.New("not the file approved")

// readApproved reads the file of an entry once, at most one byte more than
// its approved size, and checks its size and its hash.
func readApproved(ctx context.Context, e attachmentFile) ([]byte, error) {
	f, err := os.Open(e.Path) // #nosec G304 -- path checked by fsguard
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errChanged
	}
	h := sha256.New()
	data, err := io.ReadAll(io.TeeReader(io.LimitReader(ctxReader{ctx: ctx, r: f}, e.Size+1), h))
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	if int64(len(data)) != e.Size || hex.EncodeToString(h.Sum(nil)) != e.SHA256 {
		return nil, errChanged
	}
	return data, nil
}

// contentType is the media type of a file sent: found from its content
// (attachment.Detect), from its name's extension only when the content says
// nothing more than application/octet-stream.
func contentType(name string, data []byte) string {
	detected, _, _ := attachment.Detect(data)
	if detected != "" && detected != octetStream {
		return detected
	}
	if byName := mime.TypeByExtension(filepath.Ext(name)); byName != "" {
		return byName
	}
	return octetStream
}

const octetStream = "application/octet-stream"
