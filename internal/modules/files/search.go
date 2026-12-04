package files

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// Search limits.
const (
	DefaultLimit = 50
	MaxLimit     = 200
	// MaxScanBytes: a larger file is matched by name only.
	MaxScanBytes = 4 << 20
	// MatchesPerFile caps the content matches of one file.
	MatchesPerFile = 5
	// SnippetRunes is the length of a content snippet.
	SnippetRunes = 160
)

// Match is one result of files.search (Output.Data is a []Match). A content
// match carries the line number and a snippet of the line.
type Match struct {
	Path     string    `json:"path"` // resolved absolute path
	Name     string    `json:"name"` // file name
	Size     int64     `json:"size"` // bytes
	Modified time.Time `json:"modified"`
	Line     int       `json:"line,omitempty"` // 1-based, content matches only
	Snippet  string    `json:"snippet,omitempty"`
}

const searchSchema = `{
  "type": "object",
  "properties": {
    "name": {"type": "string", "minLength": 1, "description": "Part of the file name, case-insensitive. The wildcards * and ? match the whole name (*.pdf)."},
    "content": {"type": "string", "minLength": 1, "description": "Text to find inside text files, case-insensitive. Each matching line is returned with its number."},
    "folder": {"type": "string", "minLength": 1, "description": "Search only in this folder (absolute, or relative to the first allowed folder). Default: every allowed folder."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 200, "description": "Maximum number of results (default 50)."}
  },
  "additionalProperties": false
}`

// Search is the files.search tool.
type Search struct {
	deps Deps
}

// Spec implements command.Handler.
func (s *Search) Spec() command.Spec {
	return command.Spec{
		Name: SearchName,
		Description: "Search the folders the user allowed for files by name and/or by content (give at least one). " +
			"Returns one line per file (path, size, modification date) or, for a content search, one line per match: path:line: snippet. " +
			"The application's own folders are never searched.",
		InputSchema: json.RawMessage(searchSchema),
		Activity:    &command.Activity{Object: "name"},
	}
}

// Effects implements command.Handler: searching changes nothing; a content
// match in a downloaded file raises the untrusted mark of the result, one in
// an artifact whose reading contaminates raises ports.SourceArtifact (ADR
// 0088).
func (s *Search) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted, Source: ports.SourceDownloadedFile}
}

type query struct {
	Name    string `json:"name"`
	Content string `json:"content"`
	Folder  string `json:"folder"`
	Limit   int    `json:"limit"`
}

func (q query) matchName(name string) bool {
	if q.Name == "" {
		return true
	}
	pattern, name := strings.ToLower(q.Name), strings.ToLower(name)
	if strings.ContainsAny(pattern, "*?[") {
		ok, _ := filepath.Match(pattern, name)
		return ok
	}
	return strings.Contains(name, pattern)
}

// Run implements command.Handler.
func (s *Search) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var q query
	if err := json.Unmarshal(args, &q); err != nil {
		return command.Output{}, fmt.Errorf("files.search: %w", command.ErrInvalidArgs)
	}
	if q.Name == "" && q.Content == "" {
		return command.Output{}, fmt.Errorf("files.search: give a name or a content to search for: %w", command.ErrInvalidArgs)
	}
	if _, err := filepath.Match(strings.ToLower(q.Name), ""); err != nil {
		return command.Output{}, fmt.Errorf("files.search: invalid name pattern: %w", command.ErrInvalidArgs)
	}
	if q.Limit <= 0 {
		q.Limit = DefaultLimit
	}
	g, err := s.deps.Guard()
	if err != nil {
		return command.Output{}, fmt.Errorf("files.search: %w", err)
	}
	roots, err := s.roots(g, q.Folder)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.search: %w", err)
	}
	w := &walker{ctx: ctx, guard: g, q: q, deps: s.deps, seen: map[string]bool{}}
	for _, root := range roots {
		w.root = root
		if err := filepath.WalkDir(root, w.visit); err != nil && !errors.Is(err, errLimit) {
			return command.Output{}, fmt.Errorf("files.search: %w", err)
		}
	}
	return w.output()
}

// roots returns the folders to search, resolved and checked.
func (s *Search) roots(g *fsguard.Guard, folder string) ([]string, error) {
	if folder != "" {
		root, err := check(g, folder)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("%s: not a folder", folder)
		}
		return []string{root}, nil
	}
	allowed := s.deps.allowed()
	if len(allowed) == 0 {
		return nil, refusal("", fsguard.ErrNoFolder)
	}
	var roots []string
	for _, a := range allowed {
		// An allowed folder inside a protected zone is skipped.
		if root, err := g.Check(a, fsguard.Read); err == nil {
			roots = append(roots, root)
		}
	}
	return roots, nil
}

var errLimit = errors.New("limit reached")

// walker visits the folders. It never follows a symbolic link to a folder;
// a link to a file is kept only when its target passes the guard and lies
// in the root being walked: a search returns content under its folders
// only, the ones its call was checked against (ADR 0079).
type walker struct {
	ctx      context.Context
	guard    *fsguard.Guard
	root     string // the resolved root being walked
	q        query
	deps     Deps
	seen     map[string]bool
	matches  []Match
	external bool
	// artifact: a snippet comes from an artifact whose reading contaminates.
	artifact bool
	full     bool
}

func (w *walker) visit(path string, d fs.DirEntry, err error) error {
	if cerr := w.ctx.Err(); cerr != nil {
		return fmt.Errorf("search stopped: %w", cerr)
	}
	if err != nil {
		// An unreadable entry is skipped, never fatal.
		if d != nil && d.IsDir() {
			return fs.SkipDir
		}
		return nil
	}
	resolved, cerr := w.guard.Check(path, fsguard.Read)
	if cerr != nil || !within(resolved, w.root) {
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	}
	if d.IsDir() || w.seen[resolved] {
		return nil
	}
	info, ok := regularFile(resolved)
	if !ok || !w.q.matchName(d.Name()) {
		return nil
	}
	w.seen[resolved] = true
	base := Match{Path: path, Name: d.Name(), Size: info.Size(), Modified: info.ModTime().UTC()}
	if w.q.Content == "" {
		return w.add(base)
	}
	return w.scan(resolved, base)
}

func (w *walker) add(m Match) error {
	if len(w.matches) >= w.q.Limit {
		w.full = true
		return errLimit
	}
	w.matches = append(w.matches, m)
	return nil
}

// scan adds the lines of a text file that contain the searched text.
func (w *walker) scan(path string, base Match) error {
	if base.Size > MaxScanBytes {
		return nil
	}
	data, ok := textFile(path)
	if !ok {
		return nil
	}
	needle := strings.ToLower(w.q.Content)
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 0, 64<<10), MaxScanBytes)
	found := 0
	for n := 1; sc.Scan() && found < MatchesPerFile; n++ {
		line := sc.Text()
		at := strings.Index(strings.ToLower(line), needle)
		if at < 0 {
			continue
		}
		m := base
		m.Line, m.Snippet = n, snippet(line, at)
		if err := w.add(m); err != nil {
			return err
		}
		found++
		if w.deps.downloaded(path) {
			w.external = true
		}
		// A snippet of an artifact whose reading contaminates (ADR 0088),
		// checked at its first one.
		if found == 1 && !w.artifact && w.deps.fromArtifact(w.ctx, path, func() ([]byte, error) { return data, nil }) {
			w.artifact = true
		}
	}
	return nil
}

// regularFile stats a file; a folder, a device or an error is not one.
func regularFile(path string) (fs.FileInfo, bool) {
	info, err := os.Stat(path)
	return info, err == nil && info.Mode().IsRegular()
}

// textFile reads a file whole; an unreadable or binary file is skipped.
func textFile(path string) ([]byte, bool) {
	data, err := os.ReadFile(path) // #nosec G304 -- path checked by fsguard
	return data, err == nil && isText(data)
}

// snippet returns the line around the match, at most SnippetRunes long.
func snippet(line string, at int) string {
	line = strings.TrimSpace(strings.ToValidUTF8(line, ""))
	runes := []rune(line)
	if len(runes) <= SnippetRunes {
		return line
	}
	start := len([]rune(line[:min(at, len(line))])) - SnippetRunes/3
	start = max(0, min(start, len(runes)-SnippetRunes))
	out := string(runes[start : start+SnippetRunes])
	if start > 0 {
		out = "…" + out
	}
	if start+SnippetRunes < len(runes) {
		out += "…"
	}
	return out
}

func (w *walker) output() (command.Output, error) {
	matches := w.matches
	if matches == nil {
		matches = []Match{}
	}
	data, err := json.Marshal(matches)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.search: %w", err)
	}
	var b strings.Builder
	switch {
	case len(matches) == 0:
		b.WriteString("No file matches.")
	case w.full:
		fmt.Fprintf(&b, "First %d results (limit reached; narrow the search to see more):", len(matches))
	default:
		fmt.Fprintf(&b, "%d results:", len(matches))
	}
	for _, m := range matches {
		b.WriteByte('\n')
		if m.Line > 0 {
			fmt.Fprintf(&b, "%s:%d: %s", m.Path, m.Line, m.Snippet)
			continue
		}
		fmt.Fprintf(&b, "%s (%d bytes, modified %s)", m.Path, m.Size, m.Modified.Format(time.RFC3339))
	}
	output := command.Output{Text: b.String(), Data: data, External: w.external}
	if w.artifact {
		output.Sources = []ports.TaintSource{ports.SourceArtifact}
	}
	return output, nil
}
