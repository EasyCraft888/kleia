package email_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/compose"
)

// attachWorld is a send world whose allowed folder holds files.
type attachWorld struct {
	*sendWorld
	dir string
}

func newAttachWorld(t *testing.T) *attachWorld {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &attachWorld{sendWorld: newSendWorld("work"), dir: dir}
}

func (w *attachWorld) deps() email.Deps {
	d := w.sendWorld.deps()
	d.Guard = func(context.Context) (*fsguard.Guard, error) { return fsguard.New([]string{w.dir}, nil) }
	return d
}

func (w *attachWorld) file(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(w.dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type approved struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func attachArgs(t *testing.T, paths []string, files []approved) string {
	t.Helper()
	args := map[string]any{"account": "work", "to": []string{"bob@example.test"}, "subject": "s", "body": "b", "attachments": paths}
	if files != nil {
		args["attachmentFiles"] = files
	}
	out, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func codeOf(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return ""
}

// TestSendSpecAttachments: at most 10 paths, attachmentFiles fixed and
// reserved, and a timeout of its own for the run after the approval.
func TestSendSpecAttachments(t *testing.T) {
	h, _ := sendTool(t, newSendWorld("work").deps())
	spec := h.Spec()
	var schema struct {
		Properties map[string]struct {
			MaxItems    int    `json:"maxItems"`
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if got := schema.Properties["attachments"].MaxItems; got != 10 {
		t.Errorf("attachments maxItems = %d", got)
	}
	if _, ok := schema.Properties["attachmentFiles"]; !ok || !slices.Contains(spec.Fixed, "attachmentFiles") {
		t.Errorf("attachmentFiles: in the schema %v, fixed %v", ok, spec.Fixed)
	}
	if spec.Timeout != email.SendTimeout || email.SendTimeout < 5*time.Minute {
		t.Errorf("timeout = %s", spec.Timeout)
	}
}

func TestSendPrepareAttachments(t *testing.T) {
	w := newAttachWorld(t)
	path := w.file(t, "report.pdf", "%PDF-1.4 report")
	_, p := sendTool(t, w.deps())

	got, err := p.Prepare(context.Background(), json.RawMessage(attachArgs(t, []string{"report.pdf"}, nil)))
	if err != nil {
		t.Fatal(err)
	}
	var args struct {
		AttachmentFiles []approved `json:"attachmentFiles"`
	}
	if err := json.Unmarshal(got.Args, &args); err != nil {
		t.Fatal(err)
	}
	want := approved{Path: path, Size: int64(len("%PDF-1.4 report")), SHA256: digest("%PDF-1.4 report")}
	if len(args.AttachmentFiles) != 1 || args.AttachmentFiles[0] != want {
		t.Errorf("attachmentFiles = %+v, want %+v", args.AttachmentFiles, want)
	}

	// The model never sets attachmentFiles.
	_, err = p.Prepare(context.Background(), json.RawMessage(attachArgs(t, []string{"report.pdf"}, []approved{want})))
	if !errors.Is(err, command.ErrInvalidArgs) || !errors.Is(err, email.ErrAttachmentFilesReserved) {
		t.Errorf("attachmentFiles set by the model: %v", err)
	}
}

// TestSendPrepareAlignsAttachmentFiles: attachmentFiles[i] is the file of
// attachments[i], a path given twice or relative included; the approval
// view pairs them by index (E46-3). The approval tells the account's limit.
func TestSendPrepareAlignsAttachmentFiles(t *testing.T) {
	w := newAttachWorld(t)
	report := w.file(t, "report.pdf", "%PDF-1.4 report")
	notes := w.file(t, "notes.txt", "notes")
	_, p := sendTool(t, w.deps())

	got, err := p.Prepare(context.Background(), json.RawMessage(attachArgs(t, []string{"report.pdf", notes, "report.pdf"}, nil)))
	if err != nil {
		t.Fatal(err)
	}
	var args struct {
		Attachments     []string   `json:"attachments"`
		AttachmentFiles []approved `json:"attachmentFiles"`
	}
	if err := json.Unmarshal(got.Args, &args); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(args.Attachments, []string{"report.pdf", notes, "report.pdf"}) {
		t.Errorf("attachments = %q, changed by Prepare", args.Attachments)
	}
	want := []string{report, notes, report}
	if len(args.AttachmentFiles) != len(want) {
		t.Fatalf("attachmentFiles = %+v", args.AttachmentFiles)
	}
	for i, f := range args.AttachmentFiles {
		if f.Path != want[i] {
			t.Errorf("attachmentFiles[%d] = %s, want %s", i, f.Path, want[i])
		}
	}
	if got.Details[email.DetailAttachmentsLimit] != strconv.FormatInt(email.MaxAttachmentsSize, 10) {
		t.Errorf("details = %v", got.Details)
	}

	// Without attachments, no limit to tell.
	plain, err := p.Prepare(context.Background(), json.RawMessage(`{"account": "work", "to": ["bob@example.test"], "subject": "s", "body": "b"}`))
	if _, ok := plain.Details[email.DetailAttachmentsLimit]; err != nil || ok {
		t.Errorf("without attachments: details %v, %v", plain.Details, err)
	}
}

// TestSendPrepareMarksDownloadedAttachments: Prepare asks the download
// detection about each resolved path and marks the files that came from the
// Internet downloaded, for the approval view; the others carry no mark, and
// Run sends them all alike (ADR 0085).
func TestSendPrepareMarksDownloadedAttachments(t *testing.T) {
	w := newAttachWorld(t)
	report := w.file(t, "report.pdf", "%PDF-1.4 report")
	invoice := w.file(t, "invoice.pdf", "%PDF-1.4 invoice")
	d := w.deps()
	var asked []string
	d.Downloaded = func(path string) bool {
		asked = append(asked, path)
		return path == invoice
	}
	h, p := sendTool(t, d)

	got, err := p.Prepare(context.Background(), json.RawMessage(attachArgs(t, []string{"report.pdf", "invoice.pdf"}, nil)))
	if err != nil {
		t.Fatal(err)
	}
	var args struct {
		AttachmentFiles []map[string]any `json:"attachmentFiles"`
	}
	if err := json.Unmarshal(got.Args, &args); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(asked, []string{report, invoice}) {
		t.Errorf("asked the detection about %q", asked)
	}
	if len(args.AttachmentFiles) != 2 {
		t.Fatalf("attachmentFiles = %+v", args.AttachmentFiles)
	}
	if _, ok := args.AttachmentFiles[0]["downloaded"]; ok {
		t.Errorf("report.pdf marked: %+v", args.AttachmentFiles[0])
	}
	if args.AttachmentFiles[1]["downloaded"] != true {
		t.Errorf("invoice.pdf not marked downloaded: %+v", args.AttachmentFiles[1])
	}

	// Run ignores the mark: both files leave with the email.
	if _, err := h.Run(context.Background(), got.Args); err != nil {
		t.Fatalf("run: %v", err)
	}
	if n := len(w.sender.drafts); n != 1 || len(w.sender.drafts[0].Attachments) != 2 {
		t.Fatalf("sent %+v", w.sender.drafts)
	}

	// Without a detection, no file is downloaded.
	d.Downloaded = nil
	_, p = sendTool(t, d)
	got, err = p.Prepare(context.Background(), json.RawMessage(attachArgs(t, []string{"invoice.pdf"}, nil)))
	if err != nil || strings.Contains(string(got.Args), "downloaded") {
		t.Errorf("without a detection: %s, %v", got.Args, err)
	}
}

func TestSendPrepareAttachmentRefusals(t *testing.T) {
	w := newAttachWorld(t)
	w.file(t, "report.pdf", "%PDF-1.4 report")
	if err := os.Mkdir(filepath.Join(w.dir, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	sparse := filepath.Join(w.dir, "scan.pdf")
	f, err := os.Create(sparse)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(16 << 20); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	noGuard := w.deps()
	noGuard.Guard = nil
	cases := []struct {
		name string
		deps email.Deps
		path string
		code errcode.Code
	}{
		{"outside", w.deps(), "../elsewhere.pdf", errcode.FilesOutsideFolders},
		{"missing", w.deps(), "missing.pdf", errcode.FilesNotFound},
		{"a folder", w.deps(), "folder", errcode.FilesNotFound},
		{"too large", w.deps(), "scan.pdf", errcode.EmailAttachmentTooLarge},
		{"no guard: fail closed", noGuard, "report.pdf", errcode.FilesNoFolder},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, p := sendTool(t, c.deps)
			_, err := p.Prepare(context.Background(), json.RawMessage(attachArgs(t, []string{c.path}, nil)))
			if !errors.Is(err, command.ErrInvalidArgs) || codeOf(err) != c.code {
				t.Errorf("err = %v (code %q), want invalid with %s", err, codeOf(err), c.code)
			}
		})
	}
}

func TestSendRunAttachments(t *testing.T) {
	w := newAttachWorld(t)
	path := w.file(t, "report.pdf", "%PDF-1.4 report")
	h, _ := sendTool(t, w.deps())
	ok := approved{Path: path, Size: int64(len("%PDF-1.4 report")), SHA256: digest("%PDF-1.4 report")}
	// An entry whose path the user removed from attachments is ignored.
	removed := approved{Path: filepath.Join(w.dir, "gone.pdf"), Size: 1, SHA256: digest("x")}

	if _, err := run(t, h, attachArgs(t, []string{"report.pdf"}, []approved{ok, removed})); err != nil {
		t.Fatal(err)
	}
	d := w.sender.drafts[0]
	if len(d.Attachments) != 1 || d.Attachments[0].Name != "report.pdf" || d.Attachments[0].ContentType != "application/pdf" ||
		string(d.Attachments[0].Content) != "%PDF-1.4 report" {
		t.Errorf("attachments = %+v", d.Attachments)
	}
}

// TestSendRunListsTheAttachmentsSent: the result and the journal fact name
// the files sent, by name and size, never their path nor their content;
// an email without attachments has neither.
func TestSendRunListsTheAttachmentsSent(t *testing.T) {
	w := newAttachWorld(t)
	path := w.file(t, "report.pdf", "%PDF-1.4 report")
	rd := w.file(t, "R&D plan.txt", "plan")
	h, _ := sendTool(t, w.deps())
	ok := approved{Path: path, Size: int64(len("%PDF-1.4 report")), SHA256: digest("%PDF-1.4 report")}
	plan := approved{Path: rd, Size: 4, SHA256: digest("plan")}
	removed := approved{Path: filepath.Join(w.dir, "notes.txt"), Size: 5, SHA256: digest("notes")}

	args := attachArgs(t, []string{"report.pdf", "R&D plan.txt"}, []approved{ok, plan, removed})
	out, err := h.Run(context.Background(), json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	// Not HTML-escaped, in the result as in the fact: byte for byte.
	const want = `[{"name":"report.pdf","size":15},{"name":"R&D plan.txt","size":4}]`
	var res struct {
		Attachments json.RawMessage `json:"attachments"`
	}
	if err := json.Unmarshal([]byte(out.Text), &res); err != nil || string(res.Attachments) != want {
		t.Errorf("result %s, %v", out.Text, err)
	}
	if got := out.Journal[email.FactAttachments]; got != want {
		t.Errorf("journal fact %q, want %q", got, want)
	}
	if strings.Contains(out.Text, w.dir) || strings.Contains(out.Journal[email.FactAttachments], "%PDF") {
		t.Errorf("a path or the content leaked: %s, %v", out.Text, out.Journal)
	}

	plain, err := h.Run(context.Background(), json.RawMessage(`{"account": "work", "to": ["bob@example.test"], "subject": "s", "body": "b"}`))
	if err != nil || strings.Contains(plain.Text, "attachments") || plain.Journal != nil {
		t.Errorf("without attachments: %s, %v, %v", plain.Text, plain.Journal, err)
	}
}

func TestSendRunAttachmentRefusals(t *testing.T) {
	w := newAttachWorld(t)
	path := w.file(t, "report.pdf", "%PDF-1.4 report")
	ok := approved{Path: path, Size: int64(len("%PDF-1.4 report")), SHA256: digest("%PDF-1.4 report")}
	other := ok
	other.SHA256 = digest("other bytes")
	big := w.file(t, "big.pdf", "%PDF")
	noGuard := w.deps()
	noGuard.Guard = nil
	cases := []struct {
		name  string
		deps  email.Deps
		paths []string
		files []approved
		code  errcode.Code
	}{
		{"other bytes", w.deps(), []string{"report.pdf"}, []approved{other}, errcode.EmailAttachmentChanged},
		{"no entry", w.deps(), []string{"report.pdf"}, []approved{}, errcode.EmailAttachmentChanged},
		// The limit is checked again from the entries, before any read.
		{"over the limit", w.deps(), []string{"big.pdf"}, []approved{{Path: big, Size: 16 << 20, SHA256: digest("%PDF")}}, errcode.EmailAttachmentTooLarge},
		{"no guard: fail closed", noGuard, []string{"report.pdf"}, []approved{ok}, errcode.FilesNoFolder},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, _ := sendTool(t, c.deps)
			_, err := h.Run(context.Background(), json.RawMessage(attachArgs(t, c.paths, c.files)))
			if !errors.Is(err, command.ErrInvalidArgs) || codeOf(err) != c.code {
				t.Errorf("err = %v (code %q), want invalid with %s", err, codeOf(err), c.code)
			}
			if len(w.sender.drafts) != 0 {
				t.Errorf("sent %d emails, want none", len(w.sender.drafts))
			}
		})
	}
}

// TestAttachmentsLimitByKind: Outlook only has a limit of its own, Graph's
// direct send; every other kind sends up to MaxAttachmentsSize. The
// approval's limit is the encoded size of the attachments.
func TestAttachmentsLimitByKind(t *testing.T) {
	for kind, want := range map[string]int64{
		email.KindIMAPSMTP: 0, email.KindGmail: 0, email.KindAppleMail: 0, email.KindOutlookClassic: 0,
		email.KindOutlook: 3 << 20,
	} {
		if got := email.RequestLimit(kind); got != want {
			t.Errorf("%s: request limit %d, want %d", kind, got, want)
		}
		if err := email.CheckAccountLimit(kind, []int64{16 << 20}); (err != nil) != (want != 0) {
			t.Errorf("%s: 16 MiB: %v", kind, err)
		}
		if want == 0 && email.AttachmentsLimit(kind) != email.MaxAttachmentsSize {
			t.Errorf("%s: attachments limit %d", kind, email.AttachmentsLimit(kind))
		}
	}
	// Outlook: about 1.6 MiB of file, about 2.1 MiB once encoded.
	if got := email.AttachmentsLimit(email.KindOutlook); got != 2233944 {
		t.Errorf("Outlook: attachments limit %d", got)
	}
}

// TestOutlookAttachmentsLimitAgreesWithTheCheck: one file of the encoded
// size the approval tells passes Prepare's check; a byte more of file (4
// encoded), or a few KiB, is refused.
func TestOutlookAttachmentsLimitAgreesWithTheCheck(t *testing.T) {
	limit := email.AttachmentsLimit(email.KindOutlook)
	if limit%4 != 0 {
		t.Fatalf("limit %d is no encoded size", limit)
	}
	file := limit / 4 * 3 // encodes to limit exactly
	if err := email.CheckAccountLimit(email.KindOutlook, []int64{file}); err != nil {
		t.Errorf("a file encoding to the limit: %v", err)
	}
	for _, over := range []int64{1, 4 << 10} {
		if err := email.CheckAccountLimit(email.KindOutlook, []int64{file + over}); !errors.Is(err, email.ErrAttachmentsTooLargeForAccount) {
			t.Errorf("%d bytes over: %v", over, err)
		}
	}
}

// TestAttachmentNamesOfAMailApp: a mail app attaches each file under its
// own name; two names equal without case are refused before the approval.
func TestAttachmentNamesOfAMailApp(t *testing.T) {
	names := []string{"report.pdf", "Report.PDF"}
	for kind, refused := range map[string]bool{
		email.KindAppleMail: true, email.KindOutlookClassic: true,
		email.KindIMAPSMTP: false, email.KindGmail: false, email.KindOutlook: false,
	} {
		err := email.CheckNames(kind, names)
		if (err != nil) != refused {
			t.Errorf("%s: %v", kind, err)
		}
		if refused {
			c := email.ErrorCode("mac", err)
			if !errors.Is(err, email.ErrAttachmentNameTaken) || c == nil || c.Code != errcode.EmailAttachmentNameTaken || c.Params["name"] != "Report.PDF" {
				t.Errorf("%s: %v, code %+v", kind, err, c)
			}
		}
	}
	if err := email.CheckNames(email.KindAppleMail, []string{"a.pdf", "b.pdf"}); err != nil {
		t.Errorf("distinct names: %v", err)
	}
}

// TestSendMailEstimateIsNeverUnderTheRealRequest: the estimate of an
// Outlook request covers the real one, the text and headers in their
// margin, and stays close to it.
func TestSendMailEstimateIsNeverUnderTheRealRequest(t *testing.T) {
	for _, sizes := range [][]int64{nil, {0}, {1}, {57}, {1 << 20}, {1 << 20, 300 << 10, 7}} {
		got := email.SendMailEstimate(sizes)
		var files []email.OutgoingAttachment
		for i, n := range sizes {
			files = append(files, email.OutgoingAttachment{
				Name: strings.Repeat("é", 120) + strconv.Itoa(i) + ".pdf", ContentType: "application/pdf", Content: make([]byte, n),
			})
		}
		d := email.Draft{
			From: email.Address{Email: "alice@contoso.test"}, To: []email.Address{{Email: "bob@example.test"}},
			Subject: strings.Repeat("Q3 report ", 50), Text: strings.Repeat("The report. ", 4000), Attachments: files,
		}
		msg, err := compose.Render(d, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		real := int64(base64.StdEncoding.EncodedLen(len(msg.Copy)))
		if got < real || got > real+(200<<10) {
			t.Errorf("%v: estimate %d for a request of %d", sizes, got, real)
		}
	}
	// A file of 1.6 MiB fits; one of 3 MiB does not, by far.
	if err := email.CheckAccountLimit(email.KindOutlook, []int64{1600 << 10}); err != nil {
		t.Errorf("1.6 MiB: %v", err)
	}
	err := email.CheckAccountLimit(email.KindOutlook, []int64{3 << 20})
	if !errors.Is(err, email.ErrAttachmentsTooLargeForAccount) {
		t.Fatalf("3 MiB: %v", err)
	}
	c := email.ErrorCode("office", err)
	if c == nil || c.Code != errcode.EmailAttachmentsTooLargeForAccount || c.Params["account"] != "office" || c.Params["limit"] != "3145728" {
		t.Errorf("code %+v", c)
	}
}

// TestAttachmentContentType: the content first, the extension only when
// the content says nothing more.
func TestAttachmentContentType(t *testing.T) {
	if got := email.ContentType("notes.txt", []byte("%PDF-1.4 x")); got != "application/pdf" {
		t.Errorf("PDF bytes named .txt: %q", got)
	}
	binary := []byte{0, 1, 2, 3, 0xfe}
	want := mime.TypeByExtension(".wasm") // whatever this system's table says
	if want == "" {
		want = "application/octet-stream"
	}
	if got := email.ContentType("module.wasm", binary); got != want {
		t.Errorf("unknown bytes named .wasm: %q, want %q", got, want)
	}
	if got := email.ContentType("blob", binary); got != "application/octet-stream" {
		t.Errorf("unknown bytes, no extension: %q", got)
	}
}

func TestSendTargetsAttachments(t *testing.T) {
	w := newAttachWorld(t)
	path := w.file(t, "report.pdf", "x")
	tg := emailTargeter(t, w.deps(), email.ToolSend)
	if !slices.Contains(tg.TargetKinds(), command.TargetFolders) {
		t.Errorf("kinds = %v", tg.TargetKinds())
	}
	got, err := tg.Targets(context.Background(), json.RawMessage(attachArgs(t, []string{"report.pdf"}, nil)))
	if err != nil || !slices.Equal(got.Folders, []string{path}) {
		t.Errorf("folders = %v, %v", got.Folders, err)
	}
	// Without a guard, the path as written.
	d := w.deps()
	d.Guard = nil
	got, _ = emailTargeter(t, d, email.ToolSend).Targets(context.Background(), json.RawMessage(attachArgs(t, []string{"report.pdf"}, nil)))
	if !slices.Equal(got.Folders, []string{"report.pdf"}) {
		t.Errorf("folders without a guard = %v", got.Folders)
	}
}

// TestHashFileReadsTheSizeOfItsStat: a file grown or shrunk since its stat is
// refused, never hashed past one byte more than its stated size.
func TestHashFileReadsTheSizeOfItsStat(t *testing.T) {
	w := newAttachWorld(t)
	path := w.file(t, "report.pdf", "%PDF-1.4 report")
	size := int64(len("%PDF-1.4 report"))
	if sum, err := email.HashFile(context.Background(), path, size); err != nil || sum != digest("%PDF-1.4 report") {
		t.Errorf("hash = %q, %v", sum, err)
	}
	for _, stated := range []int64{size - 1, size + 1} {
		if _, err := email.HashFile(context.Background(), path, stated); !errors.Is(err, email.ErrChanged) {
			t.Errorf("a stat of %d for %d bytes: %v", stated, size, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := email.HashFile(ctx, path, size); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
