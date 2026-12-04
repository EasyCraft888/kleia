package help

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/command"
)

// Default and maximum number of hits of help.search.
const (
	defaultLimit = 5
	maxLimit     = 20
)

const langProperty = `"lang": {"type": "string", "enum": ["en", "fr"], "description": "Language of the guide: the user's language. Default: the interface language."}`

const listSchema = `{
  "type": "object",
  "properties": {` + langProperty + `},
  "additionalProperties": false
}`

const readSchema = `{
  "type": "object",
  "required": ["page"],
  "properties": {
    "page": {"type": "string", "minLength": 1, "description": "Slug of the page, as help.list or help.search returns it."},
    "section": {"type": "string", "minLength": 1, "description": "Anchor of one section of the page, to read only that section."},
    ` + langProperty + `
  },
  "additionalProperties": false
}`

const searchSchema = `{
  "type": "object",
  "required": ["query"],
  "properties": {
    "query": {"type": "string", "minLength": 1, "description": "Words to look for, whatever their case and accents."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 20, "default": 5, "description": "Maximum number of sections (default 5)."},
    ` + langProperty + `
  },
  "additionalProperties": false
}`

var readOnly = command.Effects{Impact: command.ReadOnly, Output: command.Trusted}

// spec is a tool's specification; object is the argument its calls read
// as their object in the thread, "" for none (F1-8).
func spec(name, description, schema, object string) command.Spec {
	return command.Spec{
		Name: name, Description: description, InputSchema: json.RawMessage(schema),
		Activity: &command.Activity{Object: object},
	}
}

// tools is what the tools share: the guide and the interface language.
type tools struct {
	guide    *Guide
	language func() string
}

// lang is the language asked by the model, else the interface's.
func (t *tools) lang(asked string) string {
	if asked == "" && t.language != nil {
		asked = t.language()
	}
	return Lang(asked)
}

// List is the help.list tool.
type List struct{ *tools }

// Spec implements command.Handler.
func (l *List) Spec() command.Spec {
	return spec(ListName, "List the pages of Kleia's user guide, in order, with the anchors of their sections. "+
		"One line per page: slug, title, then its sections as anchor (title).", listSchema, "")
}

// Effects implements command.Handler.
func (l *List) Effects() command.Effects { return readOnly }

// Run implements command.Handler.
func (l *List) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Lang string `json:"lang"`
	}
	if err := decode(ctx, ListName, args, &in); err != nil {
		return command.Output{}, err
	}
	lang := l.lang(in.Lang)
	res := ListResult{Lang: lang}
	lines := make([]string, 0, len(l.guide.slugs))
	for _, p := range l.guide.Pages(lang) {
		sum := PageSummary{Slug: p.Slug, Title: p.Title, Sections: make([]SectionSummary, 0, len(p.Sections))}
		parts := make([]string, 0, len(p.Sections))
		for _, s := range p.Sections {
			sum.Sections = append(sum.Sections, SectionSummary{ID: s.ID, Title: s.Title})
			parts = append(parts, s.ID+" ("+s.Title+")")
		}
		res.Pages = append(res.Pages, sum)
		lines = append(lines, p.Slug+" "+p.Title+": "+strings.Join(parts, ", "))
	}
	return output(res, strings.Join(lines, "\n"))
}

// Read is the help.read tool.
type Read struct{ *tools }

// Spec implements command.Handler.
func (r *Read) Spec() command.Spec {
	return spec(ReadName, "Read a page of Kleia's user guide, or one of its sections, in Markdown. "+
		"Pages: "+strings.Join(r.guide.slugs, ", ")+".", readSchema, "page")
}

// Effects implements command.Handler.
func (r *Read) Effects() command.Effects { return readOnly }

// Run implements command.Handler.
func (r *Read) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Page    string `json:"page"`
		Section string `json:"section"`
		Lang    string `json:"lang"`
	}
	if err := decode(ctx, ReadName, args, &in); err != nil {
		return command.Output{}, err
	}
	p, err := r.guide.Page(in.Page, r.lang(in.Lang))
	if err != nil {
		return command.Output{}, failure(ReadName, err)
	}
	res := ReadResult{Page: p.Slug, Title: p.Title, Lang: p.Lang}
	body := p.Content
	if in.Section != "" {
		s, err := r.guide.Section(p, in.Section)
		if err != nil {
			return command.Output{}, failure(ReadName, err)
		}
		res.Section, res.Title, body = s.ID, s.Title, s.Text
	}
	ref := p.Slug
	if res.Section != "" {
		ref += "#" + res.Section
	}
	return output(res, fmt.Sprintf("User guide, %s (%s):\n\n%s", ref, p.Lang, body))
}

// Search is the help.search tool.
type Search struct{ *tools }

// Spec implements command.Handler.
func (s *Search) Spec() command.Spec {
	return spec(SearchName, "Search Kleia's user guide for words, whatever their case and accents. "+
		"One line per section: page#section, title and an extract. Then read the section with help.read.", searchSchema, "query")
}

// Effects implements command.Handler.
func (s *Search) Effects() command.Effects { return readOnly }

// Run implements command.Handler.
func (s *Search) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	in := struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
		Lang  string `json:"lang"`
	}{Limit: defaultLimit}
	if err := decode(ctx, SearchName, args, &in); err != nil {
		return command.Output{}, err
	}
	if in.Limit < 1 || in.Limit > maxLimit {
		in.Limit = defaultLimit
	}
	lang := s.lang(in.Lang)
	hits := s.guide.Search(in.Query, lang, in.Limit)
	res := SearchResult{Lang: lang, Hits: hits}
	if res.Hits == nil {
		res.Hits = []Hit{}
	}
	lines := make([]string, 0, len(hits))
	for _, h := range hits {
		ref := h.Page
		if h.Section != "" {
			ref += "#" + h.Section
		}
		lines = append(lines, ref+" "+h.Title+": "+h.Snippet)
	}
	text := strings.Join(lines, "\n")
	if len(lines) == 0 {
		text = fmt.Sprintf("No section of the user guide matches %q; call help.list to see every page.", in.Query)
	}
	return output(res, text)
}

// decode reads the arguments of a call.
func decode(ctx context.Context, name string, args json.RawMessage, in any) error {
	if err := json.Unmarshal(args, in); err != nil {
		return fmt.Errorf("%s: %w", name, command.ErrInvalidArgs)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// failure is the error of a call naming an unknown page or section: an
// invalid argument, which tells how to find the right one.
func failure(name string, err error) error {
	return fmt.Errorf("%s: %w: %w; call help.list to see the pages and their sections", name, err, command.ErrInvalidArgs)
}

func output(data any, text string) (command.Output, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return command.Output{}, fmt.Errorf("help: %w", err)
	}
	return command.Output{Text: text, Data: raw}, nil
}
