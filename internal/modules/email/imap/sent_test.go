package imap

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"

	"github.com/easycraft/kleia/internal/modules/email"
)

// sentFolder returns the Sent folder of the server's account, trusting it.
func (fs *fakeServer) sentFolder(t *testing.T, fallback string) *SentFolder {
	t.Helper()
	f, err := NewSentFolder(fs.account, &secrets{value: testPassword}, fallback, WithRootCAs(fs.root))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// TestSentFolderSavesToTheFallback: without SPECIAL-USE, the copy goes,
// marked read, to the mailbox of the fallback name, matched exactly.
func TestSentFolderSavesToTheFallback(t *testing.T) {
	fs := newServer(t, modeTLS)
	for _, name := range []string{"sent", "Envoyés"} {
		if err := fs.user.Create(name, nil); err != nil {
			t.Fatal(err)
		}
	}
	msg := []byte(strings.ReplaceAll(plainMessage("copy", "", "hello"), "\n", "\r\n"))
	if err := fs.sentFolder(t, "Envoyés").Save(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	st, err := fs.user.Status("Envoyés", &imap.StatusOptions{NumMessages: true, NumUnseen: true})
	if err != nil || *st.NumMessages != 1 || *st.NumUnseen != 0 {
		t.Fatalf("status %+v, %v", st, err)
	}
	if st, _ := fs.user.Status("sent", &imap.StatusOptions{NumMessages: true}); *st.NumMessages != 0 {
		t.Errorf("a near name was used: %d message(s) in \"sent\"", *st.NumMessages)
	}
}

// TestSentFolderSavedDespiteAFailedLogout: once the APPEND is accepted the
// copy is in the folder; a LOGOUT that fails after it does not report it
// failed.
func TestSentFolderSavedDespiteAFailedLogout(t *testing.T) {
	fs := newServer(t, modeTLSDropLogout)
	if err := fs.user.Create("Sent", nil); err != nil {
		t.Fatal(err)
	}
	msg := []byte(strings.ReplaceAll(plainMessage("copy", "", "hello"), "\n", "\r\n"))
	if err := fs.sentFolder(t, "").Save(context.Background(), msg); err != nil {
		t.Fatalf("saved, then LOGOUT dropped: %v", err)
	}
	st, err := fs.user.Status("Sent", &imap.StatusOptions{NumMessages: true})
	if err != nil || *st.NumMessages != 1 {
		t.Fatalf("status %+v, %v", st, err)
	}
	// Without the APPEND accepted, the same dropped LOGOUT is no success.
	fs.refuseAppend.Store(true)
	if err := fs.sentFolder(t, "").Save(context.Background(), msg); !errors.Is(err, email.ErrSentCopyRefused) {
		t.Errorf("refused: %v", err)
	}
}

func TestSentFolderFailures(t *testing.T) {
	ctx := context.Background()
	msg := []byte("Subject: x\r\n\r\nx\r\n")

	// No Sent mailbox and no fallback: not found, nothing created.
	fs := newServer(t, modeTLS)
	err := fs.sentFolder(t, "").Save(ctx, msg)
	if !errors.Is(err, email.ErrSentFolderNotFound) || !strings.Contains(err.Error(), `"Sent"`) {
		t.Errorf("missing folder: %v", err)
	}
	if cmds := commands(fs.wire.String()); slices.Contains(cmds, "CREATE") || slices.Contains(cmds, "APPEND") {
		t.Errorf("commands %v", cmds)
	}

	// A NO to APPEND is a refusal, the server's text dropped.
	fs = newServer(t, modeTLS)
	if err := fs.user.Create("Sent", nil); err != nil {
		t.Fatal(err)
	}
	fs.refuseAppend.Store(true)
	err = fs.sentFolder(t, "Sent").Save(ctx, msg)
	if !errors.Is(err, email.ErrSentCopyRefused) || strings.Contains(err.Error(), "secret server text") {
		t.Errorf("refused: %v", err)
	}

	// Bad credentials.
	fs.refuseAppend.Store(false)
	fs.loginErr.Store(&imap.Error{Type: imap.StatusResponseTypeNo, Text: "nope"})
	if err := fs.sentFolder(t, "Sent").Save(ctx, msg); !errors.Is(err, email.ErrAuthFailed) {
		t.Errorf("login refused: %v", err)
	}

	// An invalid account is refused before connecting.
	if _, err := NewSentFolder(email.Account{}, &secrets{}, "Sent"); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("invalid account: %v", err)
	}
}
