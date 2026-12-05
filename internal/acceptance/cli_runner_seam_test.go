package acceptance_test

import (
	"time"

	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/cli/clitest"
	"github.com/easycraft/kleia/internal/ports"
)

// F16-2 seam: the only place the steps of cli/runner.feature reach what
// F16-2 restores (ADR 0099, restating ADR 0053), wired as cmd/assistant
// does.
//
//	internal/modules/cli (restored from b727f673): cli.Profile, cli.Command,
//	  cli.Flag, cli.Deps{Runner, Locator, Settings, Environ}, cli.Handlers,
//	  cli.Defaults, cli.View, the effects cli.Read / cli.Write /
//	  cli.Destructive, the path kinds cli.PathIn / cli.PathOut; the
//	  cli.* error codes (en and fr); the output untrusted, source
//	  ports.SourceCLI ("cli"), listed by ports.TaintSources.
//
//	internal/modules/cli/clitest (restored): clitest.Install(folder,
//	  names...) puts the fake program in the folder under each name;
//	  clitest.Calls(folder) lists the runs it recorded. The fake prints a
//	  long output for "big", exits with 3 and "boom" on its error output for
//	  "fail", and waits for "sleep".
//
// demoProgramTools is then, with execrun.New() as the runner and
// execrun.NewLocator(func() []string { return []string{wiring.Programs} })
// as the locator:
//
//	profile := demoProfile()
//	if wiring.Timeout != 0 {
//		profile.Timeout = wiring.Timeout
//	}
//	return cli.Handlers(profile, deps), cli.Defaults(profile), nil
//
// with the test profile of runner.feature:
//
//	cli.Profile{
//		ID: "demo", Binary: "demo", Description: "A demo program.",
//		Env: []string{"HOME", "LANG", "PATH", "SystemRoot"},
//		Timeout: settleLimit, MaxOutput: 4 << 10,
//		Commands: []cli.Command{
//			{Path: []string{"list"}, Effect: cli.Read, Flags: []cli.Flag{
//				{Names: []string{"--limit", "-L"}, Value: true},
//				{Names: []string{"--format"}, Value: true, Values: []string{"json", "text"}},
//			}},
//			{Path: []string{"echo"}, Effect: cli.Read, Args: -1},
//			{Path: []string{"show"}, Effect: cli.Read, Args: 1, ArgKind: cli.PathIn},
//			{Path: []string{"big"}, Effect: cli.Read},
//			{Path: []string{"fail"}, Effect: cli.Read},
//			{Path: []string{"sleep"}, Effect: cli.Read},
//			{Path: []string{"export"}, Effect: cli.Write, Flags: []cli.Flag{
//				{Names: []string{"--output", "-o"}, Value: true, Kind: cli.PathOut},
//			}},
//			{Path: []string{"delete"}, Effect: cli.Destructive, Args: 1},
//			{Path: []string{"auth"}, Effect: cli.Read, Args: -1},
//		},
//		Forbidden: [][]string{{"auth"}},
//	}
//
// Nothing else in the steps names these declarations.

// programRunnerWiring is what the runner's tools are built from.
type programRunnerWiring struct {
	// Programs is the folder the locator searches: where the fakes are.
	Programs string
	Settings func() ports.Settings
	Environ  func() []string
	// Timeout replaces the demo profile's when it is not zero.
	Timeout time.Duration
}

// programCall is one run of a fake program, as it recorded it
// (clitest.Call).
type programCall struct {
	Name string
	Args []string
	Dir  string
	Env  []string
}

// programConfirmationView is the view of a confirmation that shows a
// command line (cli.View).
const programConfirmationView = "command"

// demoProgramTools are the tools of the profile "demo" (demo.read,
// demo.write, demo.destructive) and their default permission rules.
func demoProgramTools(wiring programRunnerWiring) ([]command.Handler, []ports.PermissionRule, error) {
	deps := cli.Deps{
		Runner:   execrun.New(),
		Locator:  execrun.NewLocator(func() []string { return []string{wiring.Programs} }),
		Settings: wiring.Settings,
		Environ:  wiring.Environ,
	}
	profile := demoProfile()
	if wiring.Timeout != 0 {
		profile.Timeout = wiring.Timeout
	}
	return cli.Handlers(profile, deps), cli.Defaults(profile), nil
}

// demoProfile is the test profile of runner.feature.
func demoProfile() cli.Profile {
	return cli.Profile{
		ID: "demo", Binary: "demo", Description: "A demo program.",
		Env:     []string{"HOME", "LANG", "PATH", "SystemRoot"},
		Timeout: settleLimit, MaxOutput: 4 << 10,
		Commands: []cli.Command{
			{Path: []string{"list"}, Effect: cli.Read, Flags: []cli.Flag{
				{Names: []string{"--limit", "-L"}, Value: true},
				{Names: []string{"--format"}, Value: true, Values: []string{"json", "text"}},
			}},
			{Path: []string{"echo"}, Effect: cli.Read, Args: -1},
			{Path: []string{"show"}, Effect: cli.Read, Args: 1, ArgKind: cli.PathIn},
			{Path: []string{"big"}, Effect: cli.Read},
			{Path: []string{"fail"}, Effect: cli.Read},
			{Path: []string{"sleep"}, Effect: cli.Read},
			{Path: []string{"export"}, Effect: cli.Write, Flags: []cli.Flag{
				{Names: []string{"--output", "-o"}, Value: true, Kind: cli.PathOut},
			}},
			{Path: []string{"delete"}, Effect: cli.Destructive, Args: 1},
			{Path: []string{"auth"}, Effect: cli.Read, Args: -1},
		},
		Forbidden: [][]string{{"auth"}},
	}
}

// installFakeProgram puts the fake program in the folder under this name.
func installFakeProgram(folder, name string) error {
	return clitest.Install(folder, name)
}

// fakeProgramCalls are the runs of the fakes installed in the folder, in
// order.
func fakeProgramCalls(folder string) ([]programCall, error) {
	recorded, err := clitest.Calls(folder)
	if err != nil {
		return nil, err
	}
	calls := make([]programCall, 0, len(recorded))
	for _, call := range recorded {
		calls = append(calls, programCall(call))
	}
	return calls, nil
}
