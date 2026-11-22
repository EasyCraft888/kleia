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
