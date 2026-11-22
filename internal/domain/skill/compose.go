package skill

import (
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/errcode"
)

// Compose writes a SKILL.md from the fields a form edits: name,
// description, version (removed when empty) and instructions. The other
// keys of the previous front matter (allowed-tools, license, metadata…) are
// kept in place; previous is "" for a new skill. The result is checked by
// Parse when the skill is written.
func Compose(previous, name, description, version, instructions string) ([]byte, error) {
	root := &yaml.Node{Kind: yaml.MappingNode}
	if previous != "" {
		front, _, ok := Split([]byte(previous))
		var doc yaml.Node
		if ok && yaml.Unmarshal([]byte(front), &doc) == nil && len(doc.Content) == 1 && doc.Content[0].Kind == yaml.MappingNode {
			root = doc.Content[0]
		}
	}
	set(root, FieldName, strings.TrimSpace(name))
	set(root, FieldDescription, strings.TrimSpace(description))
	set(root, FieldVersion, strings.TrimSpace(version))
	front, err := yaml.Marshal(root)
	if err != nil {
		return nil, refuse(errcode.SkillsInvalidManifest, "field", FieldFrontMatter)
	}
	body := strings.TrimRight(strings.ReplaceAll(instructions, "\r\n", "\n"), "\n") + "\n"
	return []byte("---\n" + string(front) + "---\n" + body), nil
}

// set gives a key of a mapping a string value, in place, appended when
// absent; an empty value removes the key.
func set(m *yaml.Node, key, value string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		if value == "" {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
		m.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
		return
	}
	if value == "" {
		return
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
}
