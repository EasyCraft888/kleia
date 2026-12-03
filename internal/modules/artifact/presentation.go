package artifact

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The PowerPoint presentation, as artifact.create and artifact.update teach
// it and check it before writing (ADR 0088, "The Office kinds"): code.run
// writes it with python-pptx on the layouts of a template, these tools write
// the file from its handle once every slide keeps to its layout.

const createPresentationGuide = "A presentation: write it in code.run with python-pptx, every slide on a layout of the template " +
	"(the user's .pptx or .potx given in inputs, or python-pptx's default), every shape in a placeholder of that layout, " +
	"charts and tables inserted into a content placeholder, text never shrunk; save it under /out and name it in outputs, " +
	"then give its handle as from and a name ending in .pptx. Kleia checks it first: a slide with a free shape, a moved placeholder, " +
	"shrunk text or more than its placeholder holds is refused, naming the slide and the placeholder, and nothing is written; " +
	"split that slide or use another layout, and run the code again. The user opens it in their application from its card. "

const updatePresentationGuide = "To change a presentation, run code.run with the artifact's path in inputs, " +
	"open /in/<name> with pptx.Presentation, change it, save it under /out, then give that handle as from; " +
	"it is checked as a new one is, except the slides the file already holds unchanged. "

// slideCodes are the error codes of the rules of the layouts.
var slideCodes = map[artifact.DeckRule]errcode.Code{
	artifact.DeckFreeShape:        errcode.ArtifactSlideFreeShape,
	artifact.DeckMovedPlaceholder: errcode.ArtifactSlideMovedPlaceholder,
	artifact.DeckTextShrunk:       errcode.ArtifactSlideTextShrunk,
	artifact.DeckTextOverflow:     errcode.ArtifactSlideTextOverflow,
}

// slideFaults are what a broken rule means, for the model.
var slideFaults = map[artifact.DeckRule]string{
	artifact.DeckFreeShape:        "is not in a placeholder of the slide's layout",
	artifact.DeckMovedPlaceholder: "is moved or resized from where the layout puts it",
	artifact.DeckTextShrunk:       "shrinks its text (autofit or a font size below the template's)",
	artifact.DeckTextOverflow:     "holds more than fits",
}

// checkPresentation refuses a presentation that breaks the rules of the
// layouts, before anything is written; any other kind passes. previous is
// the file a change replaces (nil for a new artifact): the slides it holds
// unchanged are not checked again. tool and name name the call and the
// file in the error.
func checkPresentation(tool, name string, kind ports.ArtifactKind, data, previous []byte) error {
	if kind != ports.ArtifactPresentation {
		return nil
	}
	problems, err := artifact.CheckDeck(data, previous)
	if errors.Is(err, artifact.ErrDeckUnreadable) {
		return fmt.Errorf("%s: %s is not a readable presentation (%w); save it with python-pptx and call again; nothing was written: %w",
			tool, name, err, errcode.New(errcode.ArtifactDeckUnreadable, "name", name))
	}
	if err != nil {
		return fmt.Errorf("%s: %w", tool, err)
	}
	if len(problems) == 0 {
		return nil
	}
	faults := make([]string, 0, len(problems))
	for _, problem := range problems {
		faults = append(faults, fmt.Sprintf("slide %d: %q %s", problem.Slide, problem.Shape, slideFaults[problem.Rule]))
	}
	first := problems[0]
	part := "placeholder"
	if first.Rule == artifact.DeckFreeShape {
		part = "shape"
	}
	return fmt.Errorf("%s: the presentation does not keep to its template's layouts (%s); nothing was written: "+
		"split the slide into more slides or use another layout, fill only the layout's placeholders, keep MSO_AUTO_SIZE.NONE, and run the code again: %w",
		tool, strings.Join(faults, "; "),
		errcode.New(slideCodes[first.Rule], "slide", strconv.Itoa(first.Slide), part, first.Shape))
}
