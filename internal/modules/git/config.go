package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
)

// entry is a variable of a git configuration file, as written.
type entry struct {
	section, subsection, name, value string
	sub                              bool // the section has a subsection
}

// key is the variable's name as git shows it: section[.subsection].name.
func (e entry) key() string {
	if e.sub {
		return e.section + "." + e.subsection + "." + e.name
	}
	return e.section + "." + e.name
}

// config is the repository's own configuration: <commondir>/config, then
// <gitdir>/config.worktree.
type config []entry

// allowedKeys are the only variables a repository's own configuration may
// set: what git init, git clone, a linked work tree, a submodule and the
// tracking of a branch write, and the author. Anything else (a program to
// run, a proxy, a push target or refspec, an include) is refused, so git
// reads no setting of the repository's that Kleia has not vetted. A pattern
// is "section.name" or "section.*.name" (any subsection); allowedValues
// narrows some of them further.
var allowedKeys = []string{
	"core.repositoryformatversion", "core.filemode", "core.bare", "core.logallrefupdates",
	"core.ignorecase", "core.precomposeunicode", "core.symlinks", "core.autocrlf", "core.eol",
	"core.safecrlf", "core.sparsecheckout", "core.worktree",
	"extensions.objectformat", "extensions.worktreeconfig", "extensions.refstorage",
	"remote.*.url", "remote.*.pushurl", "remote.*.fetch",
	"branch.*.remote", "branch.*.merge", "branch.*.rebase",
	"submodule.*.url", "submodule.*.active",
	"user.name", "user.email",
	"init.defaultbranch", "pull.rebase",
}

// matches tells whether the entry is the variable a pattern of allowedKeys
// names.
func (e entry) matches(pattern string) bool {
	parts := strings.Split(pattern, ".")
	if !strings.EqualFold(parts[0], e.section) {
		return false
	}
	name := strings.ToLower(e.name)
	if len(parts) == 2 {
		return !e.sub && name == parts[1]
	}
	return e.sub && name == parts[2]
}

// allowedValues are the values an allowed variable may take, when not any:
// an extension git does not know about changes how it reads the repository
// (extensions.partialClone fetches missing objects from a remote), and a
// fetch refspec may only write its own remote's tracking refs.
var allowedValues = map[string]func(entry) bool{
	"extensions.objectformat":   oneOf(false, "sha1", "sha256"),
	"extensions.worktreeconfig": oneOf(true, "true", "false", "yes", "no", "on", "off", "1", "0"),
	"extensions.refstorage":     oneOf(false, "files", "reftable"),
	"remote.*.fetch":            tracking,
}

func oneOf(fold bool, values ...string) func(entry) bool {
	return func(e entry) bool {
		v := e.value
		if fold {
			v = strings.ToLower(v)
		}
		return slices.Contains(values, v)
	}
}

// tracking tells whether a fetch refspec ([+]src:dst, read as git does,
// from the last colon) writes only under refs/remotes/<its remote>/.
func tracking(e entry) bool {
	at := strings.LastIndexByte(e.value, ':')
	if at < 0 {
		return false
	}
	dst := e.value[at+1:]
	return !strings.Contains(e.subsection, "*") && !strings.Contains(dst, "..") &&
		strings.HasPrefix(dst, "refs/remotes/"+e.subsection+"/")
}

// unsafe refuses a configuration that sets a variable outside allowedKeys,
// or to a value allowedValues does not allow.
func (c config) unsafe() error {
	for _, e := range c {
		at := slices.IndexFunc(allowedKeys, e.matches)
		if at < 0 {
			return unsafeConfig(e.key())
		}
		if valid, ok := allowedValues[allowedKeys[at]]; ok && !valid(e) {
			return unsafeConfig(e.key())
		}
	}
	return nil
}

// pushURLs are the addresses git pushes to for a remote the configuration
// declares: its pushurls, else its urls; none for an undeclared remote.
func (c config) pushURLs(remote string) []string {
	var urls, push []string
	for _, e := range c {
		if !e.sub || !strings.EqualFold(e.section, "remote") || e.subsection != remote {
			continue
		}
		switch strings.ToLower(e.name) {
		case "url":
			urls = append(urls, e.value)
		case "pushurl":
			push = append(push, e.value)
		}
	}
	if len(push) > 0 {
		return push
	}
	return urls
}

// config reads the repository's own configuration. A file that does not
// parse is refused: git would read it otherwise than Kleia.
func (r *repository) config() (config, error) {
	var out config
	for _, path := range []string{filepath.Join(r.commondir, "config"), filepath.Join(r.gitdir, "config.worktree")} {
		data, err := readSmall(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, unsafeConfig(filepath.Base(path))
		}
		entries, err := parseConfig(string(data))
		if err != nil {
			return nil, unsafeConfig(filepath.Base(path))
		}
		out = append(out, entries...)
	}
	return out, nil
}

func unsafeConfig(key string) error {
	return cli.Refuse(fmt.Sprintf("the repository's own configuration sets %s, which Kleia does not allow, or cannot be read: git does not run on it", key),
		errcode.GitUnsafeConfig, "key", key)
}

// parser reads git's configuration format: [section], [section "sub"],
// [section.sub], name = value, a bare name (true), comments after # or ;,
// quoted values, escapes and a backslash continuing a line.
type parser struct {
	src     string
	at      int
	current entry
	started bool
	out     []entry
}

var errSyntax = errors.New("git: the configuration does not parse")

func parseConfig(src string) ([]entry, error) {
	p := &parser{src: strings.TrimPrefix(src, "\ufeff")}
	for {
		p.skipSpace(true)
		if p.at >= len(p.src) {
			return p.out, nil
		}
		var err error
		switch c := p.src[p.at]; {
		case c == '#' || c == ';':
			p.skipLine()
		case c == '[':
			err = p.header()
		case isAlpha(c):
			err = p.variable()
		default:
			err = errSyntax
		}
		if err != nil {
			return nil, err
		}
	}
}

func (p *parser) skipSpace(newlines bool) {
	for p.at < len(p.src) {
		switch p.src[p.at] {
		case ' ', '\t', '\r':
		case '\n':
			if !newlines {
				return
			}
		default:
			return
		}
		p.at++
	}
}

func (p *parser) skipLine() {
	if i := strings.IndexByte(p.src[p.at:], '\n'); i >= 0 {
		p.at += i + 1
	} else {
		p.at = len(p.src)
	}
}

// header reads a section header; a variable may follow it on the line.
func (p *parser) header() error {
	p.at++ // [
	start := p.at
	for p.at < len(p.src) && (isAlnum(p.src[p.at]) || p.src[p.at] == '-' || p.src[p.at] == '.') {
		p.at++
	}
	name := p.src[start:p.at]
	if name == "" || p.at >= len(p.src) {
		return errSyntax
	}
	p.current = entry{section: name}
	if section, sub, legacy := strings.Cut(name, "."); legacy {
		p.current = entry{section: section, subsection: strings.ToLower(sub), sub: true}
	}
	if p.src[p.at] == ' ' || p.src[p.at] == '\t' {
		sub, err := p.subsection()
		if err != nil || p.current.sub {
			return errSyntax
		}
		p.current.subsection, p.current.sub = sub, true
	}
	if p.at >= len(p.src) || p.src[p.at] != ']' {
		return errSyntax
	}
	p.at++
	p.started = true
	return nil
}

// subsection reads ` "sub"` up to its closing quote.
func (p *parser) subsection() (string, error) {
	p.skipSpace(false)
	if p.at >= len(p.src) || p.src[p.at] != '"' {
		return "", errSyntax
	}
	p.at++
	var b strings.Builder
	for p.at < len(p.src) {
		c := p.src[p.at]
		p.at++
		switch c {
		case '"':
			return b.String(), nil
		case '\n':
			return "", errSyntax
		case '\\':
			if p.at >= len(p.src) || p.src[p.at] == '\n' {
				return "", errSyntax
			}
			c = p.src[p.at]
			p.at++
		}
		b.WriteByte(c)
	}
	return "", errSyntax
}

// variable reads name [= value] to the end of its line.
func (p *parser) variable() error {
	if !p.started {
		return errSyntax
	}
	start := p.at
	for p.at < len(p.src) && (isAlnum(p.src[p.at]) || p.src[p.at] == '-') {
		p.at++
	}
	e := p.current
	e.name = p.src[start:p.at]
	p.skipSpace(false)
	switch {
	case p.at >= len(p.src) || p.src[p.at] == '\n':
		e.value = "true"
	case p.src[p.at] == '#' || p.src[p.at] == ';':
		e.value = "true"
		p.skipLine()
	case p.src[p.at] == '=':
		p.at++
		v, err := p.value()
		if err != nil {
			return err
		}
		e.value = v
	default:
		return errSyntax
	}
	p.out = append(p.out, e)
	return nil
}

// value reads a value to the end of its line: quotes, escapes, a comment
// and a backslash that continues the line. Spaces around it are dropped,
// inner ones kept.
func (p *parser) value() (string, error) {
	var b strings.Builder
	quoted := false
	pending := "" // spaces kept only if something follows them
	for p.at < len(p.src) {
		c := p.src[p.at]
		p.at++
		switch {
		case c == '\n':
			if quoted {
				return "", errSyntax
			}
			return b.String(), nil
		case !quoted && (c == '#' || c == ';'):
			p.skipLine()
			return b.String(), nil
		case !quoted && (c == ' ' || c == '\t' || c == '\r'):
			if b.Len() > 0 {
				pending += string(c)
			}
			continue
		case c == '"':
			b.WriteString(pending)
			quoted = !quoted
		case c == '\\':
			r, err := p.escape()
			if err != nil {
				return "", err
			}
			b.WriteString(pending)
			b.WriteString(r)
		default:
			b.WriteString(pending)
			b.WriteByte(c)
		}
		pending = ""
	}
	if quoted {
		return "", errSyntax
	}
	return b.String(), nil
}

// escape reads what follows a backslash: a newline continues the line.
func (p *parser) escape() (string, error) {
	if p.at >= len(p.src) {
		return "", errSyntax
	}
	c := p.src[p.at]
	p.at++
	switch c {
	case '\n':
		return "", nil
	case '\r':
		if p.at < len(p.src) && p.src[p.at] == '\n' {
			p.at++
			return "", nil
		}
	case 'n':
		return "\n", nil
	case 't':
		return "\t", nil
	case 'b':
		return "\b", nil
	case '\\', '"':
		return string(c), nil
	}
	return "", errSyntax
}

func isAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func isAlnum(c byte) bool { return isAlpha(c) || c >= '0' && c <= '9' }
