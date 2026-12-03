package artifact

// The Word document, as artifact.create and artifact.update teach it (ADR
// 0088, "The Office kinds"): code.run writes it with python-docx, these
// tools write the file from its handle.

const createDocumentGuide = "A Word document: write it in code.run with python-docx, with the built-in heading, list and table styles, " +
	"save it under /out and name it in outputs, then give its handle as from and a name ending in .docx; " +
	"Kleia does not show it, the user opens it in their application from its card. "

const updateDocumentGuide = "To change a Word document, run code.run with the artifact's path in inputs, " +
	"open /in/<name> with docx.Document, change it, save it under /out, then give that handle as from. "
