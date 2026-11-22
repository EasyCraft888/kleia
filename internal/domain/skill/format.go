// Package skill is the format of a skill (ADR 0017): a folder compatible with
// Agent Skills, whose SKILL.md is a YAML front matter then Markdown
// instructions, with optional text resources. It parses and checks a skill's
// files, and renders the index the assistant sees. It reads no disk: the
// files come from the SkillStore adapter or from an import.
package skill

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ManifestFile is the file every skill has at its root.
const ManifestFile = "SKILL.md"

// Limits of a skill (ADR 0017).
const (
	MaxNameLength        = 64
	MaxDescriptionLength = 1024
	MaxVersionLength     = 32
	MaxInstructions      = 64 << 10 // body of SKILL.md, bytes
	MaxFileSize          = 256 << 10
	MaxFiles             = 50 // SKILL.md included
	MaxTotalSize         = 2 << 20
	MaxDepth             = 3 // folders under the skill's root
)

// Limit names, the "limit" parameter of skills.too_large.
const (
	LimitInstructions = "instructions"
	LimitFile         = "file"
	LimitFiles        = "files"
	LimitTotal        = "total"
	LimitDepth        = "depth"
)

// Manifest field names, the "field" parameter of skills.invalid_manifest.
const (
	FieldFrontMatter  = "front_matter"
	FieldName         = "name"
	FieldDescription  = "description"
	FieldVersion      = "version"
	FieldAllowedTools = "allowed-tools"
	FieldInstructions = "instructions"
)

var namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// resourceTypes are the extensions a resource may have: text, never code.
var resourceTypes = []string{".md", ".txt", ".json", ".yaml", ".yml", ".csv", ".tsv"}

// Package is a parsed, valid skill.
type Package struct {
	Manifest ports.SkillManifest
	// ManifestFile is the whole SKILL.md.
	ManifestFile string
	// Instructions is the body of SKILL.md.
	Instructions string
	// Resources are the other files, by path.
	Resources []ports.SkillFile
	// Size is the size of every file, in bytes.
	Size int64
}

// Paths are the paths of the resources.
func (p Package) Paths() []string {
	out := make([]string, len(p.Resources))
	for i, f := range p.Resources {
		out[i] = f.Path
	}
	return out
}

// ValidName checks a skill name.
func ValidName(name string) error {
	if len(name) == 0 || len(name) > MaxNameLength || !namePattern.MatchString(name) {
		return refuse(errcode.SkillsInvalidName, "name", name)
	}
	return nil
}

// Skipped tells whether a path is left out of a skill without refusing it:
// a hidden file or folder (.DS_Store, .git/), or the __MACOSX folder of an
// archive made on a Mac.
func Skipped(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if strings.HasPrefix(seg, ".") || seg == "__MACOSX" {
			return true
		}
	}
	return false
}

// CleanPath checks a path relative to the skill's root: slash-separated, no
// "..", not absolute. It returns the cleaned path.
func CleanPath(p string) (string, error) {
	p = strings.ReplaceAll(p, "\\", "/")
	clean := path.Clean(p)
	if p == "" || path.IsAbs(p) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", refuse(errcode.SkillsInvalidFile, "path", p)
	}
	return clean, nil
}

// Parse checks the files of a skill and returns it parsed. Hidden files and
// __MACOSX are left out; any other problem refuses the whole skill with an
// error code.
func Parse(files []ports.SkillFile) (Package, error) {
	var pkg Package
	var manifest []byte
	seen := map[string]bool{}
	for _, f := range files {
		p, err := CleanPath(f.Path)
		if err != nil {
			return Package{}, err
		}
		if Skipped(p) {
			continue
		}
		if seen[p] {
			return Package{}, refuse(errcode.SkillsInvalidFile, "path", p)
		}
		seen[p] = true
		if strings.Count(p, "/") > MaxDepth {
			return Package{}, refuse(errcode.SkillsTooLarge, "limit", LimitDepth, "path", p)
		}
		pkg.Size += int64(len(f.Content))
		if p == ManifestFile {
			manifest = f.Content
			continue
		}
		if err := checkResource(p, f.Content); err != nil {
			return Package{}, err
		}
		pkg.Resources = append(pkg.Resources, ports.SkillFile{Path: p, Content: f.Content})
	}
	if manifest == nil {
		return Package{}, refuse(errcode.SkillsMissingManifest)
	}
	if len(seen) > MaxFiles {
		return Package{}, refuse(errcode.SkillsTooLarge, "limit", LimitFiles)
	}
	if pkg.Size > MaxTotalSize {
		return Package{}, refuse(errcode.SkillsTooLarge, "limit", LimitTotal)
	}
	m, body, err := parseManifest(manifest)
	if err != nil {
		return Package{}, err
	}
	pkg.Manifest, pkg.Instructions, pkg.ManifestFile = m, body, string(manifest)
	slices.SortFunc(pkg.Resources, func(a, b ports.SkillFile) int { return strings.Compare(a.Path, b.Path) })
	return pkg, nil
}

func checkResource(p string, content []byte) error {
	if !slices.Contains(resourceTypes, strings.ToLower(path.Ext(p))) || !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
		return refuse(errcode.SkillsInvalidFile, "path", p)
	}
	if len(content) > MaxFileSize {
		return refuse(errcode.SkillsTooLarge, "limit", LimitFile, "path", p)
	}
	return nil
}

// frontMatter is the part of the manifest Kleia reads; other keys are kept
// in the file and ignored.
type frontMatter struct {
	Name         yaml.Node `yaml:"name"`
	Description  yaml.Node `yaml:"description"`
	Version      yaml.Node `yaml:"version"`
	AllowedTools yaml.Node `yaml:"allowed-tools"`
}

// Split separates the front matter of SKILL.md from its body. ok is false
// when the file does not start with a front matter.
func Split(content []byte) (front, body string, ok bool) {
	s := strings.TrimPrefix(string(content), "\uFEFF")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		return "", "", false
	}
	rest := s[len("---\n"):]
	end := strings.Index(rest, "\n---\n")
	switch {
	case strings.HasPrefix(rest, "---\n"):
		return "", rest[len("---\n"):], true
	case end >= 0:
		return rest[:end+1], rest[end+len("\n---\n"):], true
	case strings.HasSuffix(rest, "\n---"):
		return rest[:len(rest)-len("---")], "", true
	}
	return "", "", false
}

func parseManifest(content []byte) (ports.SkillManifest, string, error) {
	invalid := func(field string) error { return refuse(errcode.SkillsInvalidManifest, "field", field) }
	if !utf8.Valid(content) {
		return ports.SkillManifest{}, "", invalid(FieldFrontMatter)
	}
	front, body, ok := Split(content)
	if !ok {
		return ports.SkillManifest{}, "", invalid(FieldFrontMatter)
	}
	var fm frontMatter
	if err := yaml.Unmarshal([]byte(front), &fm); err != nil {
		return ports.SkillManifest{}, "", invalid(FieldFrontMatter)
	}
	var m ports.SkillManifest
	var err error
	if m.Name, err = scalar(fm.Name, true); err != nil {
		return m, "", invalid(FieldName)
	}
	if err := ValidName(m.Name); err != nil {
		return m, "", err
	}
	if m.Description, err = scalar(fm.Description, true); err != nil || utf8.RuneCountInString(m.Description) > MaxDescriptionLength {
		return m, "", invalid(FieldDescription)
	}
	if m.Version, err = scalar(fm.Version, false); err != nil || utf8.RuneCountInString(m.Version) > MaxVersionLength {
		return m, "", invalid(FieldVersion)
	}
	if m.AllowedTools, err = tools(fm.AllowedTools); err != nil {
		return m, "", invalid(FieldAllowedTools)
	}
	if strings.TrimSpace(body) == "" {
		return m, "", invalid(FieldInstructions)
	}
	if len(body) > MaxInstructions {
		return m, "", refuse(errcode.SkillsTooLarge, "limit", LimitInstructions, "path", ManifestFile)
	}
	return m, body, nil
}

type fieldError struct{}

func (fieldError) Error() string { return "invalid field" }

// scalar reads a string field: a YAML scalar (a number such as 1.0 is kept
// as written), trimmed. required refuses an absent or empty field.
func scalar(n yaml.Node, required bool) (string, error) {
	if n.Kind == 0 || (n.Kind == yaml.ScalarNode && n.Tag == "!!null") {
		if required {
			return "", fieldError{}
		}
		return "", nil
	}
	if n.Kind != yaml.ScalarNode {
		return "", fieldError{}
	}
	v := strings.TrimSpace(n.Value)
	if required && v == "" {
		return "", fieldError{}
	}
	return v, nil
}

// tools reads allowed-tools: a list of names, or one string of names
// separated by spaces or commas.
func tools(n yaml.Node) ([]string, error) {
	var names []string
	switch n.Kind {
	case 0:
		return nil, nil
	case yaml.ScalarNode:
		if n.Tag == "!!null" {
			return nil, nil
		}
		names = strings.FieldsFunc(n.Value, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' })
	case yaml.SequenceNode:
		for _, item := range n.Content {
			if item.Kind != yaml.ScalarNode || strings.TrimSpace(item.Value) == "" {
				return nil, fieldError{}
			}
			names = append(names, strings.TrimSpace(item.Value))
		}
	default:
		return nil, fieldError{}
	}
	return names, nil
}

// refuse is a refusal of the format: an error code and its parameters.
func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("skill: %w", errcode.New(code, params...))
}
