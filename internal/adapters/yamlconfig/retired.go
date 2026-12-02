package yamlconfig

import (
	"strings"

	"go.yaml.in/yaml/v3"
)

// retirement is a key or a value an older Kleia wrote and this one no
// longer reads (ADR 0086). The file is read strictly, so without this an
// upgrade would start in safe mode.
type retirement struct {
	// path leads to a key of the file, from its root.
	path []string
	// value, when set, retires that value alone: the key is removed when it
	// holds it, and so is the item of a list that equals it. Empty: the key
	// is retired whatever it holds.
	value string
}

// name is how the user is told about the retirement: "plugins",
// "knowledge.store.kind: qdrant".
func (retired retirement) name() string {
	name := strings.Join(retired.path, ".")
	if retired.value != "" {
		name += ": " + retired.value
	}
	return name
}

// retirements lists what the loader ignores. A removal adds its keys here.
var retirements = []retirement{
	// SearXNG is no longer a web search provider (E47-6).
	{path: []string{"modules", "websearch", "config", "provider"}, value: "searxng"},
	{path: []string{"modules", "websearch", "config", "searxng_url"}},
	// The CLI tools are gone: the bash tool, the gh and pandoc profiles and
	// the family of untrusted content they brought (E47-7).
	{path: []string{"modules", "bash"}},
	{path: []string{"modules", "gh"}},
	{path: []string{"modules", "pandoc"}},
	{path: []string{"contamination", "ignored_sources"}, value: "cli"},
	// The Wasm plugins are gone (E47-8): the installed plugins, the keys
	// trusted for them, and their contamination source.
	{path: []string{"plugins"}},
	{path: []string{"trusted_plugin_keys"}},
	{path: []string{"contamination", "ignored_sources"}, value: "plugin"},
	// The desktop no longer keeps its index on a Qdrant server of the
	// user's (E47-11): without its kind the store is the local index. The
	// key's reference could outlive the kind, kept for a later return.
	{path: []string{"knowledge", "store", "kind"}, value: "qdrant"},
	{path: []string{"knowledge", "store", "url"}},
	{path: []string{"knowledge", "store", "collection"}},
	{path: []string{"knowledge", "store", "trusted"}},
	{path: []string{"knowledge", "store", "api_key"}},
	{path: []string{"knowledge", "store", "api_key_for"}},
}

// withoutRetired returns the file without its retired keys and values, and
// their names. A file that holds none comes back untouched, byte for byte,
// so the line numbers of a syntax problem stay those of the user's file.
func withoutRetired(data []byte) ([]byte, []string) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil || len(document.Content) == 0 {
		return data, nil
	}
	var names []string
	for _, retired := range retirements {
		if strip(document.Content[0], retired.path, retired.value) {
			names = append(names, retired.name())
		}
	}
	if len(names) == 0 {
		return data, nil
	}
	cleaned, err := yaml.Marshal(&document)
	if err != nil {
		return data, nil
	}
	return cleaned, names
}

// strip removes what path names under node and tells whether it was there.
func strip(node *yaml.Node, path []string, value string) bool {
	if node.Kind != yaml.MappingNode {
		return false
	}
	for index := 0; index+1 < len(node.Content); index += 2 {
		if node.Content[index].Value != path[0] {
			continue
		}
		held := node.Content[index+1]
		switch {
		case len(path) > 1:
			return strip(held, path[1:], value)
		case value == "":
		case held.Kind == yaml.SequenceNode:
			return stripItems(held, value)
		case held.Kind != yaml.ScalarNode || held.Value != value:
			return false
		}
		node.Content = append(node.Content[:index], node.Content[index+2:]...)
		return true
	}
	return false
}

// stripItems removes the items of a list that equal value.
func stripItems(list *yaml.Node, value string) bool {
	kept := list.Content[:0]
	for _, item := range list.Content {
		if item.Kind != yaml.ScalarNode || item.Value != value {
			kept = append(kept, item)
		}
	}
	found := len(kept) != len(list.Content)
	list.Content = kept
	return found
}
