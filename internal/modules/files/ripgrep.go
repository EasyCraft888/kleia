package files

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// Ripgrep (E13-9, ADR 0076): when rg is installed, files.search runs it
// over each root instead of walking the folders itself. Kleia builds the
// whole command line, the model's text goes only into attached values and
// after "--", and every path rg reports goes through the guard again, as
// the walker's do. rg missing, failing to start or failing outright: the
// walker runs, with the same results.
const (
	ripgrepName = "rg"
	// ripgrepTimeout bounds one run of rg; when it expires the search
	// stops, as when the call is cancelled.
	ripgrepTimeout = 30 * time.Second
	// ripgrepMaxOutput bounds what is kept of one run's output; past the
	// cap rg is stopped (see ripgrepRoot).
	ripgrepMaxOutput = 4 << 20
	// ripgrepRecordBytes is a generous size of what rg prints per result:
	// a JSON match record with its begin and end records, or a listed path.
	ripgrepRecordBytes = 4 << 10
)

// ripgrepCap is the output cap of one run: enough for the results the
// search may keep, so that rg, which has no global limit, is stopped soon
// after it found them (StopAtCap) instead of searching every file. A name
// search without a glob lists every file: it keeps the whole cap.
func ripgrepCap(q query) int {
	per := ripgrepRecordBytes
	if q.Content != "" {
		per *= MatchesPerFile
	} else if _, ok := nameGlob(q.Name); !ok {
		return ripgrepMaxOutput
	}
	return min(ripgrepMaxOutput, q.Limit*per)
}

// ripgrep runs the search through rg, filling w as the walker would. It
// reports false, with w left empty, when the walker must run instead.
func (s *Search) ripgrep(ctx context.Context, w *walker, roots []string) (bool, error) {
	if s.deps.Locator == nil || s.deps.Runner == nil {
		return false, nil
	}
	bin, err := s.deps.Locator.Locate(ripgrepName)
	if errors.Is(err, ports.ErrBinaryMissing) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("ripgrep: %w", err)
	}
	for _, root := range roots {
		if w.full {
			break
		}
		ok, err := s.ripgrepRoot(ctx, w, bin, root)
		if err != nil || !ok {
			w.reset()
			return false, err
		}
	}
	return true, nil
}

// ripgrepRoot runs rg over one root and adds what it found.
func (s *Search) ripgrepRoot(ctx context.Context, w *walker, bin, root string) (bool, error) {
	zones, ok := s.zoneGlobs(root)
	if !ok {
		return false, nil
	}
	run, cancel := context.WithTimeout(ctx, ripgrepTimeout)
	defer cancel()
	res, err := s.deps.Runner.Run(run, ports.ProcessRequest{
		Path: bin, Args: ripgrepArgs(w.q, root, zones), Dir: root,
		Env: ripgrepEnv(), MaxOutput: ripgrepCap(w.q), StopAtCap: true,
	})
	switch {
	case err != nil && run.Err() != nil:
		return false, fmt.Errorf("search stopped: %w", run.Err())
	case errors.Is(err, ports.ErrBinaryMissing), errors.Is(err, ports.ErrProcessStart):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("ripgrep: %w", err)
	case res.Stopped:
		// Stopped at the cap: an answer, cut; its exit code says nothing.
	case res.ExitCode < 0 || res.ExitCode > 2:
		return false, nil
	}
	var records []rgRecord
	if w.q.Content == "" {
		records = pathRecords(completeRecords(res.Stdout, 0))
	} else {
		records = matchRecords(completeRecords(res.Stdout, '\n'))
	}
	// Exit 2 is an error of rg's; with records it is a partial answer (a
	// file it could not read), without any it is no answer at all.
	if !res.Stopped && res.ExitCode == 2 && len(records) == 0 {
		return false, nil
	}
	w.addRecords(records)
	if res.Stopped || res.Truncated {
		// A cut answer is the limit reached only when it holds the limit.
		// Short of it, the cut may have dropped what the walker keeps (a
		// long line, records of files the guard rejects): the walker runs.
		if len(w.matches) < w.q.Limit {
			return false, nil
		}
		w.full = true
	}
	return true, nil
}

// ripgrepArgs is rg's command line over root: fixed flags, the name filter
// and the protected zones as globs, the content as an attached value, the
// root after "--". Never --pre, --search-zip or --follow.
func ripgrepArgs(q query, root string, zones []string) []string {
	var args []string
	if q.Content == "" {
		// -0: paths end with NUL, so a name holding a newline stays whole.
		args = []string{"--no-config", "--files", "-0"}
	} else {
		args = []string{
			"--no-config", "--json", "--fixed-strings", "--ignore-case",
			"--max-count", strconv.Itoa(MatchesPerFile), "--max-filesize", "4M",
		}
	}
	args = append(args, "--hidden", "--no-ignore", "--no-follow", "--no-messages", "--color", "never")
	// The name glob comes before the zones: of rg's globs the last that
	// matches wins, so a zone stays excluded even when its name matches.
	if glob, ok := nameGlob(q.Name); ok {
		args = append(args, "--glob="+glob)
	}
	args = append(args, zones...)
	if q.Content != "" {
		args = append(args, "--regexp="+q.Content)
	}
	return append(args, "--", root)
}

// zoneGlobs excludes from rg's walk of root the protected zones inside it.
// A zone whose path cannot be written as a glob leaves the search to the
// walker (false).
func (s *Search) zoneGlobs(root string) ([]string, bool) {
	var globs []string
	for _, zone := range s.deps.Protected {
		if resolved, err := filepath.EvalSymlinks(zone); err == nil {
			zone = resolved
		}
		rel, err := filepath.Rel(root, filepath.Clean(zone))
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		rel = filepath.ToSlash(rel)
		if strings.Contains(rel, `\`) {
			return nil, false
		}
		glob := globEscape(rel)
		globs = append(globs, "--glob=!/"+glob, "--glob=!/"+glob+"/**")
	}
	return globs, true
}

// nameGlob is the name filter as an rg glob, case-insensitive through
// character classes (rg's --iglob would outrank the zone globs). It only
// narrows what rg lists: matchName decides. A pattern rg would read
// differently gives no glob (false): every file is listed.
func nameGlob(name string) (string, bool) {
	pattern := strings.ToLower(name)
	if pattern == "" || strings.ContainsAny(pattern, `[\`) || strings.HasPrefix(pattern, "!") {
		return "", false
	}
	wild := strings.ContainsAny(pattern, "*?")
	var b strings.Builder
	if !wild {
		b.WriteByte('*')
	}
	for _, r := range pattern {
		switch {
		case wild && (r == '*' || r == '?'):
			b.WriteRune(r)
		case strings.ContainsRune("*?{}]", r):
			b.WriteString("[" + string(r) + "]")
		default:
			b.WriteString(foldClass(r))
		}
	}
	if !wild {
		b.WriteByte('*')
	}
	return b.String(), true
}

// foldClass is a rune, or the class of its case variants.
func foldClass(r rune) string {
	variants := string(r)
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		variants += string(f)
	}
	if len(variants) == len(string(r)) {
		return variants
	}
	return "[" + variants + "]"
}

// globEscape makes a path a literal rg glob.
func globEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune("*?[]{}", r) {
			b.WriteString("[" + string(r) + "]")
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ripgrepEnv is what rg inherits: nothing of Kleia's environment but what
// it needs to run, never RIPGREP_CONFIG_PATH.
func ripgrepEnv() []string {
	var env []string
	for _, k := range []string{"PATH", "HOME", "USERPROFILE", "SystemRoot", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// completeRecords are the records of an output, each ended by sep; a last
// record cut by the output cap is dropped.
func completeRecords(out []byte, sep byte) [][]byte {
	records := bytes.Split(out, []byte{sep})
	return records[:len(records)-1]
}

// rgRecord is one thing rg found: a file (--files), or a matching line.
type rgRecord struct {
	path string
	line int
	text string
	at   int // byte offset of rg's first submatch
}

// pathRecords reads the output of rg --files -0: one path per record.
func pathRecords(paths [][]byte) []rgRecord {
	var records []rgRecord
	for _, p := range paths {
		if len(p) > 0 {
			records = append(records, rgRecord{path: string(p)})
		}
	}
	return records
}

// rgText is a string of rg's JSON: text, or base64 bytes when it is not
// valid UTF-8.
type rgText struct {
	Text  *string `json:"text"`
	Bytes string  `json:"bytes"`
}

func (t rgText) value() (string, bool) {
	if t.Text != nil {
		return *t.Text, true
	}
	b, err := base64.StdEncoding.DecodeString(t.Bytes)
	return string(b), err == nil && t.Bytes != ""
}

type rgJSON struct {
	Type string `json:"type"`
	Data struct {
		Path       rgText `json:"path"`
		Lines      rgText `json:"lines"`
		LineNumber int    `json:"line_number"`
		Submatches []struct {
			Start int `json:"start"`
		} `json:"submatches"`
	} `json:"data"`
}

// matchRecords reads the "match" lines of rg --json; any other line, or
// one that is not a whole record, is dropped.
func matchRecords(lines [][]byte) []rgRecord {
	var records []rgRecord
	for _, l := range lines {
		var j rgJSON
		if json.Unmarshal(l, &j) != nil || j.Type != "match" || j.Data.LineNumber < 1 {
			continue
		}
		path, ok := j.Data.Path.value()
		text, tok := j.Data.Lines.value()
		if !ok || !tok {
			continue
		}
		r := rgRecord{path: path, line: j.Data.LineNumber, text: strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r")}
		if len(j.Data.Submatches) > 0 {
			r.at = j.Data.Submatches[0].Start
		}
		records = append(records, r)
	}
	return records
}

// rgFile is what the guard said of a path rg reported.
type rgFile struct {
	base     Match
	resolved string
	ok       bool
	found    int
}

// addRecords adds the records that pass the guard, as the walker adds what
// it visits, until the limit is reached (w.full).
func (w *walker) addRecords(records []rgRecord) {
	files := map[string]*rgFile{}
	for _, r := range records {
		f, known := files[r.path]
		if !known {
			f = w.accept(r.path)
			files[r.path] = f
		}
		if !f.ok {
			continue
		}
		if w.q.Content == "" {
			if w.add(f.base) != nil {
				return
			}
			continue
		}
		if f.found >= MatchesPerFile {
			continue
		}
		m := f.base
		at := strings.Index(strings.ToLower(r.text), strings.ToLower(w.q.Content))
		if at < 0 {
			at = r.at
		}
		m.Line, m.Snippet = r.line, snippet(r.text, at)
		if w.add(m) != nil {
			return
		}
		f.found++
		if w.deps.downloaded(f.resolved) {
			w.external = true
		}
	}
}

// accept checks a path rg reported as the walker checks what it visits:
// the guard, a regular file not seen yet, the name, and for a content
// search a text file within the scan size. The path is cleaned as the
// walker's are: on Windows rg keeps the separators of the root it was
// given, and a match must read the same whichever backend found it.
func (w *walker) accept(path string) *rgFile {
	if !filepath.IsAbs(path) {
		return &rgFile{}
	}
	path = filepath.Clean(path)
	resolved, err := w.guard.Check(path, fsguard.Read)
	if err != nil || w.seen[resolved] {
		return &rgFile{}
	}
	info, ok := regularFile(resolved)
	name := filepath.Base(path)
	if !ok || !w.q.matchName(name) {
		return &rgFile{}
	}
	if w.q.Content != "" {
		if info.Size() > MaxScanBytes {
			return &rgFile{}
		}
		if _, text := textFile(resolved); !text {
			return &rgFile{}
		}
	}
	w.seen[resolved] = true
	return &rgFile{
		base:     Match{Path: path, Name: name, Size: info.Size(), Modified: info.ModTime().UTC()},
		resolved: resolved, ok: true,
	}
}

// reset empties the accumulator before the walker takes over.
func (w *walker) reset() {
	w.matches, w.seen, w.external, w.full = nil, map[string]bool{}, false, false
}
