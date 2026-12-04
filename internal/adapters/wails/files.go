package wails

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// FilePreview is a text file as the preview of the side panel shows it.
type FilePreview struct {
	Path string `json:"path"` // resolved absolute path
	Name string `json:"name"`
	Size int64  `json:"size"` // size of the whole file, in bytes
	// Content is the text, at most files.MaxReadBytes.
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
	// Downloaded marks a file that came from the Internet: the interface
	// shows it as untrusted data.
	Downloaded bool `json:"downloaded"`
}

// FilesService previews the files the user clicks in a result of the files
// module. It is a direct action of the user: read-only, through the same
// folder rules as the module, nothing is sent to the model.
type FilesService struct {
	dependencies files.Deps
	// conversations are the conversations, incognito ones included (the history
	// store); nil: ConversationFiles knows none.
	conversations ports.ConversationStore
	// views are the tokens of the images and PDFs the side panel shows; nil:
	// View serves none, they open in their application.
	views *FileViews
	// opener opens a file in its default application; nil: Open fails.
	opener FileOpener
	// manager shows a file in its folder; nil: ShowInFolder fails.
	manager FileManager
}

// FilesOption configures a FilesService.
type FilesOption func(*FilesService)

// WithFileViews gives View the tokens of FileViewRoute, served by
// FileViewHandler on the same views.
func WithFileViews(views *FileViews) FilesOption {
	return func(service *FilesService) { service.views = views }
}

// WithFileActions gives Open the system's default application and
// ShowInFolder the file manager.
func WithFileActions(opener FileOpener, manager FileManager) FilesOption {
	return func(service *FilesService) { service.opener, service.manager = opener, manager }
}

// NewFilesService creates the service on the files module's dependencies
// and the conversation store.
func NewFilesService(dependencies files.Deps, conversations ports.ConversationStore, options ...FilesOption) *FilesService {
	service := &FilesService{dependencies: dependencies, conversations: conversations}
	for _, option := range options {
		option(service)
	}
	return service
}

// ConversationFile is a path a conversation wrote (files.create, or the
// destination of files.move).
type ConversationFile struct {
	Path string `json:"path"`
	// Exists: the path is still there, within the allowed folders.
	Exists bool `json:"exists"`
	// At is an RFC 3339 date; absent when unknown.
	At string `json:"at,omitempty"`
}

// ConversationAttachment is a file the user attached to the conversation.
type ConversationAttachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"` // MIME type
	Size int64  `json:"size"` // bytes
}

// ConversationFiles is what the Files tab of the conversation panel lists.
type ConversationFiles struct {
	Files       []ConversationFile       `json:"files"`
	Attachments []ConversationAttachment `json:"attachments"`
}

// ConversationFiles lists the files a conversation wrote and the ones the
// user attached to it, newest first, derived from its stored messages. An
// unknown conversation is the error code conversation.not_found.
func (service *FilesService) ConversationFiles(ctx context.Context, id string) (ConversationFiles, error) {
	if service.conversations == nil {
		return ConversationFiles{}, fail(withID(ports.ErrConversationNotFound, id))
	}
	conversation, err := service.conversations.Load(ctx, ports.ConversationID(id))
	if err != nil {
		return ConversationFiles{}, fail(withID(err, id))
	}
	got := service.dependencies.ConversationFiles(conversation)
	out := ConversationFiles{
		Files:       make([]ConversationFile, 0, len(got.Files)),
		Attachments: make([]ConversationAttachment, 0, len(got.Attachments)),
	}
	for _, file := range got.Files {
		row := ConversationFile{Path: file.Path, Exists: file.Exists}
		if !file.At.IsZero() {
			row.At = file.At.Format(time.RFC3339)
		}
		out.Files = append(out.Files, row)
	}
	for _, attachment := range got.Attachments {
		out.Attachments = append(out.Attachments, ConversationAttachment{ID: attachment.ID, Name: attachment.Name, Type: attachment.MediaType, Size: attachment.Size})
	}
	return out, nil
}

// Preview reads a text file of the allowed folders. A refusal is an error
// code: files.no_folder, files.outside_folders, files.protected_zone,
// files.not_found or files.not_text.
func (service *FilesService) Preview(path string) (FilePreview, error) {
	result, err := service.dependencies.Preview(path)
	if err != nil {
		return FilePreview{}, fail(previewError(err))
	}
	return FilePreview{
		Path: result.Path, Name: filepath.Base(result.Path), Size: result.Size,
		Content: result.Content, Truncated: result.Truncated, Downloaded: result.Downloaded,
	}, nil
}

// previewError gives a failed preview its code; any other error stays
// internal.
func previewError(err error) error {
	var code errcode.Code
	switch {
	case errors.Is(err, fsguard.ErrNoFolder):
		code = errcode.FilesNoFolder
	case errors.Is(err, fsguard.ErrProtected):
		code = errcode.FilesProtectedZone
	case errors.Is(err, files.ErrRefused):
		code = errcode.FilesOutsideFolders
	case errors.Is(err, files.ErrNotText):
		code = errcode.FilesNotText
	case errors.Is(err, fs.ErrNotExist):
		code = errcode.FilesNotFound
	default:
		return err
	}
	return errcode.Wrap(code, err)
}
