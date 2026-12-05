package yamlconfig

import (
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/ports"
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
	// carry, when set, is given the file and what the key holds before the
	// key is removed: it writes the choice the retired setting held into
	// the settings that replace it.
	carry func(root, held *yaml.Node)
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
	// The routing table of document analysis is gone: the Kleia toolkit is
	// the only reader of documents (E47-10).
	{path: []string{"documents", "routes"}, carry: carryDocumentRoutes},
	// The summary of the commands to confirm is a micro-feature of the light
	// model, with its switch (ADR 0098, F15-6).
	{path: []string{"explain_commands"}, carry: carryExplainCommands},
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
		if retired.carry != nil {
			if held := find(document.Content[0], retired.path); held != nil {
				retired.carry(document.Content[0], held)
			}
		}
		if strip(document.Content[0], retired.path, retired.value) {
			names = append(names, retired.name())
		}
	}
	names = append(names, stripReservedServers(document.Content[0])...)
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

// carryDocumentRoutes keeps the choice a retired documents.routes held
// (E47-10). The table was how the user chose who reads documents; the
// Kleia toolkit is now the only reader, chosen by documents.provider. A
// table that sent a type to the toolkit becomes that choice; any other
// table leaves no reader, as it did. The consents are left as they are: a
// toolkit off this computer that was never consented to still reads
// nothing.
func carryDocumentRoutes(root, routes *yaml.Node) {
	provider := []string{"documents", "provider"}
	if namesToolkit(routes) && find(root, provider) == nil {
		put(root, provider, ports.KleiaToolkit)
	}
}

// carryExplainCommands keeps the choice a retired explain_commands held
// (F15-6): its value becomes the explicit value of the light model's
// switch light_model.command_summaries, even when it equals the switch's
// default, unless the file already sets that switch, which then wins.
func carryExplainCommands(root, held *yaml.Node) {
	summaries := []string{"light_model", "command_summaries"}
	if held.Kind != yaml.ScalarNode || find(root, summaries) != nil {
		return
	}
	if section := find(root, summaries[:1]); section != nil && section.Kind == yaml.ScalarNode && section.Value == "" {
		*section = yaml.Node{Kind: yaml.MappingNode} // an empty section
	}
	put(root, summaries, held.Value)
}

// namesToolkit tells whether a routing table sends a type to the toolkit.
func namesToolkit(routes *yaml.Node) bool {
	if routes.Kind != yaml.MappingNode {
		return false
	}
	for index := 1; index < len(routes.Content); index += 2 {
		for _, id := range routes.Content[index].Content {
			if id.Value == ports.KleiaToolkit {
				return true
			}
		}
	}
	return false
}

// find is what path names under node; nil when it is not there.
func find(node *yaml.Node, path []string) *yaml.Node {
	if node.Kind != yaml.MappingNode || len(path) == 0 {
		return nil
	}
	name, rest := path[0], path[1:]
	for index := 0; index+1 < len(node.Content); index += 2 {
		if node.Content[index].Value != name {
			continue
		}
		if len(rest) == 0 {
			return node.Content[index+1]
		}
		return find(node.Content[index+1], rest)
	}
	return nil
}

// put writes value at path under node, adding the sections that lead to
// it.
func put(node *yaml.Node, path []string, value string) {
	if node.Kind != yaml.MappingNode || len(path) == 0 {
		return
	}
	name, rest := path[0], path[1:]
	held := find(node, []string{name})
	if held == nil {
		held = &yaml.Node{Kind: yaml.MappingNode}
		if len(rest) == 0 {
			held = &yaml.Node{Kind: yaml.ScalarNode, Value: value}
		}
		node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: name}, held)
	}
	put(held, rest, value)
}

// stripReservedServers removes the MCP servers whose id a built-in module
// owns (ADR 0099, audit K-13) and returns their names, "mcp.servers: gh".
// A file written before the ids were reserved loads: the server is not
// started, the user is told once, and the next save leaves it out.
func stripReservedServers(root *yaml.Node) []string {
	servers := find(root, []string{"mcp", "servers"})
	if servers == nil || servers.Kind != yaml.SequenceNode {
		return nil
	}
	var names []string
	kept := servers.Content[:0]
	for _, server := range servers.Content {
		id := find(server, []string{"id"})
		if id != nil && id.Kind == yaml.ScalarNode && ports.ReservedServerID(id.Value) {
			names = append(names, "mcp.servers: "+id.Value)
			continue
		}
		kept = append(kept, server)
	}
	servers.Content = kept
	return names
}
