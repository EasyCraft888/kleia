package ports

import "errors"

// StagedFiles holds the files code runs produced (ADR 0087, "The tool:
// code.run"): in memory only, per conversation, by handle
// "run:<run id>/<name>", until a write tool writes one to the disk. A handle
// is valid only in the conversation of its run; the files of a conversation
// go when it is deleted, and all of them when Kleia quits. All conversations
// together keep a budget of bytes: past it, the oldest files go first.
type StagedFiles interface {
	// Put keeps file under handle for the conversation, replacing what the
	// handle held.
	Put(conversation ConversationID, handle string, file CodeFile)
	// Get returns the file of a handle staged in the conversation:
	// ErrStagedNotFound for an unknown handle, or one of another
	// conversation; ErrStagedExpired for one dropped over the budget.
	Get(conversation ConversationID, handle string) (CodeFile, error)
	// DropConversation forgets every file staged in the conversation.
	DropConversation(conversation ConversationID)
}

// ErrStagedNotFound means no file is staged under a handle in this
// conversation.
var ErrStagedNotFound = errors.New("no staged file under this handle")

// ErrStagedExpired means the file staged under a handle of this
// conversation was dropped to keep the staged files under their budget.
var ErrStagedExpired = errors.New("the staged file under this handle is no longer kept")

// StagedHandle is the handle of the output name of the run id.
func StagedHandle(runID, name string) string {
	return "run:" + runID + "/" + name
}
