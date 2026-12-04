package files

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func callMsg(id, name, args string) ports.Message {
	return ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{
		ports.ToolCallPart{ID: id, Name: name, Args: json.RawMessage(args)},
	}}
}

func resultMsg(id string, at time.Time, isErr bool, data string) ports.Message {
	res := ports.ToolResultPart{CallID: id, IsError: isErr}
	if data != "" {
		res.Data = json.RawMessage(data)
	}
	return ports.Message{Role: ports.RoleTool, At: at, Parts: []ports.Part{res}}
}

func TestConversationFiles(t *testing.T) {
	f := newFixture(t)
	a := f.write(t, "a.txt", "a")
	b := f.write(t, "dir/b.txt", "b")
	gone := filepath.Join(f.root, "gone.txt")
	t0 := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	conv := ports.Conversation{Messages: []ports.Message{
		{Role: ports.RoleUser, Parts: []ports.Part{
			ports.AttachmentPart{ID: "x", Name: "x.pdf", MediaType: "application/pdf", Size: 10},
			ports.AttachmentPart{ID: "y", Name: "y.png", MediaType: "image/png", Size: 20},
		}},
		callMsg("t1", CreateName, `{"path":"a.txt"}`),
		resultMsg("t1", t0, false, `{"path":`+q(a)+`}`),
		callMsg("t1", CreateName, `{"path":"gone.txt"}`), // id reused by a later turn
		resultMsg("t1", t0.Add(time.Minute), false, `{"path":`+q(gone)+`}`),
		callMsg("t2", CreateName, `{"path":"refused.txt"}`),
		resultMsg("t2", t0.Add(2*time.Minute), true, ""),
		callMsg("t3", ReadName, `{"path":"a.txt"}`),
		resultMsg("t3", t0.Add(3*time.Minute), false, `{"path":`+q(a)+`}`),
		// No data (saved before the view data): the arguments.
		callMsg("t4", MoveName, `{"from":"c.txt","to":`+q(b)+`}`),
		resultMsg("t4", t0.Add(4*time.Minute), false, ""),
		callMsg("t5", CreateName, `{"path":"a.txt"}`),
		resultMsg("t5", t0.Add(5*time.Minute), false, `{"path":`+q(a)+`}`),
		{Role: ports.RoleUser, Parts: []ports.Part{
			ports.AttachmentPart{ID: "x", Name: "x.pdf", MediaType: "application/pdf", Size: 10},
		}},
		resultMsg("orphan", t0, false, `{"path":"/nowhere"}`),
	}}
	got := f.deps.ConversationFiles(conv)
	want := ConversationFiles{
		Files: []ConversationFile{
			{Path: a, Exists: true, At: t0.Add(5 * time.Minute)},
			{Path: b, Exists: true, At: t0.Add(4 * time.Minute)},
			{Path: gone, Exists: false, At: t0.Add(time.Minute)},
		},
		Attachments: []ConversationAttachment{
			{ID: "x", Name: "x.pdf", MediaType: "application/pdf", Size: 10},
			{ID: "y", Name: "y.png", MediaType: "image/png", Size: 20},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}

	// Outside the allowed folders now: reported missing.
	f.settings.AllowedFolders = []string{filepath.Join(f.root, "dir")}
	got = f.deps.ConversationFiles(conv)
	if got.Files[0].Exists || !got.Files[1].Exists {
		t.Fatalf("after narrowing the folders: %+v", got.Files)
	}
	// Settings that cannot be read: nothing exists.
	f.settings.AllowedFolders = []string{""}
	for _, file := range f.deps.ConversationFiles(conv).Files {
		if file.Exists {
			t.Fatalf("%s reported existing", file.Path)
		}
	}
}

// The file of a writer (an artifact) is listed once, from the result's
// "path"; a tool that is no writer is not.
func TestConversationFilesOfWriters(t *testing.T) {
	fixture := newFixture(t)
	deck := fixture.write(t, "deck.pptx", "deck")
	quoted, _ := json.Marshal(deck)
	card := `{"id":"card","path":` + string(quoted) + `,"name":"deck.pptx"}`
	start := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	conversation := ports.Conversation{Messages: []ports.Message{
		callMsg("create", "artifact.create", `{"from":"run:x/deck.pptx","name":"deck.pptx"}`),
		resultMsg("create", start, false, card),
		callMsg("update", "artifact.update", `{"artifact":"card","from":"run:y/deck.pptx"}`),
		resultMsg("update", start.Add(time.Minute), false, card),
		callMsg("other", "notes.create", `{"path":"note.md"}`),
		resultMsg("other", start.Add(2*time.Minute), false, `{"path":"/note.md"}`),
	}}
	fixture.deps.Writers = []string{"artifact.create", "artifact.update"}
	got := fixture.deps.ConversationFiles(conversation).Files
	want := []ConversationFile{{Path: deck, Exists: true, At: start.Add(time.Minute)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}

	fixture.deps.Writers = nil
	if got := fixture.deps.ConversationFiles(conversation).Files; len(got) != 0 {
		t.Fatalf("without writers: %+v", got)
	}
}

func TestConversationFilesEmpty(t *testing.T) {
	got := Deps{}.ConversationFiles(ports.Conversation{Messages: []ports.Message{
		callMsg("t1", CreateName, `not json`),
		resultMsg("t1", time.Time{}, false, ""),
	}})
	if got.Files == nil || len(got.Files) != 0 || got.Attachments == nil || len(got.Attachments) != 0 {
		t.Fatalf("got %+v", got)
	}
	if exists(nil, os.TempDir()) {
		t.Fatal("no guard: nothing exists")
	}
}
