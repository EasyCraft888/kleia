package acceptance_test

import (
	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/ports"
)

// F11-6 seam: the only place the steps of staged-budget.feature reach what
// F11-6 creates (ADR 0087), wired as cmd/assistant does:
//
//	memstore.StagedBudget: the bytes of staged outputs all conversations
//	  keep together, 200 << 20; cmd/assistant passes it.
//
//	memstore.NewStagedFiles(budget int) *memstore.StagedFiles: the store
//	  keeps at most budget bytes of file data; a Put that would go over it
//	  drops the oldest files first (by time of Put, across conversations)
//	  until the total fits. newStagedFiles in code_files_seam_test.go then
//	  passes memstore.StagedBudget.
//
//	ports.ErrStagedExpired: what Get answers for a dropped handle, never
//	  ports.ErrStagedNotFound; files.StagedFile maps it to the error code
//	  files.staged_expired {handle}, telling the model the file is no longer
//	  kept and to run the code again.
//
// Nothing else in the steps names these declarations.

// newStagedFilesWithBudget is the in-memory store of the staged outputs,
// keeping at most budget bytes of them.
func newStagedFilesWithBudget(budget int) (ports.StagedFiles, error) {
	return memstore.NewStagedFiles(budget), nil
}
