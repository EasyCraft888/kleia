package policy

import (
	"fmt"
	"net/netip"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

	"github.com/easycraft/kleia/internal/errcode"
)

// The domains kind (ADR 0079, F7-12): the hosts artifact.fetch reads from.
// A domain covers itself and every subdomain; an IP address only itself.
// A public suffix of the Public Suffix List (com, co.uk, github.io) is
// never one: a rule for it would cover every site under it. Hosts and
// domains are compared in ASCII, internationalised labels in punycode
// (ASCIIHost), so a lookalike never passes for the name it imitates.

// ASCIIHost is host as the rules and the prompt name it: trimmed, without
// a final dot, lowercase, its internationalised labels in punycode by the
// IDNA lookup profile (idna.Lookup: a fullwidth letter is folded, a
// disallowed character refused), an IP address as written. A plain ASCII
// name with no punycode label is only lowercased: the profile's STD3 rules
// would refuse the underscores some hosts have. A host the conversion
// refuses is an error.
func ASCIIHost(host string) (string, error) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if isAddress(host) || isASCII(host) && !strings.Contains(host, "xn--") {
		return host, nil
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return "", fmt.Errorf("policy: %q is not a host name: %w", host, err)
	}
	return ascii, nil
}

// isASCII reports whether name holds ASCII characters only.
func isASCII(name string) bool {
	return !strings.ContainsFunc(name, func(character rune) bool { return character >= 0x80 })
}

// RegistrableDomain is the domain of host a page's request is approved
// for: its registrable domain (eTLD+1, the Public Suffix List's private
// suffixes included), so data.example.com is example.com and
// user.github.io stays user.github.io; an IP address is itself. host is
// in ASCII first (ASCIIHost), so evil.公司.cn is evil.xn--55qx5d.cn; a
// host that is a public suffix, that the conversion refuses, or none, is
// an error.
func RegistrableDomain(host string) (string, error) {
	host, err := ASCIIHost(host)
	if err != nil {
		return "", err
	}
	if address, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return address.String(), nil
	}
	if !validName(host) {
		return "", fmt.Errorf("policy: %q is not a domain", host)
	}
	domain, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return "", fmt.Errorf("policy: %w", errcode.New(errcode.PermissionsDomainPublicSuffix, "domain", host))
	}
	return domain, nil
}

// checkDomain validates a domain of a rule: an IP address, or an ASCII
// name, punycode for an internationalised one (NormalizeConstraints), that
// is not a public suffix. A malformed one is invalid(KindDomains), a public
// suffix permissions.domain_public_suffix {domain}.
func checkDomain(domain string, invalid func(string) error) error {
	if _, err := netip.ParseAddr(domain); err == nil {
		return nil
	}
	if ascii, err := ASCIIHost(domain); err != nil || ascii != domain || !validName(domain) {
		return invalid(KindDomains)
	}
	if suffix, _ := publicsuffix.PublicSuffix(domain); suffix == domain {
		return fmt.Errorf("policy: %w", errcode.New(errcode.PermissionsDomainPublicSuffix, "domain", domain))
	}
	return nil
}

// validName: dot-separated labels of letters, digits and hyphens (or
// underscores, as some hosts have), none empty.
func validName(name string) bool {
	if name == "" || len(name) > 253 {
		return false
	}
	for label := range strings.SplitSeq(name, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		if strings.ContainsFunc(label, func(character rune) bool { return !nameCharacter(character) }) {
			return false
		}
	}
	return true
}

// inDomains reports whether host is one of domains or a subdomain of one,
// both in ASCII (ASCIIHost); an IP address, as the host or the domain, only
// matches itself. A host or a domain the conversion refuses matches
// nothing.
func inDomains(host string, domains []string) bool {
	host, err := ASCIIHost(host)
	if err != nil {
		return false
	}
	hostIsAddress := isAddress(host)
	for _, entry := range domains {
		domain, err := ASCIIHost(entry)
		if err != nil {
			continue
		}
		if host == domain || !hostIsAddress && !isAddress(domain) && strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

// isAddress reports whether name is an IP address, brackets or not.
func isAddress(name string) bool {
	_, err := netip.ParseAddr(strings.Trim(name, "[]"))
	return err == nil
}

// nameCharacter: a lowercase ASCII letter, a digit, a hyphen or an
// underscore; an internationalised name is in punycode by then.
func nameCharacter(character rune) bool {
	return character >= 'a' && character <= 'z' || character >= '0' && character <= '9' ||
		character == '-' || character == '_'
}
