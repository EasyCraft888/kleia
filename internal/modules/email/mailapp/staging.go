package mailapp

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
)

// The attachments of a mail app (ADR 0085). The app attaches a file from
// its path: Kleia never gives it the user's own file, which could change
// between the check of email.send and the app's read. Once the user
// approved the email, the sender writes the bytes email.send checked into
// a send folder of its own, in the staging folder (the application's
// outgoing folder, a protected zone), readable by the user only, each file
// under its own name, and gives the send script the absolute paths of those
// copies. Classic Outlook copies the files into the message while the
// script runs: the send folder is deleted as soon as it returns. Apple Mail
// may read them later, even once the message is queued: the send folder is
// deleted at once only when the script failed before sending; otherwise
// the send folders older than SweepAge are swept, before each send with
// attachments and at the start of the application.

// SendFolderPrefix starts the name of every send folder.
const SendFolderPrefix = "send-"

// SweepAge is how old a send folder is when it is swept: long enough for
// Mail to have read its files.
const SweepAge = time.Hour

// errNoStaging: the sender has no staging folder; an email with
// attachments is refused rather than sent without them.
var errNoStaging = errors.New("mailapp: no folder to stage the attachments; the email was not sent")

// staged is the send folder of one send and the paths of its files, in
// the order of the draft's attachments; the zero value stages nothing.
type staged struct {
	dir   string
	paths []string
}

// stage writes the attachments into a new send folder of the staging
// folder, after a sweep of the old ones. Nothing is staged without
// attachments; a failure leaves no send folder.
func (s *Sender) stage(files []email.OutgoingAttachment) (staged, error) {
	if len(files) == 0 {
		return staged{}, nil
	}
	if s.staging == "" {
		return staged{}, errNoStaging
	}
	root, err := filepath.Abs(s.staging)
	if err != nil {
		return staged{}, fmt.Errorf("mailapp: staging folder: %w", err)
	}
	_ = Sweep(root, s.now()) // best effort: an old folder left is swept next time
	if err := os.MkdirAll(root, 0o700); err != nil {
		return staged{}, fmt.Errorf("mailapp: staging folder: %w", err)
	}
	dir, err := os.MkdirTemp(root, SendFolderPrefix) // 0700
	if err != nil {
		return staged{}, fmt.Errorf("mailapp: send folder: %w", err)
	}
	st := staged{dir: dir}
	for _, f := range files {
		p, err := writeStaged(dir, f)
		if err == nil && !inside(dir, p) {
			err = fmt.Errorf("%w: an attachment outside its send folder", email.ErrInvalidDraft)
		}
		if err != nil {
			_ = os.RemoveAll(dir)
			return staged{}, err
		}
		st.paths = append(st.paths, p)
	}
	return st, nil
}

// done removes the send folder once the script returned with err: at once
// when the app copied the files (copies), or when the script failed before
// sending; otherwise the sweep will. Best effort.
func (st staged) done(copies bool, err error) {
	if st.dir == "" || (!copies && !failedBeforeSend(err)) {
		return
	}
	_ = os.RemoveAll(st.dir)
}

// failedBeforeSend tells whether a send failed before the app was asked to
// send: refused (an original gone, an argument refused by the script), not
// sendable, or the app unreachable as the script started. An unknown
// outcome is not: the app may still read the files.
func failedBeforeSend(err error) bool {
	for _, e := range []error{email.ErrSendRefused, email.ErrInvalidDraft, ErrAutomationDenied, ErrAppUnavailable, ErrAppAccountMissing} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// writeStaged writes one attachment into dir, under its own name, readable
// by the user only, never over another file: two attachments of the same
// name (or of names the file system does not tell apart) are refused.
func writeStaged(dir string, f email.OutgoingAttachment) (string, error) {
	if !stageableName(f.Name) {
		return "", fmt.Errorf("%w: the attachment's name %q is not a file name", email.ErrInvalidDraft, f.Name)
	}
	p := filepath.Join(dir, f.Name)
	file, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- a name without a separator, in the send folder
	if errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("%w: two attachments are named %q", email.ErrInvalidDraft, f.Name)
	}
	if err != nil {
		return "", fmt.Errorf("mailapp: stage an attachment: %w", err)
	}
	_, err = file.Write(f.Content)
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("mailapp: stage an attachment: %w", err)
	}
	return p, nil
}

// stageableName tells whether name is the name of a file of a folder:
// neither empty, "." nor "..", without a separator or a NUL (nor a colon on
// Windows, which would name a stream of another file).
func stageableName(name string) bool {
	bad := "/\\\x00"
	if runtime.GOOS == "windows" {
		bad += ":"
	}
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, bad)
}

// inside tells whether p is an absolute path of a file directly in the
// send folder dir: the only paths a send script is given.
func inside(dir, p string) bool {
	return filepath.IsAbs(p) && filepath.Dir(p) == filepath.Clean(dir) && filepath.Base(p) != ".."
}

// Sweep removes the send folders of dir last changed more than SweepAge
// before now, and what they hold; nothing else. A dir that does not exist
// holds none.
func Sweep(dir string, now time.Time) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("mailapp: sweep: %w", err)
	}
	var errs []error
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), SendFolderPrefix) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.ModTime().Before(now.Add(-SweepAge)) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("mailapp: sweep: %w", errors.Join(errs...))
	}
	return nil
}
