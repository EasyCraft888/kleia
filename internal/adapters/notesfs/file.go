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
	name     string
	metadata *yaml.Node // a mapping
	note     ports.Note
}

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// parse reads a note file. A file without a readable front matter is a note
// whose body is the whole file; modified stands for its missing dates.
func parse(name, text string, modified time.Time) *file {
	file := &file{name: name, note: ports.Note{Body: text, Created: modified, Updated: modified}}
	if metadata, body, ok := split(text); ok {
		file.metadata, file.note.Body = metadata, body
	}
	file.note.ID = file.value(keyID)
	if !validID.MatchString(file.note.ID) {
		file.note.ID = derivedID(name)
	}
	file.note.Title = strings.TrimSpace(file.value(keyTitle))
	if file.note.Title == "" || strings.ContainsAny(file.note.Title, "\r\n") {
		file.note.Title = defaultTitle(name, file.note.Body)
	}
	if created, ok := parseTime(file.value(keyCreated)); ok {
		file.note.Created = created
	}
	if updated, ok := parseTime(file.value(keyUpdated)); ok {
		file.note.Updated = updated
	}
	file.note.Project = ports.ProjectID(strings.TrimSpace(file.value(keyProject)))
	return file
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
		end := strings.Index(rest, "\n"+fence)
		head, body = rest[:end+1], rest[end+1+len(fence):]
	case strings.HasSuffix(rest, "\n---"):
		head = rest[:len(rest)-len("---")]
	default:
		return nil, "", false
	}
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(head), &document); err != nil {
		return nil, "", false
	}
	if document.Kind == 0 {
		return &yaml.Node{Kind: yaml.MappingNode}, body, true
	}
	if document.Kind != yaml.DocumentNode || len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, "", false
	}
	return document.Content[0], body, true
}

// value is the scalar of a front matter key, "" when absent.
func (file *file) value(key string) string {
	if file.metadata == nil {
		return ""
	}
	for i := 0; i+1 < len(file.metadata.Content); i += 2 {
		if file.metadata.Content[i].Value == key && file.metadata.Content[i+1].Kind == yaml.ScalarNode {
			return file.metadata.Content[i+1].Value
		}
	}
	return ""
}

// set sets a front matter key in place, or adds it at the end.
func (file *file) set(key, value, tag string) {
	node := &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
	for i := 0; i+1 < len(file.metadata.Content); i += 2 {
		if file.metadata.Content[i].Value == key {
			old := file.metadata.Content[i+1]
			node.LineComment, node.HeadComment, node.FootComment = old.LineComment, old.HeadComment, old.FootComment
			file.metadata.Content[i+1] = node
			return
		}
	}
	file.metadata.Content = append(file.metadata.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, node)
}

// unset removes a front matter key.
func (file *file) unset(key string) {
	for i := 0; i+1 < len(file.metadata.Content); i += 2 {
		if file.metadata.Content[i].Value == key {
			file.metadata.Content = append(file.metadata.Content[:i], file.metadata.Content[i+2:]...)
			return
		}
	}
}

// render is the content of the file: the front matter, then the body.
func (file *file) render() ([]byte, error) {
	if file.metadata == nil {
		file.metadata = &yaml.Node{Kind: yaml.MappingNode}
	}
	file.set(keyID, file.note.ID, "!!str")
	file.set(keyTitle, file.note.Title, "!!str")
	file.set(keyCreated, file.note.Created.Format(time.RFC3339), "!!timestamp")
	file.set(keyUpdated, file.note.Updated.Format(time.RFC3339), "!!timestamp")
	if file.note.Project == "" {
		file.unset(keyProject)
	} else {
		file.set(keyProject, string(file.note.Project), "!!str")
	}
	var buffer bytes.Buffer
	buffer.WriteString(fence)
	encoder := yaml.NewEncoder(&buffer)
	encoder.SetIndent(2)
	if err := encoder.Encode(file.metadata); err != nil {
		return nil, fmt.Errorf("cannot write the front matter of %s: %w", file.name, err)
	}
	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("cannot write the front matter of %s: %w", file.name, err)
	}
	buffer.WriteString(fence)
	buffer.WriteString(file.note.Body)
	return buffer.Bytes(), nil
}

func parseTime(value string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

// defaultTitle is the title of a note without one: its first "# " heading,
// or its file name.
func defaultTitle(name, body string) string {
	for line := range strings.Lines(body) {
		if heading, ok := strings.CutPrefix(line, "# "); ok {
			if heading = strings.TrimSpace(heading); heading != "" {
				return heading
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
