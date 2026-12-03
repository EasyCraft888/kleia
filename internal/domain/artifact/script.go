package artifact

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

const (
	// ScriptElement names a script element among the scripts of a page.
	ScriptElement = "script"
	// ScriptAddress names a javascript: address among the scripts of a
	// page.
	ScriptAddress = "javascript:"
	// maxScripts bounds the kinds of script Scripts names.
	maxScripts = 8
)

// addressAttributes are the attributes whose javascript: address runs
// script when the page is used: a link, a frame or image source, a form's
// action, an SVG link.
var addressAttributes = map[string]bool{
	"href": true, "src": true, "action": true, "formaction": true, "xlink:href": true,
}

// Scripts names the script a page holds, in the order it appears, each
// kind once and at most maxScripts of them: ScriptElement for a script
// element, the attribute's name for an inline event handler ("onclick"),
// ScriptAddress for a javascript: address in a link, a source or a form's
// action, read as a browser reads it. A frame's srcdoc is a page too. The
// page is parsed as HTML, not searched as text (ADR 0088). None: the page
// has no script.
func Scripts(page string) []string {
	found := &scripts{}
	found.read(page)
	return found.names
}

// scripts gathers the names of the script of a page.
type scripts struct {
	names []string
}

func (found *scripts) add(name string) {
	if len(found.names) < maxScripts && !slices.Contains(found.names, name) {
		found.names = append(found.names, name)
	}
}

func (found *scripts) read(page string) {
	tokenizer := html.NewTokenizer(strings.NewReader(page))
	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			return
		case html.StartTagToken, html.SelfClosingTagToken:
			found.element(tokenizer.Token())
		case html.TextToken, html.EndTagToken, html.CommentToken, html.DoctypeToken:
		}
	}
}

// element names the script of one element: itself, its event handlers, its
// javascript: addresses, and the page of its srcdoc.
func (found *scripts) element(token html.Token) {
	if token.Data == ScriptElement {
		found.add(ScriptElement)
	}
	for _, attribute := range token.Attr {
		switch {
		case len(attribute.Key) > len("on") && strings.HasPrefix(attribute.Key, "on"):
			found.add(attribute.Key)
		case addressAttributes[attribute.Key] && strings.HasPrefix(cleanAddress(attribute.Val), ScriptAddress):
			found.add(ScriptAddress)
		case attribute.Key == "srcdoc":
			found.read(attribute.Val)
		}
	}
}
