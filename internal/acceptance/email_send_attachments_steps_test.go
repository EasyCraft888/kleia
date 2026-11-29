package acceptance_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cucumber/godog"
	"github.com/emersion/go-message/mail"

	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/files"
)

// Steps of the email attachments (E46-1): email.send given, in
// attachments, the paths of files of the user's allowed folder, on the
// world of the email tools (email_tools_steps_test.go).
//
// The folder "Documents" is a temporary folder on disk, the only allowed
// folder of the settings; the application's folders lie beside it, or
// inside it when a scenario says so. The files are checked by the real
// fsguard, through the files tools' guard (email_send_attachments_seam_test.go),
// read by the real email module, and sent through the SMTP and Gmail
// doubles: the checks read what actually left.

// mailFiles is the user's allowed folder and the files the scenario put in
// it.
type mailFiles struct {
	root    string       // temporary root, resolved (no symbolic link)
	docs    string       // the allowed folder "Documents"
	outside string       // a folder outside the allowed ones
	app     appdirs.Dirs // the application's folders: the protected zones
	// written are the bytes of the files of "Documents" as the scenario
	// wrote them, by path relative to the folder; nil for a large file.
	written map[string][]byte
}

func initEmailSendAttachments(sc *godog.ScenarioContext, world func() *emailToolsWorld) {
	// The allowed folder and its files.
	step(sc, `^the allowed folder "Documents" holds the file "([^"]+)" reading "([^"]*)"$`, func(name, content string) error {
		return world().holdFile(name, []byte(content))
	})
	step(sc, `^the allowed folder "Documents" holds the file "([^"]+)" of (\d+) MiB$`, func(name string, n int) error {
		return world().holdLargeFile(name, mib(int64(n)))
	})
	step(sc, `^the allowed folder "Documents" holds the folder "([^"]+)"$`, func(name string) error {
		f, err := world().mailFolder()
		if err != nil {
			return err
		}
		return os.MkdirAll(filepath.Join(f.docs, name), 0o700)
	})
	step(sc, `^the application's folders lie inside the allowed folder "Documents"$`, func() error {
		f, err := world().mailFolder()
		if err != nil {
			return err
		}
		f.app = appdirs.In(filepath.Join(f.docs, appdirs.Name))
		return writeFile(f.app.ConfigFile(), "# the user's configuration\n")
	})
	step(sc, `^the file "([^"]+)" lies outside the allowed folders$`, func(name string) error {
		f, err := world().mailFolder()
		if err != nil {
			return err
		}
		return writeFile(filepath.Join(f.outside, name), "not to be sent")
	})
	step(sc, `^the file "([^"]+)" (is rewritten with other bytes, same size|grows by one byte|is deleted) while the user approves the email$`,
		func(name, change string) {
			w := world()
			w.reply.atApproval = append(w.reply.atApproval, func() error { return w.changeFile(name, change) })
		})

	// The approval.
	step(sc, `^the approval for "([^"]+)" holds the attachment file "([^"]+)" of "Documents", with its size and SHA-256$`, func(tool, name string) error {
		return world().expectAttachmentFile(tool, name)
	})

	// Refusals.
	step(sc, `^the call to "(email\.[^"]+)" is refused with the code "([^"]+)" and the parameters:$`, func(tool, code string, table *godog.Table) error {
		return world().expectRefusal(tool, code, table, command.StatusInvalidArgs, command.StatusFailed)
	})
	step(sc, `^the call to "(email\.[^"]+)" is refused as invalid with the code "([^"]+)" and the parameters:$`, func(tool, code string, table *godog.Table) error {
		return world().expectRefusal(tool, code, table, command.StatusInvalidArgs)
	})
	step(sc, `^the refusal gives the encoded size, over the limit$`, func() error {
		return world().expectOverLimit()
	})

	// What left.
	step(sc, `^the sent message is multipart/mixed, its text in UTF-8 reading:$`, func(text *godog.DocString) error {
		return world().expectMixedText(text.Content)
	})
	step(sc, `^the (sent message|message given to Gmail|MIME message given to Microsoft Graph) attaches the file "([^"]+)" as "([^"]+)", in base64, byte for byte$`,
		func(which, name, mediaType string) error {
			return world().expectAttached(which, name, mediaType)
		})
	step(sc, `^the sent message names the attachment "([^"]+)" with an RFC 2231 file name$`, func(name string) error {
		return world().expectRFC2231Name(name)
	})
	step(sc, `^Gmail was given one message to send, through its upload endpoint$`, func() error {
		s, err := sentThroughGmail(world().google())
		if err != nil {
			return err
		}
		if !s.upload {
			return errors.New("Gmail was given the message as JSON on messages/send, not through its multipart upload endpoint")
		}
		return nil
	})
}

// The allowed folder.

// mailFolder creates, on first use, the allowed folder "Documents" and the
// folders beside it.
func (w *emailToolsWorld) mailFolder() (*mailFiles, error) {
	if w.files != nil {
		return w.files, nil
	}
	tmp, err := os.MkdirTemp("", "kleia-mail-files-")
	if err != nil {
		return nil, fmt.Errorf("temporary folder: %w", err)
	}
	root, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return nil, fmt.Errorf("temporary folder: %w", err)
	}
	f := &mailFiles{
		root:    root,
		docs:    filepath.Join(root, "Documents"),
		outside: filepath.Join(root, "outside"),
		app:     appdirs.In(filepath.Join(root, "Application Support", appdirs.Name)),
		written: map[string][]byte{},
	}
	for _, dir := range []string{f.docs, f.outside} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("folder %s: %w", dir, err)
		}
	}
	w.files = f
	return f, nil
}

// allowed are the allowed folders of the settings: "Documents" once a
// scenario uses it, else none.
func (f *mailFiles) allowed() []string {
	if f == nil {
		return nil
	}
	return []string{f.docs}
}

func (f *mailFiles) close() error {
	if f == nil {
		return nil
	}
	if err := os.RemoveAll(f.root); err != nil {
		return fmt.Errorf("remove the allowed folder: %w", err)
	}
	return nil
}

// filesDeps are the files tools' dependencies, as the composition root
// builds them: the allowed folders of the current settings, the
// application's folders as protected zones.
func (w *emailToolsWorld) filesDeps() files.Deps {
	d := files.Deps{Settings: w.settings}
	if w.files != nil {
		d.Protected = w.files.app.Protected()
		// The user's Downloads folder lies in "Documents" (E46-4): the
		// files there came from the Internet, as files_steps_test.go fakes it.
		d.Downloaded = files.DownloadDetector(filepath.Join(w.files.docs, "Downloads"))
	}
	return d
}

func (w *emailToolsWorld) holdFile(name string, content []byte) error {
	f, err := w.mailFolder()
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(f.docs, name), string(content)); err != nil {
		return fmt.Errorf("file %s: %w", name, err)
	}
	f.written[name] = content
	return nil
}

// holdLargeFile writes a file of size bytes, sparse where the system can.
func (w *emailToolsWorld) holdLargeFile(name string, size int64) error {
	f, err := w.mailFolder()
	if err != nil {
		return err
	}
	file, err := os.Create(filepath.Join(f.docs, name)) // #nosec G304 -- the scenario's temporary folder
	if err != nil {
		return fmt.Errorf("file %s: %w", name, err)
	}
	if _, err := file.WriteString("%PDF-1.4\n"); err != nil {
		_ = file.Close()
		return fmt.Errorf("file %s: %w", name, err)
	}
	if err := file.Truncate(size); err != nil {
		_ = file.Close()
		return fmt.Errorf("file %s: %w", name, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("file %s: %w", name, err)
	}
	f.written[name] = nil
	return nil
}

// changeFile changes a file of "Documents" as another program would, while
// the user reads the approval.
func (w *emailToolsWorld) changeFile(name, change string) error {
	f, err := w.mailFolder()
	if err != nil {
		return err
	}
	path := filepath.Join(f.docs, name)
	old, err := os.ReadFile(path) // #nosec G304 -- the scenario's temporary folder
	if err != nil {
		return fmt.Errorf("file %s: %w", name, err)
	}
	switch change {
	case "is rewritten with other bytes, same size":
		other := bytes.ToUpper(old)
		if bytes.Equal(other, old) {
			return fmt.Errorf("file %s: no other bytes of the same size", name)
		}
		return os.WriteFile(path, other, 0o600)
	case "grows by one byte":
		return os.WriteFile(path, append(old, '\n'), 0o600)
	case "is deleted":
		return os.Remove(path)
	default:
		return fmt.Errorf("unknown change %q", change)
	}
}

// The approval.

// preparedAttachment is one entry of the prepared argument attachmentFiles.
type preparedAttachment struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// Downloaded: the file came from the Internet (E46-4).
	Downloaded bool `json:"downloaded,omitempty"`
}

// expectAttachmentFile checks the approval's arguments hold, in
// attachmentFiles, the file's resolved path, its size and its SHA-256.
func (w *emailToolsWorld) expectAttachmentFile(tool, name string) error {
	req, err := w.onlyRequestFor(tool)
	if err != nil {
		return err
	}
	var args struct {
		AttachmentFiles []preparedAttachment `json:"attachmentFiles"`
	}
	if err := json.Unmarshal(req.Args, &args); err != nil {
		return fmt.Errorf("the approval shows the arguments %s: %w", req.Args, err)
	}
	content, ok := w.files.written[name]
	if !ok || content == nil {
		return fmt.Errorf("the scenario wrote no file %q", name)
	}
	sum := sha256.Sum256(content)
	want := preparedAttachment{Path: filepath.Join(w.files.docs, name), Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}
	for _, f := range args.AttachmentFiles {
		if f.Path == want.Path {
			if f != want {
				return fmt.Errorf("the approval holds the attachment file %+v, expected %+v", f, want)
			}
			return nil
		}
	}
	return fmt.Errorf("the approval holds no attachment file %s in %s", want.Path, req.Args)
}

// Refusals.

// lastFinished is the end of the tool's last call.
func (w *emailToolsWorld) lastFinished(tool string) (agent.ToolCallFinished, error) {
	if err := w.exchanged(); err != nil {
		return agent.ToolCallFinished{}, err
	}
	for i := len(w.finished) - 1; i >= 0; i-- {
		if w.finished[i].Name == tool {
			return w.finished[i], nil
		}
	}
	return agent.ToolCallFinished{}, fmt.Errorf("%s was not called", tool)
}

// expectRefusal checks the call ended with one of the statuses, and with
// the code and at least the parameters of the table (param, value).
func (w *emailToolsWorld) expectRefusal(tool, code string, table *godog.Table, statuses ...command.Status) error {
	f, err := w.lastFinished(tool)
	if err != nil {
		return err
	}
	if !slices.Contains(statuses, f.Status) {
		return fmt.Errorf("%s ended %q (%s), expected %q", tool, f.Status, f.Result, statuses)
	}
	if f.Error == nil || string(f.Error.Code) != code {
		return fmt.Errorf("%s ended with the error %s (%s), expected the code %s", tool, describeCoded(f.Error), f.Result, code)
	}
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if got, ok := f.Error.Params[r["param"]]; !ok || got != r["value"] {
			return fmt.Errorf("%s ended with the error %s, expected the parameter %s = %q", tool, describeCoded(f.Error), r["param"], r["value"])
		}
	}
	return nil
}

// expectOverLimit checks the refusal of email.send gives the encoded size
// of the attachments, a number of bytes over its limit.
func (w *emailToolsWorld) expectOverLimit() error {
	f, err := w.lastFinished("email.send")
	if err != nil {
		return err
	}
	if f.Error == nil {
		return fmt.Errorf("email.send ended with no error code (%s)", f.Result)
	}
	size, errSize := strconv.ParseInt(f.Error.Params["size"], 10, 64)
	limit, errLimit := strconv.ParseInt(f.Error.Params["limit"], 10, 64)
	if errSize != nil || errLimit != nil || size <= limit {
		return fmt.Errorf("the refusal gives %s, expected a size in bytes over the limit", describeCoded(f.Error))
	}
	return nil
}

func describeCoded(e *errcode.Error) string {
	if e == nil {
		return "none"
	}
	return fmt.Sprintf("%s %v", e.Code, e.Params)
}

// What left.

// leftMessage parses the message the SMTP server received, or the one
// given to Gmail or to Microsoft Graph (E46-2).
func (w *emailToolsWorld) leftMessage(which string) (*mail.Reader, error) {
	switch which {
	case "message given to Gmail":
		return gmailSentMessage(w.google())
	case "MIME message given to Microsoft Graph":
		return graphSentMessage(w.microsoft())
	}
	return w.sentMessage()
}

// expectMixedText checks the sent message is multipart/mixed and that its
// first part is its text: text/plain in UTF-8, inline, reading want.
func (w *emailToolsWorld) expectMixedText(want string) error {
	msg, err := w.sentMessage()
	if err != nil {
		return err
	}
	mediaType, _, err := msg.Header.ContentType()
	if err != nil {
		return fmt.Errorf("the Content-Type header %q: %w", msg.Header.Get("Content-Type"), err)
	}
	if mediaType != "multipart/mixed" {
		return fmt.Errorf("the sent message is %q, expected multipart/mixed", msg.Header.Get("Content-Type"))
	}
	part, err := msg.NextPart()
	if err != nil {
		return fmt.Errorf("the sent message has no part: %w", err)
	}
	inline, ok := part.Header.(*mail.InlineHeader)
	if !ok {
		return errors.New("the first part of the sent message is an attachment, expected its text")
	}
	partType, params, err := inline.ContentType()
	if err != nil || partType != "text/plain" || !strings.EqualFold(params["charset"], "utf-8") {
		return fmt.Errorf("the first part of the sent message is %q, expected text/plain; charset=utf-8", inline.Get("Content-Type"))
	}
	body, err := io.ReadAll(part.Body)
	if err != nil {
		return fmt.Errorf("the sent message's text: %w", err)
	}
	text := strings.TrimRight(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
	return sameValue("text", text, want)
}

// attachmentPart finds the attachment of that file name in the message,
// its header and its decoded content.
func attachmentPart(msg *mail.Reader, name string) (*mail.AttachmentHeader, []byte, error) {
	var names []string
	for {
		part, err := msg.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, nil, fmt.Errorf("the message attaches no %q, only %q", name, names)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("the message's parts: %w", err)
		}
		h, ok := part.Header.(*mail.AttachmentHeader)
		if !ok {
			continue
		}
		filename, err := h.Filename()
		if err != nil {
			return nil, nil, fmt.Errorf("the file name of an attachment %q: %w", h.Get("Content-Disposition"), err)
		}
		if filename != name {
			names = append(names, filename)
			continue
		}
		content, err := io.ReadAll(part.Body)
		if err != nil {
			return nil, nil, fmt.Errorf("the attachment %q: %w", name, err)
		}
		return h, content, nil
	}
}

// expectAttached checks the message attaches the file of "Documents": a
// part marked attachment, of that file name and media type, in base64,
// whose decoded bytes are the file's.
func (w *emailToolsWorld) expectAttached(which, name, mediaType string) error {
	msg, err := w.leftMessage(which)
	if err != nil {
		return err
	}
	h, content, err := attachmentPart(msg, name)
	if err != nil {
		return err
	}
	disposition, _, err := mime.ParseMediaType(h.Get("Content-Disposition"))
	if err != nil || disposition != "attachment" {
		return fmt.Errorf("the part of %q has the disposition %q, expected attachment", name, h.Get("Content-Disposition"))
	}
	gotType, _, err := h.ContentType()
	if err != nil || gotType != mediaType {
		return fmt.Errorf("the part of %q is %q, expected %s", name, h.Get("Content-Type"), mediaType)
	}
	if enc := h.Get("Content-Transfer-Encoding"); !strings.EqualFold(enc, "base64") {
		return fmt.Errorf("the part of %q is encoded %q, expected base64", name, enc)
	}
	want, ok := w.files.written[name]
	if !ok || want == nil {
		return fmt.Errorf("the scenario wrote no file %q", name)
	}
	if !bytes.Equal(content, want) {
		return fmt.Errorf("the attachment %q holds %q, expected the bytes of the file, %q", name, content, want)
	}
	return nil
}

// expectRFC2231Name checks the attachment's Content-Disposition is written
// in ASCII, its file name in an RFC 2231 extended parameter (filename*).
func (w *emailToolsWorld) expectRFC2231Name(name string) error {
	msg, err := w.sentMessage()
	if err != nil {
		return err
	}
	h, _, err := attachmentPart(msg, name)
	if err != nil {
		return err
	}
	raw := h.Get("Content-Disposition")
	for _, r := range raw {
		if r >= utf8.RuneSelf {
			return fmt.Errorf("the Content-Disposition %q is not ASCII", raw)
		}
	}
	if !strings.Contains(strings.ToLower(raw), "filename*") {
		return fmt.Errorf("the Content-Disposition %q has no RFC 2231 file name (filename*)", raw)
	}
	return nil
}
