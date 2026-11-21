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
		Description: "Read a text file in the folders the user allowed. Returns its content, cut after " +
			fmt.Sprint(MaxReadBytes/1024) + " KiB (the result then says it is truncated). " +
			"Binary files cannot be read. Paths outside the allowed folders or in the application's own folders are refused.",
		InputSchema: json.RawMessage(readSchema),
	}
}

// Effects implements command.Handler: reading changes nothing; a downloaded
// file raises the untrusted mark of its own result.
func (r *Read) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

// Run implements command.Handler.
func (r *Read) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("files.read: %w", command.ErrInvalidArgs)
	}
	g, err := r.deps.guard()
	if err != nil {
		return command.Output{}, fmt.Errorf("files.read: %w", err)
	}
	path, err := check(g, in.Path)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.read: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return command.Output{}, fmt.Errorf("files.read: %w", err)
	}
	res, err := readText(path)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.read: %s: %w", in.Path, err)
	}
	res.Downloaded = r.deps.downloaded(path)
	data, err := json.Marshal(res)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.read: %w", err)
	}
	text := res.Content
	if res.Truncated {
		text += fmt.Sprintf("\n\n[Truncated: only the first %d of %d bytes are shown.]", len(res.Content), res.Size)
	}
	return command.Output{Text: text, Data: data, External: res.Downloaded}, nil
}

// errBinary refuses a file that is not UTF-8 text.
var errBinary = errors.New("binary file: only text files can be read")

func readText(path string) (ReadResult, error) {
	info, err := os.Stat(path)
	if err != nil {
		return ReadResult{}, fmt.Errorf("cannot read the file: %w", err)
	}
	if info.IsDir() {
		return ReadResult{}, errors.New("this is a folder; use files.search to list its files")
	}
	if !info.Mode().IsRegular() {
		return ReadResult{}, errors.New("not a regular file")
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
