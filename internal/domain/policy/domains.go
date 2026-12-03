package policy

import (
	"fmt"
	"net/netip"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/easycraft/kleia/internal/errcode"
)

// The domains kind (ADR 0079, F7-12): the hosts artifact.fetch reads from.
// A domain covers itself and every subdomain; an IP address only itself.
// A public suffix of the Public Suffix List (com, co.uk, github.io) is
// never one: a rule for it would cover every site under it.

// RegistrableDomain is the domain of host a page's request is approved
// for: its registrable domain (eTLD+1, the Public Suffix List's private
// suffixes included), so data.example.com is example.com and
// user.github.io stays user.github.io; an IP address is itself. host is
// lowercased; a host that is a public suffix, or none, is an error.
func RegistrableDomain(host string) (string, error) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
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

// checkDomain validates a domain of a rule: an IP address, or a name that
// is not a public suffix. A malformed one is invalid(KindDomains), a public
// suffix permissions.domain_public_suffix {domain}.
func checkDomain(domain string, invalid func(string) error) error {
	if _, err := netip.ParseAddr(domain); err == nil {
		return nil
	}
	if domain != strings.ToLower(domain) || !validName(domain) {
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
// case-insensitive; an IP address, as the host or the domain, only matches
// itself.
func inDomains(host string, domains []string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	hostIsAddress := isAddress(host)
	for _, domain := range domains {
		domain = strings.ToLower(domain)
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

// nameCharacter: a lowercase letter, a digit, a hyphen, an underscore, or
// any non-ASCII letter of an internationalised name.
func nameCharacter(character rune) bool {
	return character >= 'a' && character <= 'z' || character >= '0' && character <= '9' ||
		character == '-' || character == '_' || character >= 0x80
}
