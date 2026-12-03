package artifact

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// The resources a page loads by attribute, whatever its element: a script,
// an image, a frame, a media source, an embedded object.
var resourceAttributes = map[string]bool{
	"src":        true,
	"poster":     true,
	"background": true,
	"xlink:href": true,
}

// hrefResources are the elements whose href loads a resource (SVG images
// and uses); a link loads only for the relations of loadingRelations.
var hrefResources = map[string]bool{"image": true, "use": true, "feimage": true}

// loadingRelations are the link relations that load what href names.
var loadingRelations = map[string]bool{
	"stylesheet": true, "icon": true, "apple-touch-icon": true, "apple-touch-icon-precomposed": true,
	"mask-icon": true, "preload": true, "modulepreload": true, "prefetch": true, "prerender": true,
	"preconnect": true, "dns-prefetch": true, "manifest": true,
}

var (
	// cssComment is a CSS comment, dropped before the addresses are read.
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	// cssURL is a url() of CSS: quoted or not.
	cssURL = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)'"]*))\s*\)`)
	// cssImport is an @import of a quoted address (an @import url() is a
	// url()).
	cssImport = regexp.MustCompile(`(?i)@import\s+(?:"([^"]*)"|'([^']*)')`)
)

// ExternalReference is the first resource the page loads from the network:
// an address in http:, https: or protocol-relative (//host) form, in an
// attribute that loads a resource (src, srcset, poster, an object's data, a
// loading link's href, an SVG image's href) or in CSS (url(), @import, in a
// style element or attribute). Data, blob, relative and fragment addresses
// are not; nor are the links the user clicks (a href) and the forms' actions
// (ADR 0088). The page is parsed as HTML, not searched as text.
func ExternalReference(page string) (string, bool) {
	tokenizer := html.NewTokenizer(strings.NewReader(page))
	inStyle := false
	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			return "", false
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokenizer.Token()
			inStyle = token.Data == "style"
			if reference, found := elementReference(token); found {
				return reference, true
			}
		case html.TextToken:
			if inStyle {
				if reference, found := cssReference(string(tokenizer.Text())); found {
					return reference, true
				}
			}
		case html.EndTagToken, html.CommentToken, html.DoctypeToken:
			inStyle = false
		}
	}
}

// elementReference is the first external resource an element's attributes
// load.
func elementReference(token html.Token) (string, bool) {
	for _, attribute := range token.Attr {
		var addresses []string
		switch {
		case resourceAttributes[attribute.Key]:
			addresses = []string{attribute.Val}
		case attribute.Key == "srcset" || attribute.Key == "imagesrcset":
			addresses = srcsetAddresses(attribute.Val)
		case attribute.Key == "data" && token.Data == "object":
			addresses = []string{attribute.Val}
		case attribute.Key == "href" && (hrefResources[token.Data] || token.Data == "link" && loads(token)):
			addresses = []string{attribute.Val}
		case attribute.Key == "style":
			if reference, found := cssReference(attribute.Val); found {
				return reference, true
			}
		}
		for _, address := range addresses {
			if external(address) {
				return strings.TrimSpace(address), true
			}
		}
	}
	return "", false
}

// loads tells whether a link element loads its href: one of its relations
// does.
func loads(token html.Token) bool {
	for _, attribute := range token.Attr {
		if attribute.Key != "rel" {
			continue
		}
		for _, relation := range strings.Fields(strings.ToLower(attribute.Val)) {
			if loadingRelations[relation] {
				return true
			}
		}
	}
	return false
}

// srcsetAddresses are the addresses of a srcset: each candidate is an
// address up to a space, then its descriptors up to a comma. A data:
// address keeps its own commas.
func srcsetAddresses(srcset string) []string {
	var addresses []string
	rest := srcset
	for {
		rest = strings.TrimLeft(rest, " \t\n\r\f,")
		if rest == "" {
			return addresses
		}
		end := strings.IndexAny(rest, " \t\n\r\f")
		if end < 0 {
			end = len(rest)
		}
		address := rest[:end]
		rest = rest[end:]
		trimmed := strings.TrimRight(address, ",")
		addresses = append(addresses, trimmed)
		if trimmed != address {
			continue // the address ended the candidate
		}
		comma := strings.IndexByte(rest, ',')
		if comma < 0 {
			return addresses
		}
		rest = rest[comma+1:]
	}
}

// cssReference is the first external address of a piece of CSS.
func cssReference(css string) (string, bool) {
	css = cssComment.ReplaceAllString(css, " ")
	for _, pattern := range []*regexp.Regexp{cssURL, cssImport} {
		for _, match := range pattern.FindAllStringSubmatch(css, -1) {
			for _, address := range match[1:] {
				if external(address) {
					return strings.TrimSpace(address), true
				}
			}
		}
	}
	return "", false
}

// external tells whether an address reaches the network: http:, https: or
// protocol-relative, read as a browser reads it (spaces and controls
// around it and tabs and new lines inside it ignored, a backslash read as
// a slash, any case).
func external(address string) bool {
	cleaned := cleanAddress(address)
	return strings.HasPrefix(cleaned, "http:") || strings.HasPrefix(cleaned, "https:") || strings.HasPrefix(cleaned, "//")
}

// cleanAddress is an address as a browser reads it: spaces and controls
// around it and tabs and new lines inside it dropped, a backslash read as a
// slash, lowercase.
func cleanAddress(address string) string {
	cleaned := strings.TrimFunc(address, func(character rune) bool { return character <= ' ' })
	cleaned = strings.Map(func(character rune) rune {
		switch character {
		case '\t', '\n', '\r':
			return -1
		case '\\':
			return '/'
		default:
			return character
		}
	}, cleaned)
	return strings.ToLower(cleaned)
}
