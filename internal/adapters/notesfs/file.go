package notesfs

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/ports"
)

// The front matter keys the adapter owns; the others are kept as they are.
const (
	keyID      = "id"
	keyTitle   = "title"
	keyCreated = "created"
	keyUpdated = "updated"
	// keyProject is the project the note is attached to (ADR 0082),
	// absent for none.
	keyProject = "project"
)

const fence = "---\n"

// file is one note file: its name in the folder, its front matter (nil when
// the file has none, or an unreadable one) and the note.
type file struct {
	name string
	meta *yaml.Node // a mapping
	note ports.Note
}

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// parse reads a note file. A file without a readable front matter is a note
// whose body is the whole file; modified stands for its missing dates.
func parse(name, text string, modified time.Time) *file {
	f := &file{name: name, note: ports.Note{Body: text, Created: modified, Updated: modified}}
	if meta, body, ok := split(text); ok {
		f.meta, f.note.Body = meta, body
	}
	f.note.ID = f.value(keyID)
	if !validID.MatchString(f.note.ID) {
		f.note.ID = derivedID(name)
	}
	f.note.Title = strings.TrimSpace(f.value(keyTitle))
	if f.note.Title == "" || strings.ContainsAny(f.note.Title, "\r\n") {
		f.note.Title = defaultTitle(name, f.note.Body)
	}
	if t, ok := parseTime(f.value(keyCreated)); ok {
		f.note.Created = t
	}
	if t, ok := parseTime(f.value(keyUpdated)); ok {
		f.note.Updated = t
	}
	f.note.Project = ports.ProjectID(strings.TrimSpace(f.value(keyProject)))
	return f
}

// split separates the front matter, a YAML mapping between two "---" lines
// at the top of the file, from the body.
func split(text string) (*yaml.Node, string, bool) {
	rest, ok := strings.CutPrefix(text, fence)
	if !ok {
		return nil, "", false
	}
	var head, body string
	switch {
	case strings.HasPrefix(rest, fence):
		body = rest[len(fence):]
	case strings.Contains(rest, "\n"+fence):
		i := strings.Index(rest, "\n"+fence)
		head, body = rest[:i+1], rest[i+1+len(fence):]
	case strings.HasSuffix(rest, "\n---"):
		head = rest[:len(rest)-len("---")]
	default:
		return nil, "", false
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(head), &doc); err != nil {
		return nil, "", false
	}
	if doc.Kind == 0 {
		return &yaml.Node{Kind: yaml.MappingNode}, body, true
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, "", false
	}
	return doc.Content[0], body, true
}

// value is the scalar of a front matter key, "" when absent.
func (f *file) value(key string) string {
	if f.meta == nil {
		return ""
	}
	for i := 0; i+1 < len(f.meta.Content); i += 2 {
		if f.meta.Content[i].Value == key && f.meta.Content[i+1].Kind == yaml.ScalarNode {
			return f.meta.Content[i+1].Value
		}
	}
	return ""
}

// set sets a front matter key in place, or adds it at the end.
func (f *file) set(key, value, tag string) {
	node := &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
	for i := 0; i+1 < len(f.meta.Content); i += 2 {
		if f.meta.Content[i].Value == key {
			old := f.meta.Content[i+1]
			node.LineComment, node.HeadComment, node.FootComment = old.LineComment, old.HeadComment, old.FootComment
			f.meta.Content[i+1] = node
			return
		}
	}
	f.meta.Content = append(f.meta.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, node)
}

// unset removes a front matter key.
func (f *file) unset(key string) {
	for i := 0; i+1 < len(f.meta.Content); i += 2 {
		if f.meta.Content[i].Value == key {
			f.meta.Content = append(f.meta.Content[:i], f.meta.Content[i+2:]...)
			return
		}
	}
}

// render is the content of the file: the front matter, then the body.
func (f *file) render() ([]byte, error) {
	if f.meta == nil {
		f.meta = &yaml.Node{Kind: yaml.MappingNode}
	}
	f.set(keyID, f.note.ID, "!!str")
	f.set(keyTitle, f.note.Title, "!!str")
	f.set(keyCreated, f.note.Created.Format(time.RFC3339), "!!timestamp")
	f.set(keyUpdated, f.note.Updated.Format(time.RFC3339), "!!timestamp")
	if f.note.Project == "" {
		f.unset(keyProject)
	} else {
		f.set(keyProject, string(f.note.Project), "!!str")
	}
	var buf bytes.Buffer
	buf.WriteString(fence)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(f.meta); err != nil {
		return nil, fmt.Errorf("cannot write the front matter of %s: %w", f.name, err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("cannot write the front matter of %s: %w", f.name, err)
	}
	buf.WriteString(fence)
	buf.WriteString(f.note.Body)
	return buf.Bytes(), nil
}

func parseTime(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// defaultTitle is the title of a note without one: its first "# " heading,
// or its file name.
func defaultTitle(name, body string) string {
	for line := range strings.Lines(body) {
		if h, ok := strings.CutPrefix(line, "# "); ok {
			if h = strings.TrimSpace(h); h != "" {
				return h
			}
		}
	}
	return strings.TrimSuffix(name, name[strings.LastIndex(name, "."):])
}

// derivedID is the stable id of a note file without one, from its name.
func derivedID(name string) string {
	sum := sha256.Sum256([]byte("notesfs:" + name))
	return "n" + strings.ToLower(idEncoding.EncodeToString(sum[:5]))
}
