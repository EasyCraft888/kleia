package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// recordingDialog is the native save dialog: it answers path and records
// where it opened and the name it proposed.
type recordingDialog struct {
	path      string
	directory []string
	names     []string
}

func (dialog *recordingDialog) SaveFile(_ context.Context, directory, name string) (string, error) {
	dialog.directory = append(dialog.directory, directory)
	dialog.names = append(dialog.names, name)
	return dialog.path, nil
}

// scriptedWriter is files.create: it records its calls and answers result,
// or err.
type scriptedWriter struct {
	result      command.Result
	err         error
	invocations []command.Invocation
	arguments   []json.RawMessage
}

func (writer *scriptedWriter) Execute(_ context.Context, invocation command.Invocation, arguments json.RawMessage) (command.Result, error) {
	writer.invocations = append(writer.invocations, invocation)
	writer.arguments = append(writer.arguments, arguments)
	return writer.result, writer.err
}

// exportService is a chat service over one conversation, the allowed
// folders folders, the dialog and the writer.
func exportService(folders []string, dialog wails.SaveDialog, writer wails.ExportWriter) *wails.ChatService {
	settings := func() ports.Settings { return ports.Settings{AllowedFolders: folders} }
	return wails.NewChatService(nil, savedStore{}, nil, nil, settings, wails.WithSaveDialog(dialog), wails.WithExportWriter(writer))
}

// The dialog opens in the first allowed folder, proposing the title made a
// safe Markdown file name; the file is written by files.create, as a call
// the user approved beforehand, replacing an existing file.
func TestExportWritesWhereTheUserChose(t *testing.T) {
	documents := filepath.Join(t.TempDir(), "Documents")
	destination := filepath.Join(documents, "plan.md")
	dialog := &recordingDialog{path: destination}
	writer := &scriptedWriter{result: command.Result{Status: command.StatusSuccess}}
	service := exportService([]string{documents, "/projects"}, dialog, writer)

	if err := service.Export(context.Background(), "c", "Q3: plan", "# Q3: plan\n"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dialog.directory, []string{documents}) || !slices.Equal(dialog.names, []string{"Q3 plan.md"}) {
		t.Errorf("dialog opened in %v proposing %v", dialog.directory, dialog.names)
	}
	if len(writer.invocations) != 1 {
		t.Fatalf("%d write(s)", len(writer.invocations))
	}
	invocation := writer.invocations[0]
	if invocation.Conversation != "c" || !invocation.UserApproved || invocation.Contaminated || invocation.CallID != "" ||
		!slices.Equal(invocation.Chain, []ports.Caller{{Kind: ports.CallerUser, ID: "user"}}) {
		t.Errorf("invocation %+v", invocation)
	}
	var arguments map[string]any
	if err := json.Unmarshal(writer.arguments[0], &arguments); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"path": destination, "content": "# Q3: plan\n", "overwrite": true}
	if !maps.Equal(arguments, want) {
		t.Errorf("arguments %v, want %v", arguments, want)
	}
}

// Without an allowed folder, the dialog opens in the system's default; a
// cancelled dialog writes nothing.
func TestACancelledExportWritesNothing(t *testing.T) {
	dialog := &recordingDialog{}
	writer := &scriptedWriter{}
	if err := exportService(nil, dialog, writer).Export(context.Background(), "c", "", "x"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dialog.directory, []string{""}) || len(writer.invocations) != 0 {
		t.Errorf("dialog in %v, %d write(s)", dialog.directory, len(writer.invocations))
	}
	// No settings at all: the system's default too.
	service := wails.NewChatService(nil, savedStore{}, nil, nil, nil, wails.WithSaveDialog(dialog), wails.WithExportWriter(writer))
	if err := service.Export(context.Background(), "c", "Trip", "x"); err != nil || dialog.directory[1] != "" {
		t.Errorf("without settings: %v, %v", err, dialog.directory)
	}
}

// The result of files.create gives the export its code: the call's own
// when it has one, else refused or failed, naming the file.
func TestExportResultCodes(t *testing.T) {
	outside := errcode.New(errcode.FilesOutsideFolders, "path", "/desktop/Trip.md")
	cases := []struct {
		name   string
		result command.Result
		code   errcode.Code
		params map[string]string
	}{
		{"forbidden", command.Result{Status: command.StatusForbidden}, errcode.ConversationExportRefused, map[string]string{"name": "Trip.md"}},
		{"rejected", command.Result{Status: command.StatusRejected}, errcode.ConversationExportRefused, map[string]string{"name": "Trip.md"}},
		{"coded", command.Result{Status: command.StatusInvalidArgs, Error: outside}, errcode.FilesOutsideFolders, map[string]string{"path": "/desktop/Trip.md"}},
		{"failed", command.Result{Status: command.StatusFailed}, errcode.ConversationExportFailed, map[string]string{"name": "Trip.md"}},
		{"timeout", command.Result{Status: command.StatusTimeout}, errcode.ConversationExportFailed, map[string]string{"name": "Trip.md"}},
	}
	for _, testCase := range cases {
		writer := &scriptedWriter{result: testCase.result}
		err := exportService(nil, &recordingDialog{path: "/desktop/Trip.md"}, writer).Export(context.Background(), "c", "Trip", "x")
		code, params := sentCodeParameters(t, err)
		if code != string(testCase.code) || !maps.Equal(params, testCase.params) {
			t.Errorf("%s: %s %v", testCase.name, code, params)
		}
	}
}

// An unknown conversation opens no dialog; a missing dialog or writer, a
// failing dialog or a failing core are internal errors.
func TestExportFailures(t *testing.T) {
	ctx := context.Background()
	dialog := &recordingDialog{path: "/documents/Trip.md"}
	service := wails.NewChatService(nil, savedStore{err: ports.ErrConversationNotFound}, nil, nil, nil,
		wails.WithSaveDialog(dialog), wails.WithExportWriter(&scriptedWriter{}))
	if code, params := sentCodeParameters(t, service.Export(ctx, "gone", "Trip", "x")); code != string(errcode.ConversationNotFound) || params["id"] != "gone" {
		t.Errorf("unknown conversation: %s %v", code, params)
	}
	if len(dialog.names) != 0 {
		t.Error("the dialog opened for an unknown conversation")
	}

	services := map[string]*wails.ChatService{
		"no writer":      wails.NewChatService(nil, savedStore{}, nil, nil, nil, wails.WithSaveDialog(dialog)),
		"no dialog":      wails.NewChatService(nil, savedStore{}, nil, nil, nil, wails.WithExportWriter(&scriptedWriter{})),
		"failing dialog": exportService(nil, failingDialog{}, &scriptedWriter{}),
		"failing core":   exportService(nil, dialog, &scriptedWriter{err: errors.New("journal unavailable")}),
	}
	for name, failing := range services {
		if code, _ := sentCodeParameters(t, failing.Export(ctx, "c", "Trip", "x")); code != string(errcode.Internal) {
			t.Errorf("%s: %s", name, code)
		}
	}
}
