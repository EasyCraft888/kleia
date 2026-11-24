package attachment_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// memBlobs is an in-memory AttachmentStore.
type memBlobs struct {
	blobs   map[string][]byte
	failPut error
	failDel error
}

func (m *memBlobs) Put(_ context.Context, data []byte) (string, error) {
	if m.failPut != nil {
		return "", m.failPut
	}
	id := string(data)
	m.blobs[id] = data
	return id, nil
}

func (m *memBlobs) Get(_ context.Context, id string) ([]byte, error) {
	b, ok := m.blobs[id]
	if !ok {
		return nil, ports.ErrAttachmentNotFound
	}
	return b, nil
}

func (m *memBlobs) Has(_ context.Context, id string) (bool, error) {
	_, ok := m.blobs[id]
	return ok, nil
}

func (m *memBlobs) List(context.Context) ([]ports.StoredBlob, error) {
	var out []ports.StoredBlob
	for id := range m.blobs {
		out = append(out, ports.StoredBlob{ID: id})
	}
	return out, nil
}

func (m *memBlobs) Delete(_ context.Context, id string) error {
	if m.failDel != nil {
		return m.failDel
	}
	delete(m.blobs, id)
	return nil
}

// convs is a ConversationStore whose Delete returns fixed orphans.
type convs struct {
	ports.ConversationStore
	orphans []string
	err     error
}

func (c convs) Delete(context.Context, ports.ConversationID) ([]string, error) {
	return c.orphans, c.err
}

func (c convs) AttachmentIDs(context.Context) ([]string, error) { return nil, c.err }

func code(t *testing.T, err error) *errcode.Error {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok {
		t.Fatalf("not a coded error: %v", err)
	}
	return coded
}

func TestAdd(t *testing.T) {
	blobs := &memBlobs{blobs: map[string][]byte{}}
	parts, err := attachment.Add(context.Background(), blobs, ports.AttachmentLimits{}, nil, attachment.File{Name: "notes.md", Data: []byte("# Notes")})
	if err != nil {
		t.Fatal(err)
	}
	want := ports.AttachmentPart{ID: "# Notes", Name: "notes.md", MediaType: "text/plain; charset=utf-8", Size: 7, Kind: ports.AttachmentText, Lines: 1, TextBytes: 7}
	if len(parts) != 1 || !reflect.DeepEqual(parts[0], want) {
		t.Errorf("parts %+v", parts)
	}
}

func TestAddRefusalsStoreNothing(t *testing.T) {
	blobs := &memBlobs{blobs: map[string][]byte{}}
	ctx := context.Background()
	limits := ports.AttachmentLimits{MaxFileBytes: 3, MaxCount: 2, MaxMessageBytes: 5}
	file := func(name, data string) attachment.File { return attachment.File{Name: name, Data: []byte(data)} }
	accepted := []ports.AttachmentPart{{Name: "a", Size: 3}}

	_, err := attachment.Add(ctx, blobs, limits, nil, file("ok.txt", "ok"), file("big.txt", "four"))
	if c := code(t, err); c.Code != errcode.AttachmentTooLarge || c.Params["size"] != "4" || c.Params["limit"] != "3" || c.Params["name"] != "big.txt" {
		t.Errorf("too large: %v", err)
	}
	_, err = attachment.Add(ctx, blobs, limits, nil, file("x.bin", "\x00"))
	if c := code(t, err); c.Code != errcode.AttachmentBinary || c.Params["name"] != "x.bin" || len(c.Params) != 1 {
		t.Errorf("binary: %v", err)
	}
	_, err = attachment.Add(ctx, blobs, limits, nil, file("x.txt", "\xff\xfe\x00"))
	if c := code(t, err); c.Code != errcode.AttachmentBinary {
		t.Errorf("utf-16 of odd length: %v", err)
	}
	_, err = attachment.Add(ctx, blobs, ports.AttachmentLimits{}, nil, file("a", "PK\x03\x04"))
	if c := code(t, err); c.Code != errcode.AttachmentUnsupportedType || c.Params["mediaType"] != "application/zip" {
		t.Errorf("unsupported: %v", err)
	}
	_, err = attachment.Add(ctx, blobs, limits, accepted, file("b", "b"), file("c", "c"))
	if c := code(t, err); c.Code != errcode.AttachmentTooMany || c.Params["count"] != "3" || c.Params["limit"] != "2" {
		t.Errorf("too many: %v", err)
	}
	_, err = attachment.Add(ctx, blobs, limits, accepted, file("b", "bbb"))
	if c := code(t, err); c.Code != errcode.AttachmentMessageTooLarge || c.Params["size"] != "6" || c.Params["limit"] != "5" {
		t.Errorf("message too large: %v", err)
	}
	if len(blobs.blobs) != 0 {
		t.Errorf("stored: %v", blobs.blobs)
	}
	blobs.failPut = errors.New("disk full")
	if _, err = attachment.Add(ctx, blobs, ports.AttachmentLimits{}, nil, file("a.txt", "a")); !errors.Is(err, blobs.failPut) {
		t.Errorf("store failure: %v", err)
	}
}

func TestDefaults(t *testing.T) {
	d := attachment.DefaultLimits()
	if d.MaxFileBytes != 32<<20 || d.MaxCount != 10 || d.MaxMessageBytes != 64<<20 {
		t.Errorf("defaults %+v", d)
	}
	parts := make([]ports.AttachmentPart, 11)
	if c := code(t, attachment.CheckMessage(ports.AttachmentLimits{}, parts)); c.Code != errcode.AttachmentTooMany || c.Params["limit"] != "10" {
		t.Errorf("zero limits do not take the defaults: %v", c)
	}
}

func TestCheckMessage(t *testing.T) {
	limits := ports.AttachmentLimits{MaxFileBytes: 10, MaxCount: 2, MaxMessageBytes: 15}
	ok := []ports.AttachmentPart{{Size: 10}, {Size: 5}}
	if err := attachment.CheckMessage(limits, ok); err != nil {
		t.Errorf("within limits: %v", err)
	}
	if c := code(t, attachment.CheckMessage(limits, []ports.AttachmentPart{{Size: 1}, {Size: 1}, {Size: 1}})); c.Code != errcode.AttachmentTooMany || c.Params["count"] != "3" {
		t.Errorf("too many: %v", c)
	}
	if c := code(t, attachment.CheckMessage(limits, []ports.AttachmentPart{{Name: "a", Size: 11}})); c.Code != errcode.AttachmentTooLarge || c.Params["name"] != "a" {
		t.Errorf("too large: %v", c)
	}
	if c := code(t, attachment.CheckMessage(limits, []ports.AttachmentPart{{Size: 10}, {Size: 6}})); c.Code != errcode.AttachmentMessageTooLarge || c.Params["size"] != "16" || c.Params["limit"] != "15" {
		t.Errorf("message too large: %v", c)
	}
}

func TestDeleteConversation(t *testing.T) {
	ctx := context.Background()
	blobs := &memBlobs{blobs: map[string][]byte{"a": nil, "b": nil, "kept": nil}}
	del := func(c convs) error { return attachment.NewKeeper(c, blobs, nil).DeleteConversation(ctx, "c") }
	if err := del(convs{orphans: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if len(blobs.blobs) != 1 {
		t.Errorf("blobs %v", blobs.blobs)
	}
	if c := code(t, del(convs{err: ports.ErrConversationNotFound})); c.Code != errcode.ConversationNotFound || c.Params["id"] != "c" {
		t.Errorf("not found: %v", c)
	}
	locked := errors.New("locked")
	if err := del(convs{err: locked}); !errors.Is(err, locked) {
		t.Errorf("store failure: %v", err)
	}
	blobs.failDel = errors.New("busy")
	if err := del(convs{orphans: []string{"kept"}}); !errors.Is(err, blobs.failDel) {
		t.Errorf("blob failure: %v", err)
	}
}

// The delete hook hears of a conversation once it is gone, before its
// blobs, on a context the caller's cancel does not reach; not of one the
// store failed to delete.
func TestDeleteConversationHook(t *testing.T) {
	blobs := &memBlobs{blobs: map[string][]byte{"a": nil}}
	var heard []ports.ConversationID
	var blobsLeft int
	var hookErr error
	hook := attachment.WithOnConversationDeleted(func(ctx context.Context, id ports.ConversationID) {
		heard = append(heard, id)
		blobsLeft, hookErr = len(blobs.blobs), ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	k := attachment.NewKeeper(convs{orphans: []string{"a"}}, blobs, nil, hook)
	cancel()
	_ = k.DeleteConversation(ctx, "c")
	if len(heard) != 1 || heard[0] != "c" || blobsLeft != 1 || hookErr != nil {
		t.Errorf("heard %v, blobs left %d, ctx %v; want c before its blob, not cancelled", heard, blobsLeft, hookErr)
	}
	heard = nil
	_ = attachment.NewKeeper(convs{err: ports.ErrConversationNotFound}, blobs, nil, hook).DeleteConversation(context.Background(), "x")
	if len(heard) != 0 {
		t.Errorf("heard %v for a conversation not deleted", heard)
	}
}
