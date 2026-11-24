package help

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Languages of the guide: English is the source, French a translation.
const (
	English = "en"
	French  = "fr"
)

// Errors of the guide. A tool wraps them with command.ErrInvalidArgs.
var (
	ErrPageNotFound    = errors.New("help: page not found")
	ErrSectionNotFound = errors.New("help: section not found")
)

// Guide is the user guide, loaded once: pages in table-of-contents order, in
// every language the guide is written in.
type Guide struct {
	slugs []string
	pages map[string]map[string]*Page // language → slug → page
}

// Page is a page of the guide in one language.
type Page struct {
	Slug  string
	Title string // its level-1 heading
	// Lang is the language the page is actually written in: English when
	// the requested language has no translation of it.
	Lang     string
	Content  string
	Sections []Section
}

// Section is a heading of a page (level 2 and below) and the text under it,
// up to the next heading of the same or a higher level.
type Section struct {
	ID    string // anchor, by the VitePress rule (ADR 0040)
	Title string
	Level int
	Text  string // the heading line included
	own   string // Text without its subsections: what a search looks at
}

// Load reads the guide from fsys: docs/user/toc.json, docs/user/<slug>.md
// and, when translated, docs/user/fr/<slug>.md. Every page of the table of
// contents must exist in English.
func Load(fsys fs.FS) (*Guide, error) {
	raw, err := fs.ReadFile(fsys, "docs/user/toc.json")
	if err != nil {
		return nil, fmt.Errorf("help: %w", err)
	}
	var toc struct {
		Pages []string `json:"pages"`
	}
	if err := json.Unmarshal(raw, &toc); err != nil {
		return nil, fmt.Errorf("help: toc.json: %w", err)
	}
	g := &Guide{slugs: toc.Pages, pages: map[string]map[string]*Page{English: {}, French: {}}}
	for _, slug := range toc.Pages {
		en, err := fs.ReadFile(fsys, path.Join("docs/user", slug+".md"))
		if err != nil {
			return nil, fmt.Errorf("help: toc.json lists %q: %w", slug, err)
		}
		g.pages[English][slug] = parse(slug, English, string(en))
		fr, err := fs.ReadFile(fsys, path.Join("docs/user/fr", slug+".md"))
		switch {
		case err == nil:
			g.pages[French][slug] = parse(slug, French, string(fr))
		case errors.Is(err, fs.ErrNotExist):
			g.pages[French][slug] = g.pages[English][slug] // falls back to English
		default:
			return nil, fmt.Errorf("help: %w", err)
		}
	}
	return g, nil
}

// Lang is a language the guide is written in for a requested one ("fr-CA" →
// "fr"); English for any other.
func Lang(requested string) string {
	base, _, _ := strings.Cut(strings.ToLower(requested), "-")
	if base == French {
		return French
	}
	return English
}

// Pages are the pages in table-of-contents order, in a language.
func (g *Guide) Pages(lang string) []*Page {
	byLang := g.pages[Lang(lang)]
	out := make([]*Page, 0, len(g.slugs))
	for _, slug := range g.slugs {
		out = append(out, byLang[slug])
	}
	return out
}

// Page is a page in a language, or ErrPageNotFound.
func (g *Guide) Page(slug, lang string) (*Page, error) {
	p, ok := g.pages[Lang(lang)][slug]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrPageNotFound, slug)
	}
	return p, nil
}

// Section is a section of a page, by its own anchor or, on a translated
// page, by the anchor of the English source at the same position (as the
// help panel does, when both have the same headings).
func (g *Guide) Section(p *Page, id string) (Section, error) {
	for _, s := range p.Sections {
		if s.ID == id {
			return s, nil
		}
	}
	if p.Lang != English {
		source := g.pages[English][p.Slug]
		if len(source.Sections) == len(p.Sections) {
			for i, s := range source.Sections {
				if s.ID == id {
					return p.Sections[i], nil
				}
			}
		}
	}
	return Section{}, fmt.Errorf("%w: %q in page %q", ErrSectionNotFound, id, p.Slug)
}

var (
	heading = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
	fence   = regexp.MustCompile("^\\s*(```|~~~)")
	link    = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	emph    = strings.NewReplacer("`", "", "*", "", "_", "")
)

// parse splits a page into its title and its sections. Anchors are counted
// over every heading, the title included, as the help panel does.
func parse(slug, lang, content string) *Page {
	p := &Page{Slug: slug, Title: slug, Lang: lang, Content: content}
	lines := strings.Split(content, "\n")
	type mark struct {
		line  int
		level int
		title string
		id    string
	}
	var marks []mark
	seen := map[string]bool{}
	fenced, titled := false, false
	for i, line := range lines {
		if fence.MatchString(line) {
			fenced = !fenced
			continue
		}
		m := heading.FindStringSubmatch(line)
		if fenced || m == nil {
			continue
		}
		plain := emph.Replace(link.ReplaceAllString(m[2], "$1"))
		id := unique(slugify(plain), seen)
		level := len(m[1])
		if level == 1 && !titled {
			p.Title, titled = m[2], true
			continue
		}
		marks = append(marks, mark{line: i, level: level, title: plain, id: id})
	}
	for i, m := range marks {
		end := len(lines)
		for _, next := range marks[i+1:] {
			if next.level <= m.level {
				end = next.line
				break
			}
		}
		own := end
		if i+1 < len(marks) {
			own = min(end, marks[i+1].line)
		}
		p.Sections = append(p.Sections, Section{
			ID: m.id, Title: m.title, Level: m.level,
			Text: block(lines[m.line:end]), own: block(lines[m.line:own]),
		})
	}
	return p
}

func block(lines []string) string {
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func unique(base string, seen map[string]bool) string {
	id := base
	for i := 1; seen[id]; i++ {
		id = base + "-" + strconv.Itoa(i)
	}
	seen[id] = true
	return id
}

const special = "~`!@#$%^&*()-_+=[]{}|\\;:\"'“”‘’<>,.?/"

// slugify is the VitePress anchor rule (@mdit-vue/shared), the same as
// frontend/src/shared/ui/markdown/slugify.ts.
func slugify(text string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFKD.String(text) {
		switch {
		case unicode.Is(unicode.Mn, r) && r >= 0x300 && r <= 0x36f, r < 0x20:
			continue
		case unicode.IsSpace(r) || strings.ContainsRune(special, r):
			if !dash {
				b.WriteByte('-')
				dash = true
			}
		default:
			b.WriteRune(r)
			dash = false
		}
	}
	s := strings.Trim(b.String(), "-")
	if s != "" && s[0] >= '0' && s[0] <= '9' {
		s = "_" + s
	}
	return strings.ToLower(s)
}
