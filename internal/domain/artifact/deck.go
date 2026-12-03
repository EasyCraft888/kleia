package artifact

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The check of a presentation before it is written (ADR 0088, "The Office
// kinds"): every shape of a slide fills a placeholder of its layout, where
// the layout puts it, and its text is neither shrunk nor longer than the
// placeholder holds. A slide inherits from its layout, which inherits from
// its master, placeholder by placeholder (ECMA-376 §19.3.1.36).

// DeckRule is a rule of the layouts a slide breaks.
type DeckRule string

const (
	// DeckFreeShape is a shape that fills no placeholder of the slide's layout
	// (a text box, a drawn shape, a picture or chart placed freely, a group,
	// a connector).
	DeckFreeShape DeckRule = "free_shape"
	// DeckMovedPlaceholder is a placeholder given a position or a size other
	// than its layout's.
	DeckMovedPlaceholder DeckRule = "moved_placeholder"
	// DeckTextShrunk is a placeholder whose text shrinks to fit (autofit), or
	// set smaller than the template's size.
	DeckTextShrunk DeckRule = "text_shrunk"
	// DeckTextOverflow is a placeholder whose text, or table, is longer than
	// the placeholder holds.
	DeckTextOverflow DeckRule = "text_overflow"
)

// DeckProblem is a slide that breaks a rule: its number, from 1, and the
// name of the shape (for DeckFreeShape) or placeholder.
type DeckProblem struct {
	Slide int
	Shape string
	Rule  DeckRule
}

// ErrDeckUnreadable tells that the file is not a presentation CheckDeck can
// read: not a zip archive, or a part it needs is missing or not XML.
var ErrDeckUnreadable = errors.New("the file is not a readable presentation")

// The overflow heuristic. It is deliberately conservative: a false refusal
// costs the model a split slide, a miss costs the user a broken one.
const (
	// emuPerHundredthPoint converts a size in hundredths of a point (sz,
	// spcPts) to EMU: a point is 12700 EMU.
	emuPerHundredthPoint = 127
	// defaultSize is the size, in hundredths of a point, of text no style
	// sizes: 18 pt.
	defaultSize = 1800
	// defaultSideInset and defaultEdgeInset are the insets of a text body
	// that sets none: 0.1 in left and right, 0.05 in top and bottom.
	defaultSideInset = 91440
	defaultEdgeInset = 45720
	// The widths of a character, in thousandths of its size: capitals and
	// digits, other Latin text, East Asian wide characters.
	wideLatinWidth  = 600
	latinWidth      = 500
	eastAsianWidth  = 1000
	thousandths     = 1000
	lineHeightRatio = 1.2
	// fillLimit is the part of a placeholder's height its text may take.
	fillLimit = 0.95
	// percentUnit is 100 % in the units of spcPct (thousandths of a percent).
	percentUnit = 100000
)

// CheckDeck reads the presentation data and returns the slides that break
// the rules of the layouts, in order. On a change, previous is the current
// file: a slide it already holds unchanged is not checked again, so that a
// slide the user laid out by hand does not block every later change. An
// unreadable previous file exempts nothing. The error is ErrDeckUnreadable.
func CheckDeck(data, previous []byte) ([]DeckProblem, error) {
	deck, err := openPackage(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDeckUnreadable, err)
	}
	slides, err := deck.slides()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDeckUnreadable, err)
	}
	unchanged := previousSignatures(previous)
	var problems []DeckProblem
	for index, current := range slides {
		if unchanged[current.signature()] {
			continue
		}
		for _, found := range current.problems() {
			found.Slide = index + 1
			problems = append(problems, found)
		}
	}
	return problems, nil
}

// previousSignatures are the signatures of the slides of a previous file.
func previousSignatures(previous []byte) map[string]bool {
	signatures := map[string]bool{}
	if len(previous) == 0 {
		return signatures
	}
	deck, err := openPackage(previous)
	if err != nil {
		return signatures
	}
	slides, err := deck.slides()
	if err != nil {
		return signatures
	}
	for _, current := range slides {
		signatures[current.signature()] = true
	}
	return signatures
}

// slide is a slide with the layout and master it inherits from.
type slide struct {
	tree, layout, master *element
}

// slides are the slides of the presentation, in their order.
func (deck *deckPackage) slides() ([]slide, error) {
	main, err := deck.relatedOfType("", "/officeDocument")
	if err != nil {
		return nil, err
	}
	presentation, err := deck.part(main)
	if err != nil {
		return nil, err
	}
	targets, err := deck.relationships(main)
	if err != nil {
		return nil, err
	}
	var slides []slide
	for _, item := range presentation.path("sldIdLst").elements() {
		target, ok := targets[item.relationship()]
		if !ok {
			return nil, fmt.Errorf("the slide %s has no part", item.relationship())
		}
		found, err := deck.slide(target.target)
		if err != nil {
			return nil, err
		}
		slides = append(slides, found)
	}
	return slides, nil
}

func (deck *deckPackage) slide(name string) (slide, error) {
	tree, err := deck.part(name)
	if err != nil {
		return slide{}, err
	}
	layoutName, err := deck.relatedOfType(name, "/slideLayout")
	if err != nil {
		return slide{}, err
	}
	layout, err := deck.part(layoutName)
	if err != nil {
		return slide{}, err
	}
	masterName, err := deck.relatedOfType(layoutName, "/slideMaster")
	if err != nil {
		return slide{}, err
	}
	master, err := deck.part(masterName)
	if err != nil {
		return slide{}, err
	}
	return slide{tree: tree, layout: layout, master: master}, nil
}

// signature tells a slide from another: its layout and every shape of it,
// whatever the way its XML was written.
func (current slide) signature() string {
	var builder strings.Builder
	name, _ := current.layout.path("cSld").attribute("name")
	builder.WriteString(name + "\n")
	if tree := current.tree.path("cSld", "spTree"); tree != nil {
		tree.canonical(&builder)
	}
	return builder.String()
}

// problems are the rules the slide breaks, shape by shape, the slide number
// left to the caller.
func (current slide) problems() []DeckProblem {
	var problems []DeckProblem
	for _, item := range current.tree.path("cSld", "spTree").elements() {
		switch item.name {
		case "nvGrpSpPr", "grpSpPr", "extLst":
			continue
		}
		name := shapeName(item)
		placeholder := placeholderOf(item)
		if !placeholderShape(item.name) || placeholder == nil {
			problems = append(problems, DeckProblem{Shape: name, Rule: DeckFreeShape})
			continue
		}
		layoutShape := findPlaceholder(current.layout, placeholder, true)
		if layoutShape == nil {
			problems = append(problems, DeckProblem{Shape: name, Rule: DeckFreeShape})
			continue
		}
		filled := filledPlaceholder{
			shape:  item,
			layout: layoutShape,
			master: findPlaceholder(current.master, placeholderOf(layoutShape), false),
			style:  textStyle(current.master, placeholderOf(layoutShape)),
		}
		if rule, broken := filled.check(); broken {
			problems = append(problems, DeckProblem{Shape: name, Rule: rule})
		}
	}
	return problems
}

// placeholderShape tells whether an element of a shape tree may fill a
// placeholder: a shape, a picture or a graphic frame (chart, table).
func placeholderShape(name string) bool {
	return name == "sp" || name == "pic" || name == "graphicFrame"
}

// nonVisual is the non-visual properties of a shape (nvSpPr, nvPicPr…).
func nonVisual(shape *element) *element {
	for _, child := range shape.children {
		if strings.HasPrefix(child.name, "nv") {
			return child
		}
	}
	return nil
}

// shapeName is the name a shape is shown by, or its element's when it has
// none.
func shapeName(shape *element) string {
	if name, ok := nonVisual(shape).child("cNvPr").attribute("name"); ok && name != "" {
		return name
	}
	return shape.name
}

// placeholderOf is a shape's p:ph, nil for a shape that is no placeholder.
func placeholderOf(shape *element) *element {
	return nonVisual(shape).path("nvPr", "ph")
}

// placeholderType is the type of a p:ph; obj when it sets none.
func placeholderType(placeholder *element) string {
	if kind, ok := placeholder.attribute("type"); ok {
		return kind
	}
	return "obj"
}

// placeholderIndex is the idx of a p:ph; 0 when it sets none.
func placeholderIndex(placeholder *element) string {
	if index, ok := placeholder.attribute("idx"); ok {
		return index
	}
	return "0"
}

// masterType is the type of the master's placeholder another type inherits
// from: the title for titles, the body for any content, the date, footer
// and slide number for themselves.
func masterType(kind string) string {
	switch kind {
	case "title", "ctrTitle":
		return "title"
	case "dt", "ftr", "sldNum", "hdr":
		return kind
	default:
		return "body"
	}
}

// findPlaceholder is the shape of a layout (byIndex: by idx, then by type)
// or master (by type) a placeholder inherits from.
func findPlaceholder(part, placeholder *element, byIndex bool) *element {
	if placeholder == nil {
		return nil
	}
	shapes := part.path("cSld", "spTree").elements()
	if byIndex {
		for _, shape := range shapes {
			if found := placeholderOf(shape); found != nil && placeholderIndex(found) == placeholderIndex(placeholder) {
				return shape
			}
		}
	}
	want := masterType(placeholderType(placeholder))
	for _, shape := range shapes {
		if found := placeholderOf(shape); found != nil && masterType(placeholderType(found)) == want &&
			(!byIndex || placeholderType(found) == placeholderType(placeholder)) {
			return shape
		}
	}
	return nil
}

// textStyle is the master's text style a placeholder's text inherits:
// titleStyle, bodyStyle or otherStyle.
func textStyle(master, placeholder *element) *element {
	styles := master.path("txStyles")
	switch masterType(placeholderType(placeholder)) {
	case "title":
		return styles.child("titleStyle")
	case "body":
		return styles.child("bodyStyle")
	default:
		return styles.child("otherStyle")
	}
}

// box is a position and size, in EMU.
type box struct {
	left, top, width, height int64
}

// boxOf is the xfrm of a shape: a:xfrm in its spPr, or p:xfrm for a
// graphic frame; false when it sets none.
func boxOf(shape *element) (box, bool) {
	transform := shape.path("spPr", "xfrm")
	if transform == nil {
		transform = shape.child("xfrm")
	}
	if transform == nil {
		return box{}, false
	}
	offset, extent := transform.child("off"), transform.child("ext")
	return box{
		left: integer(offset, "x"), top: integer(offset, "y"),
		width: integer(extent, "cx"), height: integer(extent, "cy"),
	}, true
}

// integer is an attribute read as an integer; 0 when absent or not one.
func integer(node *element, name string) int64 {
	value, _ := node.attribute(name)
	number, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0
	}
	return number
}

// filledPlaceholder is a placeholder of a slide with the layout and master
// shapes and the master text style it inherits from.
type filledPlaceholder struct {
	shape, layout, master, style *element
}

// inheritedBox is the position and size the placeholder inherits: its
// layout's, or its master's.
func (filled filledPlaceholder) inheritedBox() (box, bool) {
	if found, ok := boxOf(filled.layout); ok {
		return found, true
	}
	if filled.master == nil {
		return box{}, false
	}
	return boxOf(filled.master)
}

// check is the first rule the placeholder breaks, false for none.
func (filled filledPlaceholder) check() (DeckRule, bool) {
	inherited, known := filled.inheritedBox()
	own, set := boxOf(filled.shape)
	if set && (!known || !sameBox(filled.shape.name, own, inherited)) {
		return DeckMovedPlaceholder, true
	}
	if filled.shape.name == "graphicFrame" {
		if known && tableHeight(filled.shape) > int64(fillLimit*float64(inherited.height)) {
			return DeckTextOverflow, true
		}
		return "", false
	}
	body := filled.shape.child("txBody")
	if body == nil || !hasText(body) {
		return "", false
	}
	if filled.shrinks(body) {
		return DeckTextShrunk, true
	}
	if known && filled.overflows(body, inherited) {
		return DeckTextOverflow, true
	}
	return "", false
}

// sameBox tells whether a placeholder's own position and size are its
// layout's. A graphic frame may be shorter (python-pptx sizes a table by
// its rows), never moved, wider or taller.
func sameBox(name string, own, inherited box) bool {
	if name == "graphicFrame" {
		return own.left == inherited.left && own.top == inherited.top && own.width == inherited.width &&
			own.height <= inherited.height
	}
	return own == inherited
}

// tableHeight is the sum of a table's row heights; 0 for a chart.
func tableHeight(frame *element) int64 {
	var height int64
	for _, row := range frame.path("graphic", "graphicData", "tbl").elements() {
		if row.name == "tr" {
			height += integer(row, "h")
		}
	}
	return height
}

// hasText tells whether a text body holds any text.
func hasText(body *element) bool {
	for _, paragraph := range body.children {
		if paragraph.name != "p" {
			continue
		}
		for _, item := range paragraph.children {
			if (item.name == "r" || item.name == "fld") && item.child("t").text != "" {
				return true
			}
		}
	}
	return false
}

// bodyProperties are the bodyPr of the placeholder, its layout's and its
// master's, the nearest first.
func (filled filledPlaceholder) bodyProperties(body *element) []*element {
	return []*element{body.child("bodyPr"), filled.layout.path("txBody", "bodyPr"), filled.master.path("txBody", "bodyPr")}
}

// shrinks tells whether the text shrinks: an autofit that shrinks or
// resizes (the nearest of normAutofit, spAutoFit, noAutofit wins), or a
// size below the one the template gives its level.
func (filled filledPlaceholder) shrinks(body *element) bool {
	for _, properties := range filled.bodyProperties(body) {
		if properties.child("noAutofit") != nil {
			break
		}
		if properties.child("normAutofit") != nil || properties.child("spAutoFit") != nil {
			return true
		}
	}
	for _, paragraph := range body.children {
		if paragraph.name != "p" {
			continue
		}
		level := paragraphLevel(paragraph)
		inherited := sizeOf(filled.levels(nil, level))
		if sizeOf(filled.levels(body, level, paragraph.child("pPr"))) < inherited {
			return true
		}
		for _, item := range paragraph.children {
			if size, ok := item.child("rPr").attribute("sz"); ok && atoi(size) < inherited {
				return true
			}
		}
	}
	return false
}

// paragraphLevel is the level of a paragraph, from 0.
func paragraphLevel(paragraph *element) int {
	value, _ := paragraph.child("pPr").attribute("lvl")
	return atoi(value)
}

// atoi reads a number; 0 when it is none.
func atoi(value string) int {
	number, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return number
}

// levels are the paragraph properties a paragraph of the level inherits,
// the nearest first: its own (first), the slide's list style (body), the
// layout's, the master placeholder's, the master's text style.
func (filled filledPlaceholder) levels(body *element, level int, first ...*element) []*element {
	name := "lvl" + strconv.Itoa(level+1) + "pPr"
	chain := append([]*element{}, first...)
	chain = append(chain,
		body.path("lstStyle", name),
		filled.layout.path("txBody", "lstStyle", name),
		filled.master.path("txBody", "lstStyle", name),
		filled.style.child(name),
	)
	return chain
}

// sizeOf is the first size of the chain, in hundredths of a point.
func sizeOf(chain []*element) int {
	for _, properties := range chain {
		if size, ok := properties.child("defRPr").attribute("sz"); ok {
			return atoi(size)
		}
	}
	return defaultSize
}

// firstAttribute is the first value of the attribute in the chain.
func firstAttribute(chain []*element, name string) (string, bool) {
	for _, properties := range chain {
		if value, ok := properties.attribute(name); ok {
			return value, true
		}
	}
	return "", false
}

// firstChild is the first child of the name in the chain.
func firstChild(chain []*element, name string) *element {
	for _, properties := range chain {
		if found := properties.child(name); found != nil {
			return found
		}
	}
	return nil
}

// inset is the bodyPr inset of the name in the chain, or its default.
func inset(chain []*element, name string, fallback int64) int64 {
	if value, ok := firstAttribute(chain, name); ok {
		return int64(atoi(value))
	}
	return fallback
}

// overflows tells whether the text is taller than the fill limit of the
// placeholder's height, wrapped greedily word by word at the estimated
// width of its characters.
func (filled filledPlaceholder) overflows(body *element, area box) bool {
	insets := filled.bodyProperties(body)
	width := area.width - inset(insets, "lIns", defaultSideInset) - inset(insets, "rIns", defaultSideInset)
	height := area.height - inset(insets, "tIns", defaultEdgeInset) - inset(insets, "bIns", defaultEdgeInset)
	var used float64
	for _, paragraph := range body.children {
		if paragraph.name == "p" {
			used += filled.paragraphHeight(body, paragraph, width)
		}
	}
	return used > fillLimit*float64(height)
}

// paragraphHeight is the height a paragraph takes, in EMU: its lines and
// the space before and after it.
func (filled filledPlaceholder) paragraphHeight(body, paragraph *element, width int64) float64 {
	chain := filled.levels(body, paragraphLevel(paragraph), paragraph.child("pPr"))
	base := sizeOf(chain)
	glyphs, largest := paragraphGlyphs(paragraph, base)
	margin, _ := firstAttribute(chain, "marL")
	lines := wrappedLines(glyphs, float64(width-int64(atoi(margin))))
	size := float64(largest * emuPerHundredthPoint)
	return float64(lines)*spacing(firstChild(chain, "lnSpc"), size, lineHeightRatio*size) +
		spacing(firstChild(chain, "spcBef"), size, 0) + spacing(firstChild(chain, "spcAft"), size, 0)
}

// spacing is a line or paragraph spacing in EMU: in points (spcPts), or a
// percentage (spcPct) of a line of the size; fallback when unset.
func spacing(node *element, size, fallback float64) float64 {
	if node == nil {
		return fallback
	}
	if points := node.child("spcPts"); points != nil {
		return float64(integer(points, "val") * emuPerHundredthPoint)
	}
	if percent := node.child("spcPct"); percent != nil {
		return float64(integer(percent, "val")) / percentUnit * lineHeightRatio * size
	}
	return fallback
}

// glyph is a character of a paragraph and its estimated width in EMU; a
// line break has a negative width.
type glyph struct {
	character rune
	width     float64
}

// paragraphGlyphs are the characters of a paragraph's runs, fields and
// breaks, with the largest size among them (base when it has no text).
func paragraphGlyphs(paragraph *element, base int) ([]glyph, int) {
	var glyphs []glyph
	largest := base
	for _, item := range paragraph.children {
		switch item.name {
		case "br":
			glyphs = append(glyphs, glyph{character: '\n', width: -1})
		case "r", "fld":
			size := base
			if value, ok := item.child("rPr").attribute("sz"); ok {
				size = atoi(value)
			}
			largest = max(largest, size)
			for _, character := range item.child("t").text {
				glyphs = append(glyphs, glyph{character: character, width: characterWidth(character, size)})
			}
		}
	}
	return glyphs, largest
}

// characterWidth is the estimated width of a character of the size, in
// EMU.
func characterWidth(character rune, size int) float64 {
	share := latinWidth
	switch {
	case eastAsianWide(character):
		share = eastAsianWidth
	case character >= 'A' && character <= 'Z', character >= '0' && character <= '9':
		share = wideLatinWidth
	}
	return float64(size*emuPerHundredthPoint) * float64(share) / thousandths
}

// eastAsianWide tells whether a character takes a full em: Hangul, CJK,
// kana, full-width forms, emoji.
func eastAsianWide(character rune) bool {
	ranges := [][2]rune{
		{0x1100, 0x115F}, {0x2E80, 0xA4CF}, {0xAC00, 0xD7A3}, {0xF900, 0xFAFF}, {0xFE30, 0xFE4F},
		{0xFF00, 0xFF60}, {0xFFE0, 0xFFE6}, {0x1F300, 0x1FAFF}, {0x20000, 0x3FFFD},
	}
	for _, bounds := range ranges {
		if character >= bounds[0] && character <= bounds[1] {
			return true
		}
	}
	return false
}

// wrappedLines is the number of lines glyphs take, wrapped greedily at
// spaces within width; a word wider than a line is broken where it must.
func wrappedLines(glyphs []glyph, width float64) int {
	if width <= 0 {
		width = 1
	}
	lines, line, word, space := 1, 0.0, 0.0, 0.0
	place := func() {
		switch {
		case word == 0:
		case line > 0 && line+space+word <= width:
			line += space + word
		default:
			if line > 0 {
				lines++
			}
			for word > width {
				lines++
				word -= width
			}
			line = word
		}
		word, space = 0, 0
	}
	for _, item := range glyphs {
		switch {
		case item.width < 0:
			place()
			lines++
			line = 0
		case item.character == ' ' || item.character == '\t':
			if word > 0 {
				place()
			}
			space += item.width
		default:
			word += item.width
		}
	}
	place()
	return lines
}
