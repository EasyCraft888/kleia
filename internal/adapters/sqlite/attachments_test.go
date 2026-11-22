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
	c := ports.Conversation{ID: id}
	for _, a := range ids {
		c.Messages = append(c.Messages, ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{
			ports.TextPart{Text: "see"}, ports.AttachmentPart{ID: a, Name: a + ".txt", Kind: ports.AttachmentText},
		}})
	}
	return c
}

// Delete returns the attachments of the conversation no other message
// references, once.
func TestDeleteReturnsOrphanAttachments(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	for _, c := range []ports.Conversation{
		withAttachments("a", "shared", "only-a", "only-a"),
		withAttachments("b", "shared"),
	} {
		if err := s.Save(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	refs, err := s.AttachmentIDs(ctx)
	slices.Sort(refs)
	if err != nil || !slices.Equal(refs, []string{"only-a", "shared"}) {
		t.Errorf("references %v, %v", refs, err)
	}
	orphans, err := s.Delete(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(orphans, []string{"only-a"}) {
		t.Errorf("orphans %v", orphans)
	}
	if _, err := s.Load(ctx, "a"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Errorf("load after delete: %v", err)
	}
	orphans, err = s.Delete(ctx, "b")
	if err != nil || !slices.Equal(orphans, []string{"shared"}) {
		t.Errorf("orphans %v, %v", orphans, err)
	}
	if _, err := s.Delete(ctx, "b"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func TestDeleteWithoutAttachments(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	if err := s.Save(ctx, sample()); err != nil {
		t.Fatal(err)
	}
	orphans, err := s.Delete(ctx, "c1")
	if err != nil || len(orphans) != 0 {
		t.Errorf("orphans %v, %v", orphans, err)
	}
	if res, err := s.Search(ctx, "comité"); err != nil || len(res) != 0 {
		t.Errorf("search after delete: %v, %v", res, err)
	}
}

func TestDeleteOnClosedStore(t *testing.T) {
	s, _ := openTest(t)
	_ = s.Close()
	if _, err := s.Delete(context.Background(), "a"); err == nil {
		t.Error("no error on a closed store")
	}
	if _, err := s.AttachmentIDs(context.Background()); err == nil {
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
	img, doc := got[0].(ports.AttachmentPart), got[1].(ports.AttachmentPart)
	if img.Width != 0 || img.Height != 0 || img.TextBytes != 0 || doc.TextBytes != 0 || doc.Derived == nil || doc.Derived.Bytes != 0 {
		t.Errorf("parts %+v, %+v", img, doc)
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
	s, _ := openTest(t)
	ctx := context.Background()
	c := ports.Conversation{ID: "c", Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: want}}}
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	if d, err := s.SavedSummary(ctx, "b"); err != nil || d == nil || *d != *want[1].(ports.AttachmentPart).Derived {
		t.Errorf("saved summary %+v, %v", d, err)
	}
	if d, err := s.SavedSummary(ctx, "a"); err != nil || d != nil {
		t.Errorf("truncated is no summary: %+v, %v", d, err)
	}
	ids, err := s.AttachmentIDs(ctx)
	slices.Sort(ids)
	if err != nil || !slices.Equal(ids, []string{"a", "b", "c", "d", "sum"}) {
		t.Errorf("ids %v, %v", ids, err)
	}
	loaded, err := s.Load(ctx, "c")
	if err != nil || len(loaded.Messages) != 1 || !reflect.DeepEqual(loaded.Messages[0].Parts, want) {
		t.Fatalf("loaded %+v, want %+v (%v)", loaded.Messages, want, err)
	}
	orphans, err := s.Delete(ctx, "c")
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
			Transcript: &ports.AttachmentTranscript{ID: "tr", Decoder: "ffmpeg-downloaded"}},
		ports.AttachmentPart{ID: "v", Name: "v.mp4", Kind: ports.AttachmentVideo},
	}
	s, _ := openTest(t)
	ctx := context.Background()
	c := ports.Conversation{ID: "c", Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: want}}}
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SavedTranscript(ctx, "a"); err != nil || got == nil || *got != *want[0].(ports.AttachmentPart).Transcript {
		t.Errorf("saved transcript %+v, %v", got, err)
	}
	if got, err := s.SavedTranscript(ctx, "v"); err != nil || got != nil {
		t.Errorf("no transcript: %+v, %v", got, err)
	}
	loaded, err := s.Load(ctx, "c")
	if err != nil || !reflect.DeepEqual(loaded.Messages[0].Parts, want) {
		t.Fatalf("loaded %+v (%v)", loaded.Messages, err)
	}
	ids, err := s.AttachmentIDs(ctx)
	slices.Sort(ids)
	if err != nil || !slices.Equal(ids, []string{"a", "tr", "v"}) {
		t.Errorf("ids %v, %v", ids, err)
	}
	orphans, err := s.Delete(ctx, "c")
	slices.Sort(orphans)
	if err != nil || !slices.Equal(orphans, []string{"a", "tr", "v"}) {
		t.Errorf("orphans %v, %v", orphans, err)
	}
	_ = s.Close()
	if _, err := s.SavedTranscript(ctx, "a"); err == nil {
		t.Error("no error on a closed store")
	}
}
