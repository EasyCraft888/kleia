package files

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// MaxReadBytes caps the content returned by files.read; a longer file is
// truncated, and the result says so.
const MaxReadBytes = 256 << 10

// ReadResult is the structured result of files.read (Output.Data).
type ReadResult struct {
	Path      string `json:"path"`      // resolved absolute path
	Size      int64  `json:"size"`      // size of the whole file, in bytes
	Content   string `json:"content"`   // text, at most MaxReadBytes
	Truncated bool   `json:"truncated"` // the file is longer than Content
	// TextSize is the length of the text converted from a document (PDF,
	// Office, image), in bytes; zero for a text file.
	TextSize int64 `json:"textSize,omitempty"`
	// Downloaded marks a file that came from the Internet: external content.
	Downloaded bool `json:"downloaded"`
}

const readSchema = `{
  "type": "object",
  "required": ["path"],
  "properties": {
    "path": {"type": "string", "minLength": 1, "description": "Path of the file: absolute, or relative to the first allowed folder."}
  },
  "additionalProperties": false
}`

// Read is the files.read tool.
type Read struct {
	deps Deps
}

// Spec implements command.Handler.
func (r *Read) Spec() command.Spec {
	return command.Spec{
		Name: ReadName,
		Description: "Reads text files and PDF, Word, Excel, PowerPoint, OpenDocument and image files (converted to text) " +
			"in the folders the user allowed. Returns the content, cut after " +
			fmt.Sprint(MaxReadBytes/1024) + " KiB (the result then says it is truncated). " +
			"Other binary files cannot be read; do not try other tools to read them. " +
			"Paths outside the allowed folders or in the application's own folders are refused.",
		InputSchema: json.RawMessage(readSchema),
		Activity:    &command.Activity{Object: "path"},
	}
}

// Effects implements command.Handler: reading changes nothing; a downloaded
// file raises the untrusted mark of its own result, an artifact whose
// reading contaminates raises ports.SourceArtifact (ADR 0088).
func (r *Read) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted, Source: ports.SourceDownloadedFile}
}

// Run implements command.Handler.
func (r *Read) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("files.read: %w", command.ErrInvalidArgs)
	}
	if err := ctx.Err(); err != nil {
		return command.Output{}, fmt.Errorf("files.read: %w", err)
	}
	res, err := r.deps.readForModel(ctx, in.Path)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.read: %w", err)
	}
	data, err := json.Marshal(res)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.read: %w", err)
	}
	text := res.Content
	if res.Truncated {
		total := res.Size
		if res.TextSize > 0 {
			total = res.TextSize
		}
		text += fmt.Sprintf("\n\n[Truncated: only the first %d of %d bytes are shown.]", len(res.Content), total)
	}
	return command.Output{Text: text, Data: data, External: res.Downloaded, Sources: r.deps.artifactSources(ctx, res.Path)}, nil
}

// readForModel reads a file for the model: a text file as read does; a
// PDF, Office or image file converted to text by the extractor (E42-46).
func (d Deps) readForModel(ctx context.Context, path string) (ReadResult, error) {
	resolved, err := d.resolve(path)
	if err != nil {
		return ReadResult{}, err
	}
	res, err := readText(resolved)
	if errors.Is(err, errBinary) {
		res, err = d.readDocument(ctx, resolved)
	}
	if err != nil {
		return ReadResult{}, fmt.Errorf("%s: %w", path, err)
	}
	res.Downloaded = d.downloaded(resolved)
	return res, nil
}

// Preview reads a text file for the user's own preview in the interface:
// the same folder rules and size cap as files.read, nothing sent to the
// model. A refusal wraps ErrRefused and the guard's error; a binary file,
// a folder or a special file wraps ErrNotText; a missing file wraps
// fs.ErrNotExist.
func (d Deps) Preview(path string) (ReadResult, error) {
	return d.read(path)
}

// resolve resolves the path through the current guard, for reading.
func (d Deps) resolve(path string) (string, error) {
	g, err := d.Guard()
	if err != nil {
		return "", err
	}
	return check(g, path)
}

// read resolves the path through the current guard and reads the text file.
func (d Deps) read(path string) (ReadResult, error) {
	resolved, err := d.resolve(path)
	if err != nil {
		return ReadResult{}, err
	}
	res, err := readText(resolved)
	if err != nil {
		return ReadResult{}, fmt.Errorf("%s: %w", path, err)
	}
	res.Downloaded = d.downloaded(resolved)
	return res, nil
}

// ErrNotText marks a path that is not a text file: binary content, a
// folder, a special file.
var ErrNotText = errors.New("not a text file")

// notText is a reason why a path is not a text file, for the model.
type notText string

func (e notText) Error() string        { return string(e) }
func (e notText) Is(target error) bool { return target == ErrNotText }

// errBinary refuses a file that is not UTF-8 text.
var errBinary error = notText("binary file: this format cannot be read; do not try other tools to read it")

func readText(path string) (ReadResult, error) {
	info, err := os.Stat(path)
	if err != nil {
		return ReadResult{}, fmt.Errorf("cannot read the file: %w", err)
	}
	if info.IsDir() {
		return ReadResult{}, notText("this is a folder; use files.search to list its files")
	}
	if !info.Mode().IsRegular() {
		return ReadResult{}, notText("not a regular file")
	}
	f, err := os.Open(path) // #nosec G304 -- path checked by fsguard
	if err != nil {
		return ReadResult{}, fmt.Errorf("cannot read the file: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, MaxReadBytes+1))
	if err != nil {
		return ReadResult{}, fmt.Errorf("cannot read the file: %w", err)
	}
	truncated := len(data) > MaxReadBytes
	if truncated {
		data = trimRune(data[:MaxReadBytes])
	}
	if !isText(data) {
		return ReadResult{}, errBinary
	}
	return ReadResult{Path: path, Size: info.Size(), Content: string(data), Truncated: truncated}, nil
}

// isText tells UTF-8 text from binary content.
func isText(data []byte) bool {
	return bytes.IndexByte(data, 0) < 0 && utf8.Valid(data)
}

// trimRune drops a character cut in the middle by the size cap.
func trimRune(data []byte) []byte {
	for i := 0; i < utf8.UTFMax && len(data) > 0 && !utf8.Valid(data); i++ {
		data = data[:len(data)-1]
	}
	return data
}
