package acceptance_test

import (
	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/modules/coderun"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// F11-4 seam: the only place the steps of code-files.feature reach what
// F11-4 creates (ADR 0087, "The tool: code.run"), wired as cmd/assistant
// does:
//
//	ports.CodeFile{Name string; Data []byte}: a file given to or produced
//	  by a run; ports.CodeRun gains Inputs []CodeFile (Name: the base name
//	  the code sees under /in) and Outputs []string (the names asked under
//	  /out); ports.CodeResult gains Files []CodeFile (the named outputs the
//	  engine read back).
//
//	ports.StagedFiles: the outputs of the runs, in memory, per
//	  conversation, by handle "run:<run id>/<name>" (Put / Get /
//	  DropConversation); memstore.NewStagedFiles(budget) is its adapter.
//
//	coderun.(*Handler).WithFiles(files.Deps, ports.StagedFiles): the inputs
//	  read as files.read reads them (guard, downloads, artifact origins),
//	  the outputs staged for the conversation of the call.
//
//	files.Deps.Staged and artifact.Deps.Staged: where files.create,
//	  artifact.create and artifact.update find the bytes of "from".
//
// Nothing else in the steps names these declarations.

// newStagedFiles is the in-memory store of the staged outputs.
func newStagedFiles() ports.StagedFiles {
	return memstore.NewStagedFiles(memstore.StagedBudget)
}

// newCodeRunWithFiles is code.run over the engine, reading its inputs as the
// files tools do and staging its outputs.
func newCodeRunWithFiles(engine ports.CodeEngine, filesDeps files.Deps, staged ports.StagedFiles) command.Handler {
	return coderun.New(engine).WithFiles(filesDeps, staged)
}

// withStagedFiles gives the writing tools the staged outputs.
func withStagedFiles(filesDeps *files.Deps, artifactDeps *artifact.Deps, staged ports.StagedFiles) {
	filesDeps.Staged = staged
	artifactDeps.Staged = staged
}

// codeInputs are the files a run was given, by the name the code sees
// under /in.
func codeInputs(run ports.CodeRun) map[string][]byte {
	inputs := map[string][]byte{}
	for _, file := range run.Inputs {
		inputs[file.Name] = file.Data
	}
	return inputs
}

// codeResultWriting is the end of a run whose code wrote the files given
// under /out: the engine reads back those the run names.
func codeResultWriting(run ports.CodeRun, written map[string][]byte) ports.CodeResult {
	result := ports.CodeResult{Outcome: ports.CodeOK}
	for _, name := range run.Outputs {
		if data, ok := written[name]; ok {
			result.Files = append(result.Files, ports.CodeFile{Name: name, Data: data})
		}
	}
	return result
}
