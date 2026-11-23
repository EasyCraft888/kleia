package acceptance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Attachment steps (E17-1): the real attachment rules (domain/attachment),
// the file system store in the attachments folder of appdirs, the SQLite
// conversation store and the settings file parser, in a temporary
// application folder. The files module is driven as in files_steps_test.go,
// through the agent loop and the real Command.

type attachWorld struct {
	root     string
	dirs     appdirs.Dirs
	blobs    *attachmentfs.Store
	db       *sqlite.Store
	limits   ports.AttachmentLimits
	parts    map[string]ports.AttachmentPart // by file name
	convs    map[string]*ports.Conversation
	err      error // the last refusal
	accepted []ports.AttachmentPart
	reopened ports.Conversation
	files    *filesWorld
}

// attachContent is the bytes of a described content ("a PDF document", "the
// same PDF document").
func attachContent(desc string) ([]byte, error) {
	for _, article := range []string{"the same ", "the ", "an ", "a "} {
		desc = strings.TrimPrefix(desc, article)
	}
	// Images are real ones (E17-8): the agent decodes them.
	if data, ok, err := imageContent(desc); ok {
		return data, err
	}
	if data, ok := textContent(desc); ok {
		return data, nil
	}
	if data, ok := pdfContent(desc); ok {
		return data, nil
	}
	if data, ok, err := officeContent(desc); ok {
		return data, err
	}
	switch desc {
	case "plain text":
		return []byte("Meeting notes\n- budget Q3\n"), nil
	case "Go source code":
		return []byte("package main\n\nfunc main() {\n\tprintln(\"kleia\")\n}\n"), nil
	case "PDF document":
		return []byte("%PDF-1.7\n% Kleia attachment test document 7f3a\n%%EOF\n"), nil
	case "Word document":
		return zipOf(map[string]string{"[Content_Types].xml": ooxmlTypes("wordprocessingml.document.main"), "word/document.xml": "<w/>"})
	case "Excel workbook":
		return zipOf(map[string]string{"[Content_Types].xml": ooxmlTypes("spreadsheetml.sheet.main"), "xl/workbook.xml": "<x/>"})
	case "PowerPoint presentation":
		return zipOf(map[string]string{"[Content_Types].xml": ooxmlTypes("presentationml.presentation.main"), "ppt/presentation.xml": "<p/>"})
	case "OpenDocument text":
		return zipOf(map[string]string{"mimetype": "application/vnd.oasis.opendocument.text", "content.xml": "<o/>"})
	case "plain zip archive":
		return zipOf(map[string]string{"readme.txt": "hello"})
	case "MP3 recording":
		return []byte("ID3\x04\x00\x00\x00\x00\x00\x00kleia mp3"), nil
	case "M4A recording":
		return []byte("\x00\x00\x00\x20ftypM4A \x00\x00\x00\x00M4A mp42isom"), nil
	case "MP4 video":
		return []byte("\x00\x00\x00\x20ftypisom\x00\x00\x02\x00isomiso2avc1mp41"), nil
	case "binary data":
		return []byte{0x00, 0x01, 0x02, 0x03, 0xfe, 0x10, 0x00}, nil
	}
	return nil, fmt.Errorf("unknown content %q", desc)
}

func ooxmlTypes(main string) string {
	return `<?xml version="1.0"?><Types><Override PartName="/main.xml" ContentType="application/vnd.openxmlformats-officedocument.` + main + `+xml"/></Types>`
}

func zipOf(entries map[string]string) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	// ODF: the mimetype entry comes first.
	names := []string{"mimetype", "[Content_Types].xml"}
	for name := range entries {
		if name != "mimetype" && name != "[Content_Types].xml" {
			names = append(names, name)
		}
	}
	for _, name := range names {
		content, ok := entries[name]
		if !ok {
			continue
		}
		method := zip.Deflate
		if name == "mimetype" {
			method = zip.Store // ODF: stored uncompressed
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(content)); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func sha(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (w *attachWorld) open(ctx context.Context) error {
	if w.db != nil {
		return nil
	}
	if err := os.MkdirAll(w.dirs.Data, 0o700); err != nil {
		return err
	}
	db, err := openStore(ctx, w.dirs.Database)
	if err != nil {
		return err
	}
	w.db = db
	return nil
}

func (w *attachWorld) restart(ctx context.Context) error {
	if w.db != nil {
		if err := w.db.Close(); err != nil {
			return err
		}
		w.db = nil
	}
	return w.open(ctx)
}

func (w *attachWorld) attach(ctx context.Context, name, desc string) (ports.AttachmentPart, error) {
	data, err := attachContent(desc)
	if err != nil {
		return ports.AttachmentPart{}, err
	}
	// A refusal is the outcome under test, kept in w.err; only a broken
	// scenario is a step error.
	var parts []ports.AttachmentPart
	parts, w.err = attachment.Add(ctx, w.blobs, w.limits, nil, attachment.File{Name: name, Data: data})
	if len(parts) == 0 {
		return ports.AttachmentPart{}, nil
	}
	w.parts[name] = parts[0]
	return parts[0], nil
}

// attachToConversation adds a user message holding the attachment to a
// conversation, and saves it.
func (w *attachWorld) attachToConversation(ctx context.Context, name, desc, conv string) error {
	p, err := w.attach(ctx, name, desc)
	if err != nil {
		return err
	}
	if w.err != nil {
		return w.err
	}
	if err := w.open(ctx); err != nil {
		return err
	}
	c, ok := w.convs[conv]
	if !ok {
		now := time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)
		c = &ports.Conversation{ID: ports.ConversationID(conv), Title: conv, CreatedAt: now, UpdatedAt: now}
		w.convs[conv] = c
	}
	c.Messages = append(c.Messages, ports.Message{
		Role: ports.RoleUser, Origin: ports.OriginUser,
		Parts: []ports.Part{ports.TextPart{Text: "Have a look"}, p},
	})
	return w.db.Save(ctx, *c)
}

func (w *attachWorld) blobCount() (int, error) {
	n := 0
	err := filepath.WalkDir(w.dirs.Attachments, func(_ string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.SkipAll
		}
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			n++
		}
		return nil
	})
	return n, err
}

func (w *attachWorld) blobExists(ctx context.Context, desc string) (bool, error) {
	data, err := attachContent(desc)
	if err != nil {
		return false, err
	}
	_, err = w.blobs.Get(ctx, sha(data))
	if errors.Is(err, ports.ErrAttachmentNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (w *attachWorld) parseSettings(yaml string) error {
	s, problems := yamlconfig.Parse([]byte(yaml))
	if len(problems) > 0 {
		return fmt.Errorf("settings: %v", problems)
	}
	w.limits = s.Attachments
	return nil
}

// attachTextFiles attaches n text files of size MB to one message, together
// (a drop of several files): all are checked before any is stored.
func (w *attachWorld) attachTextFiles(ctx context.Context, n, mb int) {
	files := make([]attachment.File, 0, n)
	for i := 1; i <= n; i++ {
		files = append(files, attachment.File{Name: fmt.Sprintf("%d.txt", i), Data: bytes.Repeat([]byte{'a' + byte(i)}, mb<<20)})
	}
	w.accepted, w.err = attachment.Add(ctx, w.blobs, w.limits, nil, files...)
}

func (w *attachWorld) refused(code string, table *godog.Table) error {
	coded, ok := errcode.As(w.err)
	if !ok || string(coded.Code) != code {
		return fmt.Errorf("error %w, want the code %s", w.err, code)
	}
	want := map[string]string{}
	for _, row := range table.Rows {
		want[row.Cells[0].Value] = row.Cells[1].Value
	}
	if fmt.Sprint(coded.Params) != fmt.Sprint(want) {
		return fmt.Errorf("parameters %v, want %v", coded.Params, want)
	}
	return nil
}

func (w *attachWorld) dbHolds(data []byte) (bool, error) {
	needles := [][]byte{data, []byte(base64.StdEncoding.EncodeToString(data))}
	for _, suffix := range []string{"", "-wal"} {
		raw, err := os.ReadFile(w.dirs.Database + suffix)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		for _, n := range needles {
			if bytes.Contains(raw, n) {
				return true, nil
			}
		}
	}
	return false, nil
}

// laterAttachSteps are the steps, on the attachments world, of a ticket
// whose steps file stays out of the build (a build tag) until its
// production code lands: the file adds them here from its init.
var laterAttachSteps []func(sc *godog.ScenarioContext, world func() *attachWorld)

func initAttachments(sc *godog.ScenarioContext) {
	var w *attachWorld
	for _, steps := range laterAttachSteps {
		steps(sc, func() *attachWorld { return w })
	}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w != nil {
			if w.db != nil {
				_ = w.db.Close()
			}
			if w.files != nil {
				_ = os.RemoveAll(w.files.root)
			}
			_ = os.RemoveAll(w.root)
		}
		return ctx, nil
	})

	step(sc, `^Kleia's folders are in a fresh application folder$`, func() error {
		tmp, err := os.MkdirTemp("", "kleia-attachments-")
		if err != nil {
			return err
		}
		root, err := filepath.EvalSymlinks(tmp)
		if err != nil {
			return err
		}
		dirs := appdirs.In(filepath.Join(root, appdirs.Name))
		w = &attachWorld{
			root: root, dirs: dirs, blobs: attachmentfs.New(dirs.Attachments),
			limits: attachment.DefaultLimits(),
			parts:  map[string]ports.AttachmentPart{}, convs: map[string]*ports.Conversation{},
		}
		return nil
	})

	// Attaching.
	step(sc, `^the user attaches "([^"]+)" holding (.+)$`, func(ctx context.Context, name, desc string) error {
		_, err := w.attach(ctx, name, desc)
		return err
	})
	step(sc, `^the user attached "([^"]+)" holding (.+) to a message of the conversation "([^"]+)"$`, func(ctx context.Context, name, desc, conv string) error {
		return w.attachToConversation(ctx, name, desc, conv)
	})
	step(sc, `^the user attached "([^"]+)" holding (a [^"]+)$`, func(ctx context.Context, name, desc string) error {
		if _, err := w.attach(ctx, name, desc); err != nil {
			return err
		}
		return w.err
	})
	step(sc, `^both attachments have for id the SHA-256 of (.+)$`, func(desc string) error {
		data, err := attachContent(desc)
		if err != nil {
			return err
		}
		if len(w.parts) != 2 {
			return fmt.Errorf("%d attachments, err %w", len(w.parts), w.err)
		}
		for name, p := range w.parts {
			if p.ID != sha(data) {
				return fmt.Errorf("%s: id %s, want %s", name, p.ID, sha(data))
			}
		}
		return nil
	})
	step(sc, `^Kleia's attachments folder holds (\d+) blobs?$`, func(want int) error {
		n, err := w.blobCount()
		if err != nil {
			return err
		}
		if n != want {
			return fmt.Errorf("%d blobs in %s", n, w.dirs.Attachments)
		}
		return nil
	})
	step(sc, `^the attachment "([^"]+)" is of kind "([^"]+)" with the media type "([^"]+)"$`, func(name, kind, mediaType string) error {
		p, ok := w.parts[name]
		if !ok {
			return fmt.Errorf("%s not attached: %w", name, w.err)
		}
		if string(p.Kind) != kind || p.MediaType != mediaType {
			return fmt.Errorf("kind %s, media type %s", p.Kind, p.MediaType)
		}
		return nil
	})
	step(sc, `^the attachment is refused with the code "([^"]+)" and the parameters:$`, func(code string, table *godog.Table) error {
		return w.refused(code, table)
	})

	// The message and its persistence.
	step(sc, `^Kleia restarts and reopens the conversation "([^"]+)"$`, func(ctx context.Context, conv string) error {
		if err := w.restart(ctx); err != nil {
			return err
		}
		c, err := w.db.Load(ctx, ports.ConversationID(conv))
		w.reopened = c
		return err
	})
	step(sc, `^its message holds the attachment "([^"]+)" of kind "([^"]+)", with its size and the SHA-256 of (.+) as id$`, func(name, kind, desc string) error {
		data, err := attachContent(desc)
		if err != nil {
			return err
		}
		want := ports.AttachmentPart{ID: sha(data), Name: name, MediaType: "application/pdf", Size: int64(len(data)), Kind: ports.AttachmentKind(kind)}
		for _, m := range w.reopened.Messages {
			for _, p := range m.Parts {
				if reflect.DeepEqual(p, ports.Part(want)) {
					return nil
				}
			}
		}
		return fmt.Errorf("messages %+v, want %+v", w.reopened.Messages, want)
	})
	step(sc, `^the database does not hold the bytes of (.+)$`, func(desc string) error {
		data, err := attachContent(desc)
		if err != nil {
			return err
		}
		held, err := w.dbHolds(data)
		if err != nil {
			return err
		}
		if held {
			return errors.New("the bytes are inlined in the database")
		}
		return nil
	})
	step(sc, `^the store returns the bytes of (.+) for that id$`, func(ctx context.Context, desc string) error {
		data, err := attachContent(desc)
		if err != nil {
			return err
		}
		got, err := w.blobs.Get(ctx, sha(data))
		if err != nil {
			return err
		}
		if !bytes.Equal(got, data) {
			return fmt.Errorf("blob %q", got)
		}
		return nil
	})
	step(sc, `^the conversation "([^"]+)" is not tainted$`, func(string) error {
		if w.reopened.Contaminated {
			return errors.New("the conversation is tainted")
		}
		return nil
	})
	step(sc, `^the database holds the conversation "([^"]+)" saved with an inline PNG image, as before attachments$`, func(ctx context.Context, conv string) error {
		if err := w.open(ctx); err != nil {
			return err
		}
		if err := w.db.Close(); err != nil {
			return err
		}
		w.db = nil
		png, err := attachContent("a PNG image")
		if err != nil {
			return err
		}
		// The parts as the codec wrote them before E17-1.
		parts := `[{"type":"text","text":"Look"},{"type":"image","mediaType":"image/png","data":"` + base64.StdEncoding.EncodeToString(png) + `"}]`
		raw, err := sql.Open("sqlite", "file:"+w.dirs.Database)
		if err != nil {
			return err
		}
		defer func() { _ = raw.Close() }()
		if _, err := raw.ExecContext(ctx, `INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, ?, 0, 0)`, conv, conv); err != nil {
			return err
		}
		_, err = raw.ExecContext(ctx, `INSERT INTO messages (conversation_id, seq, role, origin, parts) VALUES (?, 0, 'user', 'user', ?)`, conv, parts)
		return err
	})
	step(sc, `^its message holds the inline PNG image, byte for byte$`, func() error {
		png, err := attachContent("a PNG image")
		if err != nil {
			return err
		}
		if len(w.reopened.Messages) != 1 || len(w.reopened.Messages[0].Parts) != 2 {
			return fmt.Errorf("messages %+v", w.reopened.Messages)
		}
		img, ok := w.reopened.Messages[0].Parts[1].(ports.ImagePart)
		if !ok || img.MediaType != "image/png" || !bytes.Equal(img.Data, png) {
			return fmt.Errorf("part %+v", w.reopened.Messages[0].Parts[1])
		}
		return nil
	})

	// Deleting a conversation.
	step(sc, `^the user deletes the conversation "([^"]+)"$`, func(ctx context.Context, conv string) error {
		if err := w.open(ctx); err != nil {
			return err
		}
		w.err = attachment.NewKeeper(w.db, w.blobs, nil).DeleteConversation(ctx, ports.ConversationID(conv))
		if coded, ok := errcode.As(w.err); ok && coded.Code == errcode.ConversationNotFound {
			return nil // checked by the next step
		}
		return w.err
	})
	step(sc, `^the deletion fails with the code "([^"]+)"$`, func(code string) error {
		if coded, ok := errcode.As(w.err); !ok || string(coded.Code) != code {
			return fmt.Errorf("error %w, want %s", w.err, code)
		}
		return nil
	})
	step(sc, `^the conversation "([^"]+)" no longer exists$`, func(ctx context.Context, conv string) error {
		if _, err := w.db.Load(ctx, ports.ConversationID(conv)); !errors.Is(err, ports.ErrConversationNotFound) {
			return fmt.Errorf("load: %w", err)
		}
		return nil
	})
	step(sc, `^the blob of (.+) is (deleted|kept)$`, func(ctx context.Context, desc, state string) error {
		exists, err := w.blobExists(ctx, desc)
		if err != nil {
			return err
		}
		if exists != (state == "kept") {
			return fmt.Errorf("blob exists: %v", exists)
		}
		return nil
	})

	// The limits.
	step(sc, `^the settings file says nothing about attachments$`, func() error {
		return w.parseSettings("version: 1\n")
	})
	step(sc, `^the settings file limits attachments to (\d+) MB per file, (\d+) files per message and (\d+) MB per message$`, func(file, count, message int) error {
		return w.parseSettings(fmt.Sprintf("version: 1\nattachments:\n  max_file_mb: %d\n  max_files: %d\n  max_message_mb: %d\n", file, count, message))
	})
	step(sc, `^the settings file sets the text budget to (\d+) KB$`, func(kb int) error {
		return w.parseSettings(fmt.Sprintf("version: 1\nattachments:\n  max_text_kb: %d\n", kb))
	})
	step(sc, `^the settings file attaches a pasted text above (\d+) characters$`, func(n int) error {
		return w.parseSettings(fmt.Sprintf("version: 1\nattachments:\n  paste_text_chars: %d\n", n))
	})
	step(sc, `^a pasted text is attached above (\d+) characters$`, func(n int) error {
		if w.limits.PasteTextChars != n {
			return fmt.Errorf("threshold %d characters", w.limits.PasteTextChars)
		}
		return nil
	})
	step(sc, `^the settings file sets the row limit of a sheet to (\d+) rows$`, func(rows int) error {
		return w.parseSettings(fmt.Sprintf("version: 1\nattachments:\n  max_sheet_rows: %d\n", rows))
	})
	step(sc, `^the row limit of a sheet is (\d+) rows$`, func(rows int) error {
		if w.limits.MaxSheetRows != rows {
			return fmt.Errorf("row limit %d", w.limits.MaxSheetRows)
		}
		return nil
	})
	step(sc, `^the text budget is (\d+) KB$`, func(kb int) error {
		if w.limits.MaxTextBytes != int64(kb)<<10 {
			return fmt.Errorf("text budget %d bytes", w.limits.MaxTextBytes)
		}
		return nil
	})
	step(sc, `^the attachment limits are (\d+) MB per file, (\d+) files per message and (\d+) MB per message$`, func(file, count, message int) error {
		want := ports.AttachmentLimits{MaxFileBytes: int64(file) << 20, MaxCount: count, MaxMessageBytes: int64(message) << 20}
		got := w.limits
		got.MaxTextBytes = 0     // the text budget (E17-9) is checked on its own
		got.PasteTextChars = 0   // and the threshold of pasted text (E17-6)
		got.MaxPDFPages = 0      // and the page limit of a PDF (E17-10)
		got.MaxSheetRows = 0     // and the rows of a sheet (E17-11)
		got.MaxAudioDuration = 0 // and the duration limit of audio and video (E17-13)
		if got != want {
			return fmt.Errorf("limits %+v, want %+v", w.limits, want)
		}
		return nil
	})
	step(sc, `^the user attaches a text file of (\d+) MB to one message$`, func(ctx context.Context, mb int) {
		w.attachTextFiles(ctx, 1, mb)
	})
	step(sc, `^the user attaches (\d+) text files of (\d+) MB to one message$`, func(ctx context.Context, n, mb int) {
		w.attachTextFiles(ctx, n, mb)
	})
	step(sc, `^the message is accepted with (\d+) attachments$`, func(n int) error {
		if w.err != nil || len(w.accepted) != n {
			return fmt.Errorf("%d attachments, error %w", len(w.accepted), w.err)
		}
		return nil
	})

	// The files module.
	step(sc, `^the user allowed a folder that holds Kleia's folders$`, func() error {
		f, err := newFilesWorld()
		if err != nil {
			return err
		}
		f.app = w.dirs
		f.settings.AllowedFolders = []string{w.root}
		w.files = f
		return nil
	})
	step(sc, `^the model calls "([^"]+)" on the blob of (.+)$`, func(tool, desc string) error {
		data, err := attachContent(desc)
		if err != nil {
			return err
		}
		id := sha(data)
		blob := filepath.Join(w.dirs.Attachments, id[:2], id)
		args := map[string]any{"path": blob}
		switch tool {
		case "files.create":
			args = map[string]any{"path": filepath.Join(filepath.Dir(blob), "planted.txt"), "content": "x"}
		case "files.delete":
			args = map[string]any{"paths": []string{blob}}
		}
		return w.files.call(tool, args)
	})
	step(sc, `^the model is told "([^"]+)"$`, func(reason string) error {
		r, err := w.files.result()
		if err != nil {
			return err
		}
		if !r.IsError || !strings.Contains(r.Content, reason) {
			return fmt.Errorf("the model received %+v", r)
		}
		return nil
	})
}
