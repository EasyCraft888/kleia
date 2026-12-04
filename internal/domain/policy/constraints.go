package policy

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Kinds of constraint, the kind param of settings.invalid_constraint
// (ADR 0079). KindLevel is constraints on a forbidden rule, KindEmpty
// constraints that bound nothing.
const (
	KindFolders    = "folders"
	KindAccounts   = "accounts"
	KindRecipients = "recipients"
	KindDomains    = "domains"
	KindOutside    = "outside"
	KindLevel      = "level"
	KindEmpty      = "empty"
)

// checkConstraints validates the constraints of a rule (ADR 0079): none on
// a forbidden rule, Outside confirm (or unset, its default) or forbidden, at
// least one entry, absolute folders, ids, addresses or "@domain", lowercase
// domains or IP addresses. A refusal is settings.invalid_constraint
// {pattern, kind}; a domain that is a public suffix is
// permissions.domain_public_suffix {domain}.
func checkConstraints(r ports.PermissionRule) error {
	c := r.Constraints
	if c == nil {
		return nil
	}
	invalid := func(kind string) error {
		return fmt.Errorf("policy: %w", errcode.New(errcode.SettingsInvalidConstraint, "pattern", r.Pattern, "kind", kind))
	}
	switch {
	case r.Level == ports.LevelForbidden:
		return invalid(KindLevel)
	case c.Outside != "" && c.Outside != ports.LevelConfirm && c.Outside != ports.LevelForbidden:
		return invalid(KindOutside)
	case c.Empty():
		return invalid(KindEmpty)
	}
	for _, f := range c.Folders {
		if strings.TrimSpace(f) != f || !filepath.IsAbs(f) {
			return invalid(KindFolders)
		}
	}
	for _, a := range c.Accounts {
		if a == "" || strings.ContainsAny(a, " \t\r\n") {
			return invalid(KindAccounts)
		}
	}
	for _, rc := range c.Recipients {
		if !validRecipient(rc) {
			return invalid(KindRecipients)
		}
	}
	for _, domain := range c.Domains {
		if err := checkDomain(domain, invalid); err != nil {
			return err
		}
	}
	return nil
}

// validRecipient: an address (local@domain) or "@domain", one "@", no space.
func validRecipient(r string) bool {
	if strings.Count(r, "@") != 1 || strings.ContainsAny(r, " \t\r\n,;<>") {
		return false
	}
	_, domain, _ := strings.Cut(r, "@") // "@domain" has no local part
	return domain != "" && !strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".")
}

// outsideLevel is the level of a call outside c: forbidden when c says so,
// confirm otherwise.
func outsideLevel(c *ports.Constraints) ports.PermissionLevel {
	if c != nil && c.Outside == ports.LevelForbidden {
		return ports.LevelForbidden
	}
	return ports.LevelConfirm
}

// Covers reports whether a grant bounded by c covers a call to targets
// (ADR 0079): always without constraints; with constraints, only a call
// whose targets are known and inside them.
func Covers(c *ports.Constraints, targets *ports.Targets) bool {
	if c == nil {
		return true
	}
	return targets != nil && allows(c, *targets)
}

// allows reports whether every target of a constrained kind is inside c. A
// kind c does not bound, or that the call does not declare (nil), does not
// apply.
func allows(c *ports.Constraints, t ports.Targets) bool {
	if c == nil {
		return true
	}
	if len(c.Folders) > 0 && t.Folders != nil && !all(t.Folders, func(p string) bool { return inFolders(p, c.Folders) }) {
		return false
	}
	if len(c.Accounts) > 0 && t.Accounts != nil && !all(t.Accounts, func(a string) bool { return slices.Contains(c.Accounts, a) }) {
		return false
	}
	if len(c.Recipients) > 0 && t.Recipients != nil && !all(t.Recipients, func(r string) bool { return toRecipients(r, c.Recipients) }) {
		return false
	}
	if len(c.Domains) > 0 && t.Domains != nil && !all(t.Domains, func(host string) bool { return inDomains(host, c.Domains) }) {
		return false
	}
	return true
}

func all(items []string, ok func(string) bool) bool {
	for _, it := range items {
		if !ok(it) {
			return false
		}
	}
	return true
}

// inFolders reports whether path is one of roots or lies inside one, path
// element by path element: /a/bc is not inside /a/b. A relative path is
// never inside. Case is ignored where the file system ignores it, as
// fsguard does.
func inFolders(path string, roots []string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	path = foldPath(filepath.Clean(path))
	for _, root := range roots {
		root = foldPath(filepath.Clean(root))
		if path == root {
			return true
		}
		prefix := root
		if !strings.HasSuffix(prefix, string(filepath.Separator)) {
			prefix += string(filepath.Separator)
		}
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func foldPath(p string) string {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

// toRecipients reports whether the address matches one of the recipients:
// the same address, or "@domain" for its exact domain (not a subdomain),
// case-insensitive.
func toRecipients(address string, recipients []string) bool {
	address = strings.ToLower(strings.TrimSpace(address))
	at := strings.LastIndex(address, "@")
	if at < 0 {
		return false
	}
	domain := address[at:]
	for _, r := range recipients {
		r = strings.ToLower(r)
		if r == address || (strings.HasPrefix(r, "@") && r == domain) {
			return true
		}
	}
	return false
}

// NormalizeConstraints returns a copy of rules whose constraints are in the
// form they are saved in (ADR 0079): a folder "~" or "~/…" expanded against
// home and cleaned, entries trimmed, domains lowercased and in punycode, an unset Outside
// made confirm. Rules
// without constraints are unchanged; nothing is validated (New does).
func NormalizeConstraints(rules []ports.PermissionRule, home string) []ports.PermissionRule {
	out := ports.ClonePermissions(rules)
	for i := range out {
		c := out[i].Constraints
		if c == nil {
			continue
		}
		for j, f := range c.Folders {
			c.Folders[j] = expandFolder(strings.TrimSpace(f), home)
		}
		for j, a := range c.Accounts {
			c.Accounts[j] = strings.TrimSpace(a)
		}
		for j, r := range c.Recipients {
			c.Recipients[j] = strings.TrimSpace(r)
		}
		for j, domain := range c.Domains {
			c.Domains[j] = strings.ToLower(strings.TrimSpace(domain))
			if ascii, err := ASCIIHost(domain); err == nil {
				c.Domains[j] = ascii // New refuses one the conversion refuses
			}
		}
		if c.Outside == "" {
			c.Outside = ports.LevelConfirm
		}
	}
	return out
}

func expandFolder(f, home string) string {
	if home != "" && (f == "~" || strings.HasPrefix(f, "~/") || strings.HasPrefix(f, `~\`)) {
		f = filepath.Join(home, f[1:])
	}
	if f == "" || !filepath.IsAbs(f) {
		return f
	}
	return filepath.Clean(f)
}
