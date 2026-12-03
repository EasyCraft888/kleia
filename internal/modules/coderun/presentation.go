package coderun

import (
	"os"

	"github.com/easycraft/kleia/internal/fsguard"
)

// presentationGuide teaches the model to write and change a PowerPoint
// presentation with python-pptx (ADR 0088, "The Office kinds"): every slide
// on a layout of the template, every shape in a placeholder of that layout,
// text never shrunk, charts and tables native, then artifact.create or
// artifact.update from the handle, which check the deck before writing it.
const presentationGuide = "A PowerPoint presentation (.pptx): use python-pptx (from pptx import Presentation). " +
	"Start from the user's template when they name one: give its path in inputs and open it with Presentation(\"/in/<name>.pptx\"); " +
	"a .potx is opened through its bytes, its content type changed: " +
	"import io, zipfile; source = zipfile.ZipFile(\"/in/<name>.potx\"); buffer = io.BytesIO(); target = zipfile.ZipFile(buffer, \"w\", zipfile.ZIP_DEFLATED); " +
	"for item in source.infolist(): data = source.read(item.filename); " +
	"data = data.replace(b\"presentationml.template.main+xml\", b\"presentationml.presentation.main+xml\") if item.filename == \"[Content_Types].xml\" else data; target.writestr(item, data); " +
	"then target.close(); prs = Presentation(io.BytesIO(buffer.getvalue())). " +
	"Delete a template's sample slides before adding yours: for slide_id in list(prs.slides._sldIdLst): prs.part.drop_rel(slide_id.rId); prs.slides._sldIdLst.remove(slide_id). " +
	"Without a template, prs = Presentation() gives python-pptx's plain default. " +
	"Every slide uses a layout of the template, found by name: layout = next(item for item in prs.slide_layouts if item.name == \"Title and Content\"); " +
	"slide = prs.slides.add_slide(layout) (the default template has \"Title Slide\", \"Title and Content\", \"Section Header\", \"Two Content\", \"Comparison\", \"Title Only\"…). " +
	"Fill its placeholders only: slide.shapes.title and slide.placeholders[idx] (list them with [(item.placeholder_format.idx, item.name) for item in slide.placeholders]). " +
	"Text: frame = placeholder.text_frame; frame.auto_size = MSO_AUTO_SIZE.NONE (from pptx.enum.text import MSO_AUTO_SIZE) on every text placeholder, titles included; " +
	"frame.paragraphs[0].text for the first line, then paragraph = frame.add_paragraph(); paragraph.text = ...; paragraph.level = 1 for a sub-bullet. " +
	"Never set a font size smaller than the template's, never move or resize a placeholder (no left, top, width or height), " +
	"and never add a free shape: no slide.shapes.add_textbox, add_shape, add_picture, add_chart, add_table, add_group_shape or add_connector. " +
	"A chart is a native chart in a content placeholder: from pptx.shapes.placeholder import ChartPlaceholder, TablePlaceholder, PicturePlaceholder; " +
	"from pptx.chart.data import CategoryChartData; from pptx.enum.chart import XL_CHART_TYPE; " +
	"data = CategoryChartData(); data.categories = [\"Q1\", \"Q2\"]; data.add_series(\"Revenue\", (12.0, 15.5)); " +
	"placeholder = slide.placeholders[1]; ChartPlaceholder(placeholder._element, placeholder._parent).insert_chart(XL_CHART_TYPE.COLUMN_CLUSTERED, data). " +
	"A table likewise: table = TablePlaceholder(placeholder._element, placeholder._parent).insert_table(rows, cols).table; table.cell(row, col).text = ... (at most 10 rows). " +
	"A picture only in a picture placeholder (\"Picture with Caption\"): PicturePlaceholder(placeholder._element, placeholder._parent).insert_picture(\"/in/photo.png\"). " +
	"Remove a placeholder left empty: placeholder._element.getparent().remove(placeholder._element). " +
	"One idea per slide: a title on one line (about 40 characters at the default template's 44 pt, fewer with a template whose titles are larger), " +
	"at most six short bullets. A title that wraps to a second line overflows its placeholder. " +
	"Save it under /out (prs.save(\"/out/deck.pptx\")), name it in outputs, then make it an artifact with artifact.create, the handle as from; " +
	"Kleia has no preview of it, the user opens it in their application. " +
	"Kleia checks the deck before writing it and refuses a slide with a free shape, a moved placeholder, shrunk text or more text than its placeholder holds, " +
	"naming the slide and the placeholder; then nothing was written: when it is the title, shorten it to one line; " +
	"otherwise split that slide into two or use another layout; and run the code again. " +
	"To change a presentation, give its path in inputs, open it with Presentation(\"/in/<name>\"), change it, save it under /out under the same name, " +
	"then replace it with artifact.update, the new handle as from; slides you did not change are not checked again. " +
	"python-pptx keeps what it does not touch: animations, transitions and speaker notes stay as they are, but it does not edit them. "

// templateNote tells the model of the user's default presentation template
// (F7-10), read from the settings at each tool listing: its path, to give in
// inputs, while it lies in the allowed folders and exists; that it cannot be
// used, and python-pptx's default instead, otherwise; nothing without one.
// The template is never read here: a run reads it like any input.
func (handler *Handler) templateNote() string {
	if handler.files == nil || handler.files.Settings == nil {
		return ""
	}
	template := handler.files.Settings().PresentationTemplate
	if template == "" {
		return ""
	}
	guard, err := handler.files.Guard()
	resolved := ""
	if err == nil {
		resolved, err = guard.Check(template, fsguard.Read)
	}
	if err != nil {
		return " Presentation template: the configured presentation template " + template +
			" is outside the allowed folders and cannot be read; use python-pptx's default unless the user names a template."
	}
	if info, err := os.Stat(resolved); err != nil || info.IsDir() {
		return " Presentation template: the configured presentation template " + template +
			" is missing; use python-pptx's default unless the user names a template."
	}
	return " Presentation template: the user's default presentation template is " + template +
		"; when making a presentation, give its path in inputs and start from it, unless the user names another template."
}
