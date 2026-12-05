package acceptance_test

import (
	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/pandoc"
	"github.com/easycraft/kleia/internal/ports"
)

// F16-4 seam: the only place the steps of cli/pandoc.feature reach what
// F16-4 restores (ADR 0099, "pandoc never hands raw TeX to the PDF
// engine", audit K-9).
//
//	internal/modules/pandoc (restored from b727f673): pandoc.Profile()
//	  cli.Profile, id and binary "pandoc", FixedArgs ["--sandbox"],
//	  FixedEnv holding "openin_any=p" and "openout_any=p" (Env does not
//	  list them), no --filter, --lua-filter, --data-dir, --defaults,
//	  --include-in-header or --pdf-engine flag. Its Refine, for a PDF
//	  output (--to pdf, or an --output ending ".pdf" in any case):
//	  refuses --from latex or rst, or no --from with an input ending
//	  ".tex", ".ltx" or ".rst", with the code pandoc.pdf_from_tex (en and
//	  fr); replaces the Markdown reader (none given, or --from markdown) by
//	  one --from turning off raw_tex, raw_attribute, tex_math_dollars,
//	  tex_math_single_backslash and tex_math_double_backslash; refuses a
//	  backslash in a --metadata or --variable value (cli.flag_value).
//
// pandocProgramTools is, with execrun.New() as the runner and
// execrun.NewLocator(func() []string { return []string{wiring.Programs} })
// as the locator, as demoProgramTools does:
//
//	profile := pandoc.Profile()
//	return cli.Handlers(profile, deps), cli.Defaults(profile), nil
//
// Nothing else in the steps names these declarations.
func pandocProgramTools(wiring programRunnerWiring) ([]command.Handler, []ports.PermissionRule, error) {
	deps := cli.Deps{
		Runner:   execrun.New(),
		Locator:  execrun.NewLocator(func() []string { return []string{wiring.Programs} }),
		Settings: wiring.Settings,
		Environ:  wiring.Environ,
	}
	profile := pandoc.Profile()
	return cli.Handlers(profile, deps), cli.Defaults(profile), nil
}

func init() {
	otherProgramTools["pandoc"] = pandocProgramTools
}
