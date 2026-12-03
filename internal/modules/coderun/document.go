package coderun

// documentGuide teaches the model to write and change a Word document with
// python-docx (ADR 0088, "The Office kinds"): built-in styles, so the user's
// application builds an outline and lists, then artifact.create or
// artifact.update from the handle.
const documentGuide = "A Word document (.docx): use python-docx (import docx; document = docx.Document()). " +
	"Give it structure with the built-in styles, not with font sizes: document.add_heading(title, 0) for the title, " +
	"document.add_heading(text, level) with level 1, 2, 3 for headings (Heading 1, Heading 2…, so the user's application builds an outline), " +
	"document.add_paragraph(text) for paragraphs, add_paragraph(text, style=\"List Bullet\") or style=\"List Number\" for list items, " +
	"document.add_table(rows, cols) with table.style = \"Table Grid\" and the first row as its header row, " +
	"and runs for emphasis: paragraph.add_run(text).bold = True, .italic = True. " +
	"Save it under /out (document.save(\"/out/report.docx\")), name it in outputs, then make it an artifact with artifact.create, " +
	"the handle as from; Kleia has no preview of it, the user opens it in their application. " +
	"To change a document, give its path in inputs, open it with docx.Document(\"/in/<name>\"), change it, save it under /out " +
	"under the same name, then replace it with artifact.update, the new handle as from. " +
	"python-docx keeps what it does not touch, but does not edit tracked changes or comments. "
