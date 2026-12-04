package files

import (
	"encoding/json"
	"os"
	"slices"
	"time"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// ConversationFile is a path a conversation wrote: the file a successful
// files.create created, the destination of a successful files.move, or the
// file of one of the Deps.Writers (an artifact).
type ConversationFile struct {
	Path string
	// Exists: the path is still there and readable through the folder rules
	// of the current settings. A path removed, moved away, or outside the
	// allowed folders now is reported as not existing, nothing more.
	Exists bool
	// At is when the call's result was added to the conversation (zero:
	// unknown).
	At time.Time
}

// ConversationAttachment is a file the user attached to a message of the
// conversation.
type ConversationAttachment struct {
	ID        string
	Name      string
	MediaType string
	Size      int64
}

// ConversationFiles are the files a conversation produced or received, for
// the Files tab of the conversation panel (E26-7).
type ConversationFiles struct {
	// Files are newest first, one per path (its newest write).
	Files []ConversationFile
	// Attachments are newest first, one per attachment id.
	Attachments []ConversationAttachment
}

// written is a path written by a successful call, at its position in the
// conversation.
type written struct {
	path string
	at   time.Time
}

// ConversationFiles derives from the stored messages of a conversation the
// paths its successful files.create, files.move and Deps.Writers calls wrote
// and the files
// attached to its user messages; nothing else is stored. Each path is
// checked, read-only, through the guard built from the current settings.
//
// A path moved away by a later files.move stays listed (reported missing):
// the list is what the conversation wrote, the existence check tells the
// rest.
func (d Deps) ConversationFiles(c ports.Conversation) ConversationFiles {
	paths := writtenPaths(c.Messages, d.Writers)
	out := ConversationFiles{Files: []ConversationFile{}, Attachments: attachments(c.Messages)}
	g, err := d.Guard()
	if err != nil {
		g = nil // the settings cannot be read: no path is reported existing
	}
	seen := make(map[string]bool, len(paths))
	for i := len(paths) - 1; i >= 0; i-- {
		p := paths[i]
		if seen[p.path] {
			continue
		}
		seen[p.path] = true
		out.Files = append(out.Files, ConversationFile{Path: p.path, Exists: exists(g, p.path), At: p.at})
	}
	return out
}

// writtenPaths are the paths written by the successful files.create,
// files.move and writers calls, oldest first. A result is paired with the latest
// preceding call of its id (an id can come back in a later turn).
func writtenPaths(msgs []ports.Message, writers []string) []written {
	var out []written
	calls := map[string]ports.ToolCallPart{}
	for _, m := range msgs {
		for _, part := range m.Parts {
			switch p := part.(type) {
			case ports.ToolCallPart:
				calls[p.ID] = p
			case ports.ToolResultPart:
				call, ok := calls[p.CallID]
				if !ok {
					continue
				}
				delete(calls, p.CallID)
				if p.IsError {
					continue // failed, refused, not executed
				}
				if path := writtenPath(call, p, writers); path != "" {
					out = append(out, written{path: path, at: m.At})
				}
			}
		}
	}
	return out
}

// writtenPath is the path a successful call wrote. The result's data holds
// the resolved path the tool actually wrote, so an approval the user edited
// (ADR 0023) is followed; a result saved without data falls back to the
// arguments the model asked for, which may be relative and miss such an edit.
func writtenPath(call ports.ToolCallPart, res ports.ToolResultPart, writers []string) string {
	var v struct {
		Path string `json:"path"` // files.create: CreateResult, or its arguments
		To   string `json:"to"`   // files.move: MoveResult, or its arguments
	}
	src := res.Data
	if len(src) == 0 {
		src = call.Args
	}
	if json.Unmarshal(src, &v) != nil {
		return ""
	}
	switch {
	case call.Name == CreateName, slices.Contains(writers, call.Name):
		return v.Path
	case call.Name == MoveName:
		return v.To
	}
	return ""
}

// exists checks a path through the guard, then on disk.
func exists(g *fsguard.Guard, path string) bool {
	if g == nil {
		return false
	}
	resolved, err := g.Check(path, fsguard.Read)
	if err != nil {
		return false
	}
	_, err = os.Stat(resolved)
	return err == nil
}

// attachments are the files attached to the user messages, newest first, one
// per id.
func attachments(msgs []ports.Message) []ConversationAttachment {
	out := []ConversationAttachment{}
	seen := map[string]bool{}
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role != ports.RoleUser {
			continue
		}
		for j := len(m.Parts) - 1; j >= 0; j-- {
			a, ok := m.Parts[j].(ports.AttachmentPart)
			if !ok || seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			out = append(out, ConversationAttachment{ID: a.ID, Name: a.Name, MediaType: a.MediaType, Size: a.Size})
		}
	}
	return out
}
