package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// An attachment part is stored as metadata only and read back as is.
func TestAttachmentPartRoundTrip(t *testing.T) {
	want := []ports.Part{ports.AttachmentPart{
		ID: strings.Repeat("ab", 32), Name: "report.pdf", MediaType: "application/pdf", Size: 1234, Kind: ports.AttachmentPDF,
		Pages: 12,
	}, ports.AttachmentPart{ID: strings.Repeat("cd", 32), Name: "talk.mp3", Kind: ports.AttachmentAudio, Duration: 3*time.Minute + 5*time.Second}}
	raw, err := encodeParts(want)
	if err != nil {
		t.Fatal(err)
	}
	var stored []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if _, ok := stored[0]["data"]; ok {
		t.Fatalf("bytes inlined: %s", raw)
	}
	got, err := decodeParts(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parts %+v, want %+v", got, want)
	}
}

func withAttachments(id ports.ConversationID, ids ...string) ports.Conversation {
	conversation := ports.Conversation{ID: id}
	for _, attachmentID := range ids {
		conversation.Messages = append(conversation.Messages, ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{
			ports.TextPart{Text: "see"}, ports.AttachmentPart{ID: attachmentID, Name: attachmentID + ".txt", Kind: ports.AttachmentText},
		}})
	}
	return conversation
}

// Delete returns the attachments of the conversation no other message
// references, once.
func TestDeleteReturnsOrphanAttachments(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	for _, conversation := range []ports.Conversation{
		withAttachments("a", "shared", "only-a", "only-a"),
		withAttachments("b", "shared"),
	} {
		if err := store.Save(ctx, conversation); err != nil {
			t.Fatal(err)
		}
	}
	references, err := store.AttachmentIDs(ctx)
	slices.Sort(references)
	if err != nil || !slices.Equal(references, []string{"only-a", "shared"}) {
		t.Errorf("references %v, %v", references, err)
	}
	orphans, err := store.Delete(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(orphans, []string{"only-a"}) {
		t.Errorf("orphans %v", orphans)
	}
	if _, err := store.Load(ctx, "a"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Errorf("load after delete: %v", err)
	}
	orphans, err = store.Delete(ctx, "b")
	if err != nil || !slices.Equal(orphans, []string{"shared"}) {
		t.Errorf("orphans %v, %v", orphans, err)
	}
	if _, err := store.Delete(ctx, "b"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func TestDeleteWithoutAttachments(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	if err := store.Save(ctx, sample()); err != nil {
		t.Fatal(err)
	}
	orphans, err := store.Delete(ctx, "c1")
	if err != nil || len(orphans) != 0 {
		t.Errorf("orphans %v, %v", orphans, err)
	}
	if summaries, err := store.Search(ctx, "comité"); err != nil || len(summaries) != 0 {
		t.Errorf("search after delete: %v, %v", summaries, err)
	}
}

func TestDeleteOnClosedStore(t *testing.T) {
	store, _ := openTest(t)
	_ = store.Close()
	if _, err := store.Delete(context.Background(), "a"); err == nil {
		t.Error("no error on a closed store")
	}
	if _, err := store.AttachmentIDs(context.Background()); err == nil {
		t.Error("no error listing the references of a closed store")
	}
}

// A text sent over the budget keeps its line count and how it reached the
// model; a summary's blob is referenced like the bytes, and orphaned with
// its conversation.
func TestAttachmentsSavedBeforeTheirMeasurementsDecodeToZero(t *testing.T) {
	// The shape of an attachment saved before E17-15.
	raw := `[{"type":"attachment","id":"a","name":"a.jpg","mediaType":"image/jpeg","size":900,"kind":"image"},` +
		`{"type":"attachment","id":"b","name":"b.log","kind":"text","lines":3,"derived":{"mode":"summary","id":"sum","chunks":1}}]`
	got, err := decodeParts([]byte(raw))
	if err != nil || len(got) != 2 {
		t.Fatalf("parts %+v (%v)", got, err)
	}
	image, document := got[0].(ports.AttachmentPart), got[1].(ports.AttachmentPart)
	if image.Width != 0 || image.Height != 0 || image.TextBytes != 0 || document.TextBytes != 0 || document.Derived == nil || document.Derived.Bytes != 0 {
		t.Errorf("parts %+v, %+v", image, document)
	}
}

func TestDerivedAttachments(t *testing.T) {
	want := []ports.Part{
		ports.AttachmentPart{ID: "a", Name: "a.log", Kind: ports.AttachmentText, Lines: 300,
			Derived: &ports.AttachmentDerived{Mode: ports.DerivedTruncated, Lines: 102}},
		ports.AttachmentPart{ID: "b", Name: "b.log", Kind: ports.AttachmentText, Lines: 1500, TextBytes: 48213,
			Derived: &ports.AttachmentDerived{Mode: ports.DerivedSummary, ID: "sum", Chunks: 8, Bytes: 1840}},
		ports.AttachmentPart{ID: "c", Name: "c.xlsx", Kind: ports.AttachmentOffice, TextBytes: 91000,
			Sheets: []ports.SheetCut{{Sheet: "Sales", Shown: 1000, Total: 5000}}},
		// The measurements that estimate the tokens (E17-15).
		ports.AttachmentPart{ID: "d", Name: "d.jpg", Kind: ports.AttachmentImage, Width: 4032, Height: 3024},
	}
	raw, err := encodeParts(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeParts(raw)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("parts %+v, want %+v (%v)", got, want, err)
	}
	store, _ := openTest(t)
	ctx := context.Background()
	conversation := ports.Conversation{ID: "c", Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: want}}}
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	if derived, err := store.SavedSummary(ctx, "b"); err != nil || derived == nil || *derived != *want[1].(ports.AttachmentPart).Derived {
		t.Errorf("saved summary %+v, %v", derived, err)
	}
	if derived, err := store.SavedSummary(ctx, "a"); err != nil || derived != nil {
		t.Errorf("truncated is no summary: %+v, %v", derived, err)
	}
	ids, err := store.AttachmentIDs(ctx)
	slices.Sort(ids)
	if err != nil || !slices.Equal(ids, []string{"a", "b", "c", "d", "sum"}) {
		t.Errorf("ids %v, %v", ids, err)
	}
	loaded, err := store.Load(ctx, "c")
	if err != nil || len(loaded.Messages) != 1 || !reflect.DeepEqual(loaded.Messages[0].Parts, want) {
		t.Fatalf("loaded %+v, want %+v (%v)", loaded.Messages, want, err)
	}
	orphans, err := store.Delete(ctx, "c")
	slices.Sort(orphans)
	if err != nil || !slices.Equal(orphans, []string{"a", "b", "c", "d", "sum"}) {
		t.Errorf("orphans %v, %v", orphans, err)
	}
}

// The transcript of an audio or video is kept with its attachment, its blob
// referenced like the bytes; a row saved before E17-13 loads without one.
func TestTranscribedAttachments(t *testing.T) {
	old, err := decodeParts([]byte(`[{"type":"attachment","id":"a","name":"a.mp3","kind":"audio","durationMs":6000}]`))
	if err != nil || len(old) != 1 || old[0].(ports.AttachmentPart).Transcript != nil {
		t.Fatalf("old row %+v (%v)", old, err)
	}
	want := []ports.Part{
		ports.AttachmentPart{ID: "a", Name: "a.mp3", Kind: ports.AttachmentAudio, Duration: 6 * time.Second, TextBytes: 40,
			Transcript: &ports.AttachmentTranscript{ID: "tr", Decoder: "ffmpeg-system"}},
		ports.AttachmentPart{ID: "v", Name: "v.mp4", Kind: ports.AttachmentVideo},
	}
	store, _ := openTest(t)
	ctx := context.Background()
	conversation := ports.Conversation{ID: "c", Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: want}}}
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	if got, err := store.SavedTranscript(ctx, "a"); err != nil || got == nil || *got != *want[0].(ports.AttachmentPart).Transcript {
		t.Errorf("saved transcript %+v, %v", got, err)
	}
	if got, err := store.SavedTranscript(ctx, "v"); err != nil || got != nil {
		t.Errorf("no transcript: %+v, %v", got, err)
	}
	loaded, err := store.Load(ctx, "c")
	if err != nil || !reflect.DeepEqual(loaded.Messages[0].Parts, want) {
		t.Fatalf("loaded %+v (%v)", loaded.Messages, err)
	}
	ids, err := store.AttachmentIDs(ctx)
	slices.Sort(ids)
	if err != nil || !slices.Equal(ids, []string{"a", "tr", "v"}) {
		t.Errorf("ids %v, %v", ids, err)
	}
	orphans, err := store.Delete(ctx, "c")
	slices.Sort(orphans)
	if err != nil || !slices.Equal(orphans, []string{"a", "tr", "v"}) {
		t.Errorf("orphans %v, %v", orphans, err)
	}
	_ = store.Close()
	if _, err := store.SavedTranscript(ctx, "a"); err == nil {
		t.Error("no error on a closed store")
	}
}
