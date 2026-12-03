package artifact

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

// The package of a presentation, as CheckDeck reads it: its parts are XML
// trees, its relationships resolve one part from another (ECMA-376, Open
// Packaging Conventions).

// relationshipsNamespace is the namespace of r:id.
const relationshipsNamespace = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"

// maxPartBytes bounds a part read from the archive, so that a small file
// cannot unpack into a huge one.
const maxPartBytes = 32 << 20

// errPartTooLarge: a part unpacks past maxPartBytes.
var errPartTooLarge = errors.New("a part of the package is too large")

// element is an XML element: its local name and namespace, its attributes,
// its children and its text. Its methods accept a nil element, which has no
// child and no attribute.
type element struct {
	space, name string
	attributes  []xml.Attr
	children    []*element
	text        string
}

// child is the first child named name.
func (node *element) child(name string) *element {
	if node == nil {
		return nil
	}
	for _, candidate := range node.children {
		if candidate.name == name {
			return candidate
		}
	}
	return nil
}

// elements are the children of the element; none for nil.
func (node *element) elements() []*element {
	if node == nil {
		return nil
	}
	return node.children
}

// path is the descendant reached through the names, a child at a time.
func (node *element) path(names ...string) *element {
	for _, name := range names {
		node = node.child(name)
	}
	return node
}

// attribute is the value of the attribute name, without a namespace.
func (node *element) attribute(name string) (string, bool) {
	if node == nil {
		return "", false
	}
	for _, attribute := range node.attributes {
		if attribute.Name.Space == "" && attribute.Name.Local == name {
			return attribute.Value, true
		}
	}
	return "", false
}

// relationship is the value of r:id.
func (node *element) relationship() string {
	if node == nil {
		return ""
	}
	for _, attribute := range node.attributes {
		if attribute.Name.Space == relationshipsNamespace && attribute.Name.Local == "id" {
			return attribute.Value
		}
	}
	return ""
}

// canonical writes the element as a text that does not depend on how the
// XML was written: namespaces by URI, attributes sorted, blank text left
// out.
func (node *element) canonical(builder *strings.Builder) {
	builder.WriteString("<" + node.space + " " + node.name)
	attributes := make([]string, 0, len(node.attributes))
	for _, attribute := range node.attributes {
		attributes = append(attributes, attribute.Name.Space+" "+attribute.Name.Local+"="+attribute.Value)
	}
	sort.Strings(attributes)
	for _, attribute := range attributes {
		builder.WriteString(" " + attribute)
	}
	builder.WriteString(">")
	if text := strings.TrimSpace(node.text); text != "" {
		builder.WriteString(node.text)
	}
	for _, child := range node.children {
		child.canonical(builder)
	}
	builder.WriteString("</>")
}

// parseXML reads an XML document into its root element.
func parseXML(data []byte) (*element, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var (
		root  *element
		stack []*element
	)
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("xml: %w", err)
		}
		switch value := token.(type) {
		case xml.StartElement:
			node := &element{space: value.Name.Space, name: value.Name.Local, attributes: value.Attr}
			if len(stack) == 0 {
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, node)
			}
			stack = append(stack, node)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(value)
			}
		}
	}
	if root == nil {
		return nil, errors.New("xml: no root element")
	}
	return root, nil
}

// deckPackage is the archive of a presentation, its parts parsed once.
type deckPackage struct {
	files  map[string]*zip.File
	parsed map[string]*element
}

func openPackage(data []byte) (*deckPackage, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("zip: %w", err)
	}
	files := make(map[string]*zip.File, len(archive.File))
	for _, file := range archive.File {
		files[file.Name] = file
	}
	return &deckPackage{files: files, parsed: map[string]*element{}}, nil
}

// part is the parsed part of the name.
func (deck *deckPackage) part(name string) (*element, error) {
	if parsed, ok := deck.parsed[name]; ok {
		return parsed, nil
	}
	file, ok := deck.files[name]
	if !ok {
		return nil, fmt.Errorf("no part %s", name)
	}
	reader, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("part %s: %w", name, err)
	}
	defer func() { _ = reader.Close() }()
	data, err := io.ReadAll(io.LimitReader(reader, maxPartBytes+1))
	if err != nil {
		return nil, fmt.Errorf("part %s: %w", name, err)
	}
	if len(data) > maxPartBytes {
		return nil, fmt.Errorf("part %s: %w", name, errPartTooLarge)
	}
	parsed, err := parseXML(data)
	if err != nil {
		return nil, fmt.Errorf("part %s: %w", name, err)
	}
	deck.parsed[name] = parsed
	return parsed, nil
}

// relationship is one relationship of a part: its type and the part it
// targets.
type relationship struct {
	kind, target string
}

// relationships are the relationships of the part source (the package's
// own for ""), by id; a part without any has none.
func (deck *deckPackage) relationships(source string) (map[string]relationship, error) {
	name := "_rels/.rels" // the package's own, for source ""
	if source != "" {
		name = path.Join(path.Dir(source), "_rels", path.Base(source)+".rels")
	}
	if _, ok := deck.files[name]; !ok {
		return map[string]relationship{}, nil
	}
	root, err := deck.part(name)
	if err != nil {
		return nil, err
	}
	found := map[string]relationship{}
	for _, item := range root.children {
		if mode, _ := item.attribute("TargetMode"); mode == "External" {
			continue
		}
		id, _ := item.attribute("Id")
		kind, _ := item.attribute("Type")
		target, _ := item.attribute("Target")
		if strings.HasPrefix(target, "/") {
			target = strings.TrimPrefix(target, "/")
		} else {
			target = path.Join(path.Dir(source), target)
		}
		found[id] = relationship{kind: kind, target: target}
	}
	return found, nil
}

// relatedOfType is the part source targets with a relationship of the
// type ending in suffix.
func (deck *deckPackage) relatedOfType(source, suffix string) (string, error) {
	found, err := deck.relationships(source)
	if err != nil {
		return "", err
	}
	for _, item := range found {
		if strings.HasSuffix(item.kind, suffix) {
			return item.target, nil
		}
	}
	return "", fmt.Errorf("%s has no %s", source, strings.TrimPrefix(suffix, "/"))
}
