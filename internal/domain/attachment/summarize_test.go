package attachment_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func summaryOf(text string, calls *int) attachment.SummarizeFunc {
	return func(_ context.Context, got string) (attachment.Summary, error) {
		*calls++
		return attachment.Summary{Text: text + " of " + got, Chunks: 2}, nil
	}
}

func TestSummarizeOnceAndClaimTheChoice(t *testing.T) {
	ctx := context.Background()
	blobs := newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(newMemConvs(), blobs, nil)
	if _, err := k.Register(ctx, text("a.txt", "a")); err != nil {
		t.Fatal(err)
	}
	ref := ports.AttachmentRef{ID: "a", Name: "a.txt"}
	if got, err := k.Text(ctx, ref); err != nil || got != "a" {
		t.Fatalf("text: %q, %v", got, err)
	}
	// No summary yet.
	if c := code(t, func() error {
		_, err := k.Claim([]ports.AttachmentRef{{ID: "a", Name: "a.txt", Overflow: ports.OverflowSummarize}})
		return err
	}()); c.Code != errcode.AttachmentSummaryMissing || c.Params["name"] != "a.txt" {
		t.Errorf("missing: %v", c)
	}
	calls := 0
	d, err := k.Summarize(ctx, ref, summaryOf("summary", &calls))
	want := ports.AttachmentDerived{Mode: ports.DerivedSummary, ID: "summary of a", Chunks: 2, Bytes: 12}
	if err != nil || d != want || !blobs.has("summary of a") {
		t.Fatalf("summarize: %+v, %v", d, err)
	}
	if again, err := k.Summarize(ctx, ref, summaryOf("other", &calls)); err != nil || again != want || calls != 1 {
		t.Errorf("summarized twice: %+v, %v, %d calls", again, err, calls)
	}
	parts, err := k.Claim([]ports.AttachmentRef{{ID: "a", Name: "a.txt", Overflow: ports.OverflowSummarize}})
	if err != nil || parts[0].Derived == nil || *parts[0].Derived != want {
		t.Fatalf("claim summary: %+v, %v", parts, err)
	}
	k.Release(ctx, refs("a"), false)
	parts, err = k.Claim([]ports.AttachmentRef{{ID: "a", Name: "a.txt", Overflow: ports.OverflowTruncate}})
	if err != nil || *parts[0].Derived != (ports.AttachmentDerived{Mode: ports.DerivedTruncated}) {
		t.Fatalf("claim truncate: %+v, %v", parts, err)
	}
	k.Release(ctx, refs("a"), false)
	if c := code(t, func() error {
		_, err := k.Claim([]ports.AttachmentRef{{ID: "a", Name: "a.txt", Overflow: "other"}})
		return err
	}()); c.Code != errcode.CommandInvalidArguments {
		t.Errorf("unknown choice: %v", c)
	}
	// The summary goes with the bytes when the user removes the file.
	if err := k.Unregister(ctx, "a", "a.txt"); err != nil {
		t.Fatal(err)
	}
	if blobs.has("a") || blobs.has("summary of a") {
		t.Errorf("left %v", blobs.blobs)
	}
}

func TestSummarizeRefusals(t *testing.T) {
	ctx := context.Background()
	blobs := newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(newMemConvs(), blobs, nil)
	calls := 0
	if c := code(t, func() error {
		_, err := k.Summarize(ctx, ports.AttachmentRef{ID: "x", Name: "x"}, summaryOf("s", &calls))
		return err
	}()); c.Code != errcode.AttachmentNotFound {
		t.Errorf("unknown: %v", c)
	}
	if c := code(t, func() error { _, err := k.Text(ctx, ports.AttachmentRef{ID: "x", Name: "x"}); return err }()); c.Code != errcode.AttachmentNotFound {
		t.Errorf("unknown text: %v", c)
	}
	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82"
	if _, err := k.Register(ctx, text("p.png", png), text("a.txt", "a")); err != nil {
		t.Fatal(err)
	}
	if c := code(t, func() error { _, err := k.Text(ctx, ports.AttachmentRef{ID: png, Name: "p.png"}); return err }()); c.Code != errcode.AttachmentBinary {
		t.Errorf("not text: %v", c)
	}
	failing := func(context.Context, string) (attachment.Summary, error) {
		return attachment.Summary{}, errors.New("model down")
	}
	ref := ports.AttachmentRef{ID: "a", Name: "a.txt"}
	if c := code(t, func() error { _, err := k.Summarize(ctx, ref, failing); return err }()); c.Code != errcode.AttachmentSummaryFailed || c.Params["name"] != "a.txt" {
		t.Errorf("failed: %v", c)
	}
	cancelled, cancel := context.WithCancel(ctx)
	stop := func(context.Context, string) (attachment.Summary, error) {
		cancel()
		return attachment.Summary{}, errors.New("stopped")
	}
	if _, err := k.Summarize(cancelled, ref, stop); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	// Removed while it is summarized: no summary is kept.
	removing := func(context.Context, string) (attachment.Summary, error) {
		_ = k.Unregister(ctx, "a", "a.txt")
		return attachment.Summary{Text: "late"}, nil
	}
	if c := code(t, func() error { _, err := k.Summarize(ctx, ref, removing); return err }()); c.Code != errcode.AttachmentNotFound {
		t.Errorf("removed: %v", c)
	}
	if blobs.has("late") {
		t.Error("the late summary is kept")
	}
	// The bytes gone from the store.
	if _, err := k.Register(ctx, text("b.txt", "b")); err != nil {
		t.Fatal(err)
	}
	_ = blobs.Delete(ctx, "b")
	if c := code(t, func() error { _, err := k.Text(ctx, ports.AttachmentRef{ID: "b", Name: "b.txt"}); return err }()); c.Code != errcode.AttachmentNotFound {
		t.Errorf("blob gone: %v", c)
	}
}

// A summary sent with its message is referenced by it; one never sent is
// deleted with the bytes, at quit, or left to the sweep while held.
func TestDerivedBlobsLifecycle(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	blobs := newLockedBlobs(now.Add(-2 * time.Hour))
	convs := newMemConvs()
	k := attachment.NewKeeper(convs, blobs, nil)
	calls := 0
	for _, f := range []attachment.File{text("a.txt", "a"), text("b.txt", "b")} {
		if _, err := k.Register(ctx, f); err != nil {
			t.Fatal(err)
		}
		if _, err := k.Summarize(ctx, ports.AttachmentRef{ID: string(f.Data), Name: f.Name}, summaryOf("s", &calls)); err != nil {
			t.Fatal(err)
		}
	}
	// Held: the sweep keeps both summaries.
	if err := k.Sweep(ctx, now, time.Hour); err != nil || !blobs.has("s of a") || !blobs.has("s of b") {
		t.Fatalf("sweep: %v, %v", err, blobs.blobs)
	}
	// a is sent truncated: its summary, unreferenced, goes.
	if _, err := k.Claim(refs("a")); err != nil {
		t.Fatal(err)
	}
	convs.save("c1", "a")
	k.Release(ctx, refs("a"), true)
	if !blobs.has("a") || blobs.has("s of a") {
		t.Errorf("after save: %v", blobs.blobs)
	}
	// b is never sent: its summary goes at quit.
	if err := k.Discard(ctx); err != nil || blobs.has("b") || blobs.has("s of b") {
		t.Errorf("discard: %v, %v", err, blobs.blobs)
	}
	// A summary saved with its message stays, and goes with the conversation.
	if _, err := k.Register(ctx, text("c.txt", "c")); err != nil {
		t.Fatal(err)
	}
	ref := ports.AttachmentRef{ID: "c", Name: "c.txt", Overflow: ports.OverflowSummarize}
	if _, err := k.Summarize(ctx, ref, summaryOf("s", &calls)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Claim([]ports.AttachmentRef{ref}); err != nil {
		t.Fatal(err)
	}
	convs.save("c2", "c", "s of c")
	k.Release(ctx, []ports.AttachmentRef{ref}, true)
	if err := k.Sweep(ctx, now, time.Hour); err != nil || !blobs.has("s of c") {
		t.Fatalf("referenced summary swept: %v", err)
	}
	if err := k.DeleteConversation(ctx, "c2"); err != nil || blobs.has("c") || blobs.has("s of c") {
		t.Errorf("delete: %v, %v", err, blobs.blobs)
	}
}

// A summary made by another call meanwhile is kept; the new blob goes.
func TestConcurrentSummariesKeepTheFirst(t *testing.T) {
	ctx := context.Background()
	blobs := newLockedBlobs(time.Time{})
	k := attachment.NewKeeper(newMemConvs(), blobs, nil)
	if _, err := k.Register(ctx, text("a.txt", "a")); err != nil {
		t.Fatal(err)
	}
	ref := ports.AttachmentRef{ID: "a", Name: "a.txt"}
	calls := 0
	outer := func(ctx context.Context, got string) (attachment.Summary, error) {
		if _, err := k.Summarize(ctx, ref, summaryOf("first", &calls)); err != nil {
			return attachment.Summary{}, err
		}
		return attachment.Summary{Text: "second of " + got, Chunks: 1}, nil
	}
	d, err := k.Summarize(ctx, ref, outer)
	if err != nil || d.ID != "first of a" || blobs.has("second of a") || !blobs.has("first of a") {
		t.Errorf("kept %+v, %v, blobs %v", d, err, blobs.blobs)
	}
}

// The same bytes attached again after a message sent their summary reuse
// it, while its blob is stored: nothing is billed again.
func TestSavedSummaryIsReused(t *testing.T) {
	ctx := context.Background()
	blobs := newLockedBlobs(time.Time{})
	convs := newMemConvs()
	saved := ports.AttachmentDerived{Mode: ports.DerivedSummary, ID: "old", Chunks: 3}
	convs.summaries = map[string]ports.AttachmentDerived{"a": saved}
	k := attachment.NewKeeper(convs, blobs, nil)
	if _, err := k.Register(ctx, text("a.txt", "a")); err != nil {
		t.Fatal(err)
	}
	ref := ports.AttachmentRef{ID: "a", Name: "a.txt"}
	calls := 0
	// Its blob is gone: summarized again.
	if d, err := k.Summarize(ctx, ref, summaryOf("new", &calls)); err != nil || d.ID != "new of a" || calls != 1 {
		t.Fatalf("blob gone: %+v, %v", d, err)
	}
	_ = k.Unregister(ctx, "a", "a.txt")
	_, _ = blobs.Put(ctx, []byte("old"))
	if _, err := k.Register(ctx, text("a.txt", "a")); err != nil {
		t.Fatal(err)
	}
	if d, err := k.Summarize(ctx, ref, summaryOf("new", &calls)); err != nil || d != saved || calls != 1 {
		t.Errorf("reused: %+v, %v, %d calls", d, err, calls)
	}
}

// The session is told the attachments no one holds any more.
func TestOnForget(t *testing.T) {
	ctx := context.Background()
	k := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), nil)
	var forgotten []string
	k.OnForget(func(id string) { forgotten = append(forgotten, id) })
	if _, err := k.Register(ctx, text("a.txt", "a"), text("b.txt", "b")); err != nil {
		t.Fatal(err)
	}
	_ = k.Unregister(ctx, "a", "a.txt")
	_ = k.Discard(ctx)
	if fmt.Sprint(forgotten) != "[a b]" {
		t.Errorf("forgotten %v", forgotten)
	}
}

func TestPeekReadsTheChoicesWithoutClaiming(t *testing.T) {
	ctx := context.Background()
	k := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Time{}), nil)
	if _, err := k.Register(ctx, text("a.txt", "a")); err != nil {
		t.Fatal(err)
	}
	summarized := ports.AttachmentRef{ID: "a", Name: "a.txt", Overflow: ports.OverflowSummarize}
	if c := code(t, func() error { _, err := k.Peek([]ports.AttachmentRef{summarized}); return err }()); c.Code != errcode.AttachmentSummaryMissing {
		t.Errorf("no summary: %v", c)
	}
	if c := code(t, func() error { _, err := k.Peek([]ports.AttachmentRef{{ID: "b", Name: "b.txt"}}); return err }()); c.Code != errcode.AttachmentNotFound {
		t.Errorf("unknown: %v", c)
	}
	calls := 0
	if _, err := k.Summarize(ctx, summarized, summaryOf("summary", &calls)); err != nil {
		t.Fatal(err)
	}
	parts, err := k.Peek([]ports.AttachmentRef{summarized, {ID: "a", Name: "a.txt", Overflow: ports.OverflowTruncate}})
	if err != nil || len(parts) != 2 || parts[0].Derived.Bytes != 12 || parts[1].Derived.Mode != ports.DerivedTruncated {
		t.Fatalf("peek: %+v, %v", parts, err)
	}
	// Peeked twice, still claimable.
	if _, err := k.Claim([]ports.AttachmentRef{summarized}); err != nil {
		t.Errorf("claim after peek: %v", err)
	}
}
