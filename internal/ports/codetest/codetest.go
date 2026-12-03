// Package codetest is a double of ports.CodeEngine: it records the runs and
// answers each one with the result its Answer function gives.
package codetest

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// Engine is a ports.CodeEngine double.
type Engine struct {
	mu   sync.Mutex
	runs []ports.CodeRun
	// Answer gives the result of a run; nil: every run ends "ok" without
	// output.
	Answer func(run ports.CodeRun) (ports.CodeResult, error)
}

var _ ports.CodeEngine = (*Engine)(nil)

// Run implements ports.CodeEngine.
func (engine *Engine) Run(_ context.Context, run ports.CodeRun) (ports.CodeResult, error) {
	engine.mu.Lock()
	engine.runs = append(engine.runs, run)
	answer := engine.Answer
	engine.mu.Unlock()
	if answer == nil {
		return ports.CodeResult{Outcome: ports.CodeOK}, nil
	}
	return answer(run)
}

// Runs returns the runs received, in order.
func (engine *Engine) Runs() []ports.CodeRun {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	return append([]ports.CodeRun(nil), engine.runs...)
}

// Staged is a ports.StagedFiles double: the files by conversation and
// handle, as the in-memory adapter keeps them.
type Staged struct {
	mu    sync.Mutex
	files map[ports.ConversationID]map[string]ports.CodeFile
}

var _ ports.StagedFiles = (*Staged)(nil)

// Put implements ports.StagedFiles.
func (staged *Staged) Put(conversation ports.ConversationID, handle string, file ports.CodeFile) {
	staged.mu.Lock()
	defer staged.mu.Unlock()
	if staged.files == nil {
		staged.files = map[ports.ConversationID]map[string]ports.CodeFile{}
	}
	if staged.files[conversation] == nil {
		staged.files[conversation] = map[string]ports.CodeFile{}
	}
	staged.files[conversation][handle] = file
}

// Get implements ports.StagedFiles.
func (staged *Staged) Get(conversation ports.ConversationID, handle string) (ports.CodeFile, error) {
	staged.mu.Lock()
	defer staged.mu.Unlock()
	file, ok := staged.files[conversation][handle]
	if !ok {
		return ports.CodeFile{}, ports.ErrStagedNotFound
	}
	return file, nil
}

// DropConversation implements ports.StagedFiles.
func (staged *Staged) DropConversation(conversation ports.ConversationID) {
	staged.mu.Lock()
	defer staged.mu.Unlock()
	delete(staged.files, conversation)
}
