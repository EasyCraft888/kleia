package wails

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Exporting a conversation as Markdown (F1-9): the interface renders the
// Markdown, Kleia opens the native save dialog, then writes the file with
// the files.create tool, through the security core. The path the user
// chose in the dialog is the approval of that one write (ADR 0092).

// ExportWriter writes an exported conversation: the files.create Command
// (*command.Command), wrapped by the security core.
type ExportWriter interface {
	Execute(ctx context.Context, invocation command.Invocation, arguments json.RawMessage) (command.Result, error)
}

// WithExportWriter gives Export the files.create tool; without it, Export
// fails.
func WithExportWriter(writer ExportWriter) ChatOption {
	return func(service *ChatService) { service.exportWriter = writer }
}

// exportArguments are the arguments of the files.create call of an export:
// the native dialog already asked whether to replace an existing file.
type exportArguments struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Overwrite bool   `json:"overwrite"`
}

// Export saves the conversation id as the Markdown the interface rendered.
// The native save dialog opens in the first folder the files tools may
// write in, proposing name (the title) made a safe Markdown file name; a
// cancelled dialog writes and records nothing. The file is written by
// files.create, as a call the user approved beforehand (ADR 0092): a
// "confirm" rule asks nothing more, a "forbidden" one refuses it with
// conversation.export_refused, a path outside the allowed folders or in
// Kleia's own folders is refused with the files tools' code, and any other
// failure is conversation.export_failed. An unknown conversation is
// conversation.not_found, before any dialog.
func (service *ChatService) Export(ctx context.Context, id, name, markdown string) error {
	if _, err := service.store.Load(ctx, ports.ConversationID(id)); err != nil {
		return fail(withID(err, id))
	}
	if service.saveDialog == nil || service.exportWriter == nil {
		return fail(errors.New("chat: export is not wired"))
	}
	path, err := service.saveDialog.SaveFile(ctx, service.exportDirectory(), SafeFileName(name+".md", "text/plain"))
	if err != nil {
		return fail(fmt.Errorf("chat: save dialog: %w", err))
	}
	if path == "" {
		return nil
	}
	arguments, err := json.Marshal(exportArguments{Path: path, Content: markdown, Overwrite: true})
	if err != nil {
		return fail(fmt.Errorf("chat: export arguments: %w", err))
	}
	invocation := command.Invocation{
		Conversation: ports.ConversationID(id),
		Chain:        []ports.Caller{{Kind: ports.CallerUser, ID: "user"}},
		UserApproved: true,
	}
	result, err := service.exportWriter.Execute(ctx, invocation, arguments)
	if err != nil {
		return fail(fmt.Errorf("chat: export: %w", err))
	}
	return fail(exportOutcome(result, filepath.Base(path)))
}

// exportDirectory is the folder the save dialog opens in: the first folder
// the files tools may write in; "" (the system's default) when there is
// none.
func (service *ChatService) exportDirectory() string {
	if service.settings == nil {
		return ""
	}
	if folders := service.settings().Folders(); len(folders) > 0 {
		return folders[0]
	}
	return ""
}

// exportOutcome is the error of the files.create call of an export, nil
// when the file was written: the call's own code when it has one, else
// conversation.export_refused for a call the rules refused and
// conversation.export_failed for any other failure, naming the file.
func exportOutcome(result command.Result, name string) error {
	if result.Error != nil {
		return result.Error
	}
	switch result.Status {
	case command.StatusSuccess:
		return nil
	case command.StatusForbidden, command.StatusRejected:
		return fmt.Errorf("chat: %w", errcode.New(errcode.ConversationExportRefused, "name", name))
	default:
		return fmt.Errorf("chat: %w", errcode.New(errcode.ConversationExportFailed, "name", name))
	}
}
