package acceptance_test

import (
	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/modules/files"
)

// E13-9 seam: the only place the steps reach what E13-9 creates — the
// program locator and the process runner of the files module, through which
// files.search runs ripgrep when it is installed. Until they exist, the body
// below returns a pending error and the E13-9 scenarios fail on it; the
// implementation replaces that body, and only it, with the wiring of
// cmd/assistant (the real locator, restricted to the scenario's folder of
// programs, and the real runner):
//
//	d.Locator = execrun.NewLocator(func() []string { return []string{bin} })
//	d.Runner = execrun.New()
//	return nil
//
// bin holds the fake rg (clitest) when ripgrep is installed, nothing when it
// is not. The steps read the rest as the model does: the text of the
// result, the taint of the conversation, and the runs clitest recorded.

// withRipgrep gives the files module the programs found in bin, and the
// runner that runs them.
func withRipgrep(d *files.Deps, bin string) error {
	d.Locator = execrun.NewLocator(func() []string { return []string{bin} })
	d.Runner = execrun.New()
	return nil
}
