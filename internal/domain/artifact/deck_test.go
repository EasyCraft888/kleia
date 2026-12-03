package artifact_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/artifact"
)

// A small presentation package in python-pptx's default template's image:
// a master with a title and a body placeholder that shrink their text
// (normAutofit), a "Title and Content" layout whose content placeholder
// takes the master body's place, and a "Two Content" layout whose halves
// are placed and sized by the layout.

const (
	namespaces = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" ` +
		`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" ` +
		`xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	relationshipsHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	relationshipType = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	treeHead         = `<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>`
	lorem            = "Revenue grew in every region this quarter, driven by the new offer and two large clients"
)

const master = `<p:sldMaster ` + namespaces + `><p:cSld><p:spTree>` + treeHead +
	`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Title Placeholder 1"/><p:cNvSpPr/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>` +
	`<p:spPr><a:xfrm><a:off x="457200" y="274638"/><a:ext cx="8229600" cy="1143000"/></a:xfrm></p:spPr>` +
	`<p:txBody><a:bodyPr lIns="91440" tIns="45720" rIns="91440" bIns="45720" anchor="ctr"><a:normAutofit/></a:bodyPr><a:lstStyle/><a:p/></p:txBody></p:sp>` +
	`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Text Placeholder 2"/><p:cNvSpPr/><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr>` +
	`<p:spPr><a:xfrm><a:off x="457200" y="1600200"/><a:ext cx="8229600" cy="4525963"/></a:xfrm></p:spPr>` +
	`<p:txBody><a:bodyPr><a:normAutofit/></a:bodyPr><a:lstStyle/><a:p/></p:txBody></p:sp>` +
	`<p:sp><p:nvSpPr><p:cNvPr id="4" name="Date Placeholder 3"/><p:cNvSpPr/><p:nvPr><p:ph type="dt" sz="half" idx="2"/></p:nvPr></p:nvSpPr>` +
	`<p:spPr><a:xfrm><a:off x="457200" y="6356350"/><a:ext cx="2133600" cy="365125"/></a:xfrm></p:spPr>` +
	`<p:txBody><a:bodyPr/><a:lstStyle><a:lvl1pPr><a:defRPr sz="1200"/></a:lvl1pPr></a:lstStyle><a:p/></p:txBody></p:sp>` +
	`</p:spTree></p:cSld><p:txStyles>` +
	`<p:titleStyle><a:lvl1pPr><a:spcBef><a:spcPct val="0"/></a:spcBef><a:defRPr sz="4400"/></a:lvl1pPr></p:titleStyle>` +
	`<p:bodyStyle>` +
	`<a:lvl1pPr marL="342900" indent="-342900"><a:spcBef><a:spcPct val="20000"/></a:spcBef><a:defRPr sz="3200"/></a:lvl1pPr>` +
	`<a:lvl2pPr marL="742950" indent="-285750"><a:spcBef><a:spcPct val="20000"/></a:spcBef><a:defRPr sz="2800"/></a:lvl2pPr>` +
	`</p:bodyStyle><p:otherStyle/></p:txStyles></p:sldMaster>`

const titleAndContent = `<p:sldLayout ` + namespaces + ` type="obj"><p:cSld name="Title and Content"><p:spTree>` + treeHead +
	`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Title 1"/><p:cNvSpPr/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:spPr/>` +
	`<p:txBody><a:bodyPr/><a:lstStyle/><a:p/></p:txBody></p:sp>` +
	`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Content Placeholder 2"/><p:cNvSpPr/><p:nvPr><p:ph idx="1"/></p:nvPr></p:nvSpPr><p:spPr/>` +
	`<p:txBody><a:bodyPr/><a:lstStyle/><a:p/></p:txBody></p:sp>` +
	`<p:sp><p:nvSpPr><p:cNvPr id="4" name="Date Placeholder 3"/><p:cNvSpPr/><p:nvPr><p:ph type="dt" sz="half" idx="10"/></p:nvPr></p:nvSpPr><p:spPr/>` +
	`<p:txBody><a:bodyPr/><a:lstStyle/><a:p/></p:txBody></p:sp>` +
	`</p:spTree></p:cSld></p:sldLayout>`

const twoContent = `<p:sldLayout ` + namespaces + ` type="twoObj"><p:cSld name="Two Content"><p:spTree>` + treeHead +
	`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Title 1"/><p:cNvSpPr/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:spPr/>` +
	`<p:txBody><a:bodyPr/><a:lstStyle/><a:p/></p:txBody></p:sp>` +
	`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Content Placeholder 2"/><p:cNvSpPr/><p:nvPr><p:ph sz="half" idx="1"/></p:nvPr></p:nvSpPr>` +
	`<p:spPr><a:xfrm><a:off x="457200" y="1600200"/><a:ext cx="4038600" cy="4525963"/></a:xfrm></p:spPr>` +
	`<p:txBody><a:bodyPr/><a:lstStyle><a:lvl1pPr><a:defRPr sz="2800"/></a:lvl1pPr></a:lstStyle><a:p/></p:txBody></p:sp>` +
	`<p:sp><p:nvSpPr><p:cNvPr id="4" name="Content Placeholder 3"/><p:cNvSpPr/><p:nvPr><p:ph sz="half" idx="2"/></p:nvPr></p:nvSpPr>` +
	`<p:spPr><a:xfrm><a:off x="4648200" y="1600200"/><a:ext cx="4038600" cy="4525963"/></a:xfrm></p:spPr>` +
	`<p:txBody><a:bodyPr/><a:lstStyle><a:lvl1pPr><a:defRPr sz="2800"/></a:lvl1pPr></a:lstStyle><a:p/></p:txBody></p:sp>` +
	`</p:spTree></p:cSld></p:sldLayout>`

// testSlide is a slide of the test package: its layout (1: Title and
// Content, 2: Two Content) and the shapes of its tree.
type testSlide struct {
	layout int
	shapes string
}

// content is a slide on Title and Content.
func content(shapes ...string) testSlide {
	return testSlide{layout: 1, shapes: strings.Join(shapes, "")}
}

// deckOf is the package of the slides.
func deckOf(t *testing.T, slides ...testSlide) []byte {
	t.Helper()
	parts := map[string]string{
		"_rels/.rels":                                  relationshipsHead + `<Relationship Id="rId1" Type="` + relationshipType + `officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
		"ppt/slideMasters/slideMaster1.xml":            master,
		"ppt/slideLayouts/slideLayout1.xml":            titleAndContent,
		"ppt/slideLayouts/slideLayout2.xml":            twoContent,
		"ppt/slideLayouts/_rels/slideLayout1.xml.rels": layoutRelationships,
		"ppt/slideLayouts/_rels/slideLayout2.xml.rels": layoutRelationships,
	}
	var identifiers, targets strings.Builder
	for index, current := range slides {
		number := index + 1
		fmt.Fprintf(&identifiers, `<p:sldId id="%d" r:id="rId%d"/>`, 255+number, number+1)
		fmt.Fprintf(&targets, `<Relationship Id="rId%d" Type="%sslide" Target="slides/slide%d.xml"/>`, number+1, relationshipType, number)
		parts[fmt.Sprintf("ppt/slides/slide%d.xml", number)] = slideXML(current.shapes)
		parts[fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", number)] = relationshipsHead +
			fmt.Sprintf(`<Relationship Id="rId1" Type="%sslideLayout" Target="../slideLayouts/slideLayout%d.xml"/>`, relationshipType, current.layout) +
			`</Relationships>`
	}
	parts["ppt/presentation.xml"] = `<p:presentation ` + namespaces + `><p:sldIdLst>` + identifiers.String() + `</p:sldIdLst></p:presentation>`
	parts["ppt/_rels/presentation.xml.rels"] = relationshipsHead +
		`<Relationship Id="rId1" Type="` + relationshipType + `slideMaster" Target="slideMasters/slideMaster1.xml"/>` +
		targets.String() + `</Relationships>`
	return zipOf(t, parts)
}

const layoutRelationships = relationshipsHead +
	`<Relationship Id="rId1" Type="` + relationshipType + `slideMaster" Target="../slideMasters/slideMaster1.xml"/></Relationships>`

func slideXML(shapes string) string {
	return `<p:sld ` + namespaces + `><p:cSld><p:spTree>` + treeHead + shapes + `</p:spTree></p:cSld></p:sld>`
}

func zipOf(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range parts {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// placeholder is a text placeholder of a slide: its name, its p:ph, its
// own spPr and bodyPr children, and its paragraphs.
func placeholder(name, ph, properties, autofit string, paragraphs ...string) string {
	return `<p:sp><p:nvSpPr><p:cNvPr id="9" name="` + name + `"/><p:cNvSpPr/><p:nvPr>` + ph + `</p:nvPr></p:nvSpPr>` +
		`<p:spPr>` + properties + `</p:spPr><p:txBody><a:bodyPr>` + autofit + `</a:bodyPr><a:lstStyle/>` +
		strings.Join(paragraphs, "") + `</p:txBody></p:sp>`
}

const (
	titlePlaceholder   = `<p:ph type="title"/>`
	contentPlaceholder = `<p:ph idx="1"/>`
	noAutofit          = `<a:noAutofit/>`
)

func title(text string) string {
	return placeholder("Title 1", titlePlaceholder, "", noAutofit, paragraph(0, text))
}

func body(paragraphs ...string) string {
	return placeholder("Content Placeholder 2", contentPlaceholder, "", noAutofit, paragraphs...)
}

// paragraph is a paragraph of the level with one run of the text.
func paragraph(level int, text string, runProperties ...string) string {
	return fmt.Sprintf(`<a:p><a:pPr lvl="%d"/><a:r>%s<a:t>%s</a:t></a:r></a:p>`, level, strings.Join(runProperties, ""), text)
}

func frame(name, ph, transform, graphic string) string {
	return `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="9" name="` + name + `"/><p:cNvGraphicFramePr/><p:nvPr>` + ph +
		`</p:nvPr></p:nvGraphicFramePr>` + transform + `<a:graphic><a:graphicData uri="x">` + graphic + `</a:graphicData></a:graphic></p:graphicFrame>`
}

const masterBodyTransform = `<p:xfrm><a:off x="457200" y="1600200"/><a:ext cx="8229600" cy="4525963"/></p:xfrm>`

// table is a table of rows of 370840 EMU, as python-pptx inserts it.
func table(rows int) string {
	return `<a:tbl><a:tblGrid><a:gridCol w="8229600"/></a:tblGrid>` +
		strings.Repeat(`<a:tr h="370840"><a:tc><a:txBody><a:bodyPr/><a:p/></a:txBody></a:tc></a:tr>`, rows) + `</a:tbl>`
}

func check(t *testing.T, data []byte) []artifact.DeckProblem {
	t.Helper()
	problems, err := artifact.CheckDeck(data, nil)
	if err != nil {
		t.Fatalf("CheckDeck: %v", err)
	}
	return problems
}

func TestADeckOnItsLayoutsPasses(t *testing.T) {
	deck := deckOf(t,
		content(title("Highlights"), body(paragraph(0, "Revenue up 12%"), paragraph(1, "Driven by the new offer"), paragraph(0, "Two new clients"))),
		content(title("Revenue by quarter"), frame("Content Placeholder 2", contentPlaceholder, masterBodyTransform, `<c:chart xmlns:c="c"/>`)),
		content(title("By region"), frame("Content Placeholder 2", contentPlaceholder,
			`<p:xfrm><a:off x="457200" y="1600200"/><a:ext cx="8229600" cy="1854200"/></p:xfrm>`, table(5))),
		testSlide{layout: 2, shapes: title("Before and after") +
			placeholder("Content Placeholder 2", `<p:ph sz="half" idx="1"/>`,
				`<a:xfrm><a:off x="457200" y="1600200"/><a:ext cx="4038600" cy="4525963"/></a:xfrm>`, noAutofit, paragraph(0, "Before")) +
			placeholder("Content Placeholder 3", `<p:ph sz="half" idx="2"/>`, "", noAutofit, paragraph(0, "After", `<a:rPr sz="3200"/>`))},
	)
	if problems := check(t, deck); len(problems) != 0 {
		t.Errorf("problems %+v, want none", problems)
	}
}

func TestAShapeOffTheLayoutsIsAFreeShape(t *testing.T) {
	for name, shape := range map[string]string{
		"TextBox 2": `<p:sp><p:nvSpPr><p:cNvPr id="3" name="TextBox 2"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>` +
			`<p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="10" cy="10"/></a:xfrm></p:spPr><p:txBody><a:bodyPr/><a:p/></p:txBody></p:sp>`,
		"Group 4":     `<p:grpSp><p:nvGrpSpPr><p:cNvPr id="4" name="Group 4"/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/></p:grpSp>`,
		"Connector 5": `<p:cxnSp><p:nvCxnSpPr><p:cNvPr id="5" name="Connector 5"/><p:cNvCxnSpPr/><p:nvPr/></p:nvCxnSpPr><p:spPr/></p:cxnSp>`,
		"Picture 6":   `<p:pic><p:nvPicPr><p:cNvPr id="6" name="Picture 6"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr><p:blipFill/><p:spPr/></p:pic>`,
		"Chart 7":     frame("Chart 7", "", masterBodyTransform, `<c:chart xmlns:c="c"/>`),
		// A placeholder its layout does not have: left over from another
		// layout.
		"Text Placeholder 8": placeholder("Text Placeholder 8", `<p:ph type="body" idx="13"/>`, "", noAutofit, paragraph(0, "Left over")),
		"AlternateContent":   `<mc:AlternateContent xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"/>`,
	} {
		t.Run(name, func(t *testing.T) {
			problems := check(t, deckOf(t, content(title("Highlights")), content(title("Highlights"), shape)))
			want := []artifact.DeckProblem{{Slide: 2, Shape: name, Rule: artifact.DeckFreeShape}}
			if !reflect.DeepEqual(problems, want) {
				t.Errorf("problems %+v, want %+v", problems, want)
			}
		})
	}
}

func TestAPlaceholderStaysWhereItsLayoutPutsIt(t *testing.T) {
	moved := `<a:xfrm><a:off x="182880" y="914400"/><a:ext cx="8778240" cy="5669280"/></a:xfrm>`
	inherited := `<a:xfrm><a:off x="457200" y="1600200"/><a:ext cx="8229600" cy="4525963"/></a:xfrm>`
	resized := `<a:xfrm><a:off x="457200" y="1600200"/><a:ext cx="8229600" cy="4000000"/></a:xfrm>`
	for name, test := range map[string]struct {
		shape string
		moved bool
	}{
		"text moved":                 {placeholder("Content Placeholder 2", contentPlaceholder, moved, noAutofit, paragraph(0, "Up")), true},
		"text resized":               {placeholder("Content Placeholder 2", contentPlaceholder, resized, noAutofit, paragraph(0, "Up")), true},
		"text at the master's place": {placeholder("Content Placeholder 2", contentPlaceholder, inherited, noAutofit, paragraph(0, "Up")), false},
		"chart moved": {frame("Content Placeholder 2", contentPlaceholder,
			`<p:xfrm><a:off x="0" y="1600200"/><a:ext cx="8229600" cy="4525963"/></p:xfrm>`, ""), true},
		"chart taller": {frame("Content Placeholder 2", contentPlaceholder,
			`<p:xfrm><a:off x="457200" y="1600200"/><a:ext cx="8229600" cy="4525964"/></p:xfrm>`, ""), true},
		"table shorter": {frame("Content Placeholder 2", contentPlaceholder,
			`<p:xfrm><a:off x="457200" y="1600200"/><a:ext cx="8229600" cy="741680"/></p:xfrm>`, table(2)), false},
		"title placed though its layout and master place it": {placeholder("Title 1", titlePlaceholder,
			`<a:xfrm><a:off x="457200" y="274638"/><a:ext cx="8229600" cy="1143000"/></a:xfrm>`, noAutofit, paragraph(0, "Up")), false},
	} {
		t.Run(name, func(t *testing.T) {
			problems := check(t, deckOf(t, content(test.shape)))
			var want []artifact.DeckProblem
			if test.moved {
				want = []artifact.DeckProblem{{Slide: 1, Shape: shapeNameOf(test.shape), Rule: artifact.DeckMovedPlaceholder}}
			}
			if !reflect.DeepEqual(problems, want) {
				t.Errorf("problems %+v, want %+v", problems, want)
			}
		})
	}
}

func shapeNameOf(shape string) string {
	_, rest, _ := strings.Cut(shape, `name="`)
	name, _, _ := strings.Cut(rest, `"`)
	return name
}

func TestTextIsNeverShrunk(t *testing.T) {
	for name, test := range map[string]struct {
		shape  string
		shrunk bool
	}{
		"inherits the master's normAutofit": {placeholder("Content Placeholder 2", contentPlaceholder, "", "", paragraph(0, "Up")), true},
		"its own normAutofit": {placeholder("Content Placeholder 2", contentPlaceholder, "",
			`<a:normAutofit fontScale="85000" lnSpcReduction="10000"/>`, paragraph(0, "Up")), true},
		"resizes its shape":                          {placeholder("Content Placeholder 2", contentPlaceholder, "", `<a:spAutoFit/>`, paragraph(0, "Up")), true},
		"noAutofit":                                  {body(paragraph(0, "Up")), false},
		"an empty placeholder":                       {placeholder("Content Placeholder 2", contentPlaceholder, "", "", `<a:p/>`), false},
		"a run below the template":                   {body(paragraph(0, "Up", `<a:rPr sz="2400"/>`)), true},
		"a run at the template's size":               {body(paragraph(0, "Up", `<a:rPr sz="3200"/>`)), false},
		"a larger run":                               {body(paragraph(0, "Up", `<a:rPr sz="4000"/>`)), false},
		"the second level's size":                    {body(paragraph(1, "Up", `<a:rPr sz="2800"/>`)), false},
		"the second level's size on the first level": {body(paragraph(0, "Up", `<a:rPr sz="2800"/>`)), true},
		"a smaller paragraph default":                {body(`<a:p><a:pPr><a:defRPr sz="1000"/></a:pPr><a:r><a:t>Up</a:t></a:r></a:p>`), true},
		"a smaller list style": {`<p:sp><p:nvSpPr><p:cNvPr id="9" name="Content Placeholder 2"/><p:cNvSpPr/><p:nvPr>` + contentPlaceholder +
			`</p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr><a:noAutofit/></a:bodyPr>` +
			`<a:lstStyle><a:lvl1pPr><a:defRPr sz="1400"/></a:lvl1pPr></a:lstStyle><a:p><a:r><a:t>Up</a:t></a:r></a:p></p:txBody></p:sp>`, true},
		"a title inheriting normAutofit": {placeholder("Title 1", titlePlaceholder, "", "", paragraph(0, "Up")), true},
	} {
		t.Run(name, func(t *testing.T) {
			problems := check(t, deckOf(t, content(test.shape)))
			var want []artifact.DeckProblem
			if test.shrunk {
				want = []artifact.DeckProblem{{Slide: 1, Shape: shapeNameOf(test.shape), Rule: artifact.DeckTextShrunk}}
			}
			if !reflect.DeepEqual(problems, want) {
				t.Errorf("problems %+v, want %+v", problems, want)
			}
		})
	}
}

func TestTextLongerThanItsPlaceholderOverflows(t *testing.T) {
	bullets := func(count int, text string) []string {
		paragraphs := make([]string, count)
		for index := range paragraphs {
			paragraphs[index] = paragraph(0, text)
		}
		return paragraphs
	}
	for name, test := range map[string]struct {
		shape    string
		overflow bool
	}{
		"six short bullets":            {body(bullets(6, "Revenue up 12%")...), false},
		"fifteen long bullets":         {body(bullets(15, lorem)...), true},
		"two bullets of three lines":   {body(bullets(2, lorem)...), false},
		"three bullets of three lines": {body(bullets(3, lorem)...), true},
		"a short title":                {title("Revenue by quarter"), false},
		// At 44 pt, a title of two lines does not fit the master's title.
		"a title of two lines":          {title("Quarterly business review of the northern region"), true},
		"a word longer than a line":     {body(paragraph(0, strings.Repeat("Supercalifragilistic", 12))), false},
		"a word of many lines":          {body(paragraph(0, strings.Repeat("Supercalifragilistic", 40))), true},
		"line breaks":                   {body(`<a:p><a:r><a:t>One</a:t></a:r>` + strings.Repeat(`<a:br/><a:r><a:t>more</a:t></a:r>`, 9) + `</a:p>`), true},
		"East Asian text":               {body(paragraph(0, strings.Repeat("四半期の売上は全地域で伸びた", 12))), true},
		"the same length in Latin text": {body(paragraph(0, strings.Repeat("abcdefghijklmn", 12))), false},
		"a table of eleven rows": {frame("Content Placeholder 2", contentPlaceholder,
			`<p:xfrm><a:off x="457200" y="1600200"/><a:ext cx="8229600" cy="4079240"/></p:xfrm>`, table(11)), false},
		"a table of twelve rows": {frame("Content Placeholder 2", contentPlaceholder,
			`<p:xfrm><a:off x="457200" y="1600200"/><a:ext cx="8229600" cy="4450080"/></p:xfrm>`, table(12)), true},
	} {
		t.Run(name, func(t *testing.T) {
			problems := check(t, deckOf(t, content(test.shape)))
			var want []artifact.DeckProblem
			if test.overflow {
				want = []artifact.DeckProblem{{Slide: 1, Shape: shapeNameOf(test.shape), Rule: artifact.DeckTextOverflow}}
			}
			if !reflect.DeepEqual(problems, want) {
				t.Errorf("problems %+v, want %+v", problems, want)
			}
		})
	}
}

func TestAHalfPlaceholderHoldsLess(t *testing.T) {
	// Five bullets of 30 characters take a line each in the whole width,
	// two each in a half.
	bullets := make([]string, 5)
	for index := range bullets {
		bullets[index] = paragraph(0, lorem[:30])
	}
	if problems := check(t, deckOf(t, content(body(bullets...)))); len(problems) != 0 {
		t.Errorf("in the whole width: problems %+v, want none", problems)
	}
	half := testSlide{layout: 2, shapes: placeholder("Content Placeholder 2", `<p:ph sz="half" idx="1"/>`, "", noAutofit, bullets...)}
	want := []artifact.DeckProblem{{Slide: 1, Shape: "Content Placeholder 2", Rule: artifact.DeckTextOverflow}}
	if problems := check(t, deckOf(t, half)); !reflect.DeepEqual(problems, want) {
		t.Errorf("in a half: problems %+v, want %+v", problems, want)
	}
}

func TestProblemsNameTheirSlidesInOrder(t *testing.T) {
	deck := deckOf(t,
		content(title("Fine")),
		content(placeholder("Title 1", titlePlaceholder, "", "", paragraph(0, "Shrinks"))),
		content(title("Fine")),
		content(body(paragraph(0, "Up", `<a:rPr sz="1000"/>`)), frame("Chart 3", "", masterBodyTransform, "")),
	)
	want := []artifact.DeckProblem{
		{Slide: 2, Shape: "Title 1", Rule: artifact.DeckTextShrunk},
		{Slide: 4, Shape: "Content Placeholder 2", Rule: artifact.DeckTextShrunk},
		{Slide: 4, Shape: "Chart 3", Rule: artifact.DeckFreeShape},
	}
	if problems := check(t, deck); !reflect.DeepEqual(problems, want) {
		t.Errorf("problems %+v, want %+v", problems, want)
	}
}

func TestAnUnreadableDeckIsRefused(t *testing.T) {
	valid := deckOf(t, content(title("Fine")))
	withPart := func(name, content string) []byte {
		parts := map[string]string{}
		archive, err := zip.NewReader(bytes.NewReader(valid), int64(len(valid)))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range archive.File {
			reader, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			var buffer bytes.Buffer
			if _, err := buffer.ReadFrom(reader); err != nil {
				t.Fatal(err)
			}
			parts[file.Name] = buffer.String()
		}
		if content == "" {
			delete(parts, name)
		} else {
			parts[name] = content
		}
		return zipOf(t, parts)
	}
	for name, data := range map[string][]byte{
		"not a zip":                []byte("PK not a deck"),
		"no package relationships": withPart("_rels/.rels", ""),
		"no presentation":          withPart("ppt/presentation.xml", ""),
		"a slide not XML":          withPart("ppt/slides/slide1.xml", "<p:sld"),
		"a slide without layout":   withPart("ppt/slides/_rels/slide1.xml.rels", relationshipsHead+`</Relationships>`),
		"a layout without master":  withPart("ppt/slideLayouts/_rels/slideLayout1.xml.rels", ""),
		"a missing slide": withPart("ppt/_rels/presentation.xml.rels", relationshipsHead+
			`<Relationship Id="rId1" Type="`+relationshipType+`slideMaster" Target="slideMasters/slideMaster1.xml"/></Relationships>`),
		"an empty part": withPart("ppt/slideMasters/slideMaster1.xml", " "),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := artifact.CheckDeck(data, nil); !errors.Is(err, artifact.ErrDeckUnreadable) {
				t.Errorf("CheckDeck: %v, want ErrDeckUnreadable", err)
			}
		})
	}
}

func TestASlideUnchangedSinceThePreviousFileIsNotCheckedAgain(t *testing.T) {
	// The user put a text box on the second slide by hand.
	byHand := content(title("Highlights"), `<p:sp><p:nvSpPr><p:cNvPr id="3" name="TextBox 2"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>`+
		`<p:spPr/><p:txBody><a:bodyPr/><a:p><a:r><a:t>By hand</a:t></a:r></a:p></p:txBody></p:sp>`)
	previous := deckOf(t, content(title("Review")), byHand)
	// The same slide, written otherwise: its attributes in
	// another order.
	rewritten := content(title("Highlights"), `<p:sp><p:nvSpPr><p:cNvPr name="TextBox 2" id="3"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>`+
		`<p:spPr/><p:txBody><a:bodyPr/><a:p><a:r><a:t>By hand</a:t></a:r></a:p></p:txBody></p:sp>`)
	next := deckOf(t, content(title("Review")), content(title("Next steps"), body(paragraph(0, "Hire"))), rewritten)
	problems, err := artifact.CheckDeck(next, previous)
	if err != nil || len(problems) != 0 {
		t.Errorf("CheckDeck = %+v, %v; want the unchanged slide exempt", problems, err)
	}
	// Changed, it is checked again.
	edited := content(title("Highlights"), `<p:sp><p:nvSpPr><p:cNvPr id="3" name="TextBox 2"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>`+
		`<p:spPr/><p:txBody><a:bodyPr/><a:p><a:r><a:t>Changed</a:t></a:r></a:p></p:txBody></p:sp>`)
	problems, err = artifact.CheckDeck(deckOf(t, content(title("Review")), edited), previous)
	want := []artifact.DeckProblem{{Slide: 2, Shape: "TextBox 2", Rule: artifact.DeckFreeShape}}
	if err != nil || !reflect.DeepEqual(problems, want) {
		t.Errorf("CheckDeck = %+v, %v; want %+v", problems, err, want)
	}
	// On another layout, it is checked again.
	moved := byHand
	moved.layout = 2
	if problems, _ := artifact.CheckDeck(deckOf(t, moved), previous); len(problems) == 0 {
		t.Error("a slide moved to another layout was exempt")
	}
	// An unreadable previous file exempts nothing.
	if problems, _ := artifact.CheckDeck(deckOf(t, byHand), []byte("not a deck")); len(problems) != 1 {
		t.Errorf("problems %+v, want the slide checked", problems)
	}
}

// TestDecksPythonPptxWroteOnItsDefaultTemplatePass checks real decks:
// testdata/demo.pptx, the ten-slide deck the code engine's test writes with
// the snippets code.run teaches (frontend/src/features/code-runner/
// presentation.node.test.ts), and the acceptance fixtures.
func TestDecksPythonPptxWroteOnItsDefaultTemplatePass(t *testing.T) {
	for _, name := range []string{
		filepath.Join("testdata", "demo.pptx"),
		filepath.Join("..", "..", "acceptance", "testdata", "presentations", "compliant.pptx"),
		filepath.Join("..", "..", "acceptance", "testdata", "presentations", "compliant-revised.pptx"),
	} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if problems := check(t, data); len(problems) != 0 {
			t.Errorf("%s: problems %+v, want none", name, problems)
		}
	}
	for name, want := range map[string]artifact.DeckProblem{
		"free-text-box.pptx":     {Slide: 2, Shape: "TextBox 2", Rule: artifact.DeckFreeShape},
		"moved-placeholder.pptx": {Slide: 2, Shape: "Content Placeholder 2", Rule: artifact.DeckMovedPlaceholder},
		"shrunk-text.pptx":       {Slide: 2, Shape: "Content Placeholder 2", Rule: artifact.DeckTextShrunk},
		"overflowing-text.pptx":  {Slide: 2, Shape: "Content Placeholder 2", Rule: artifact.DeckTextOverflow},
	} {
		data, err := os.ReadFile(filepath.Join("..", "..", "acceptance", "testdata", "presentations", name))
		if err != nil {
			t.Fatal(err)
		}
		if problems := check(t, data); !reflect.DeepEqual(problems, []artifact.DeckProblem{want}) {
			t.Errorf("%s: problems %+v, want %+v", name, problems, want)
		}
	}
}
