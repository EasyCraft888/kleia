package imap

import (
	"bufio"
	"context"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/email"
)

// writeCommands are the IMAP commands that change a server's state, or may.
var writeCommands = []string{
	"SELECT", "STORE", "APPEND", "COPY", "MOVE", "EXPUNGE", "CREATE", "DELETE", "RENAME", "SUBSCRIBE", "UNSUBSCRIBE",
}

// commands are the commands the server received, in order, read from the
// raw wire: "<tag> <command> …" from the client, "UID" folded into its
// command; untagged answers, continuations, status replies and literal
// lines are left out.
func commands(wire string) []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(wire))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 || f[0] == "*" || f[0] == "+" || !strings.HasPrefix(f[0], "T") {
			continue
		}
		cmd := strings.ToUpper(f[1])
		if cmd == "UID" && len(f) > 2 {
			cmd = strings.ToUpper(f[2])
		}
		switch cmd {
		case "OK", "NO", "BAD":
			continue
		}
		out = append(out, cmd)
	}
	return out
}

func count(cmds []string, name string) int {
	n := 0
	for _, c := range cmds {
		if c == name {
			n++
		}
	}
	return n
}

// TestMailboxNeverWrites: the commands the server receives over List,
// Search, Get, Headers and Check hold no write (ADR 0017: SentFolder is the
// only one; ADR 0019: the lookup of a reply only reads).
func TestMailboxNeverWrites(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", multipartMessage(), false, received)
	m, _ := fs.mailbox(t)
	ctx := context.Background()
	list, err := m.List(ctx, email.Query{})
	if err != nil || len(list) != 1 {
		t.Fatalf("list %v, %v", list, err)
	}
	if _, err := m.Search(ctx, email.SearchQuery{Text: "lunch"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Headers(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := m.Check(ctx); err != nil {
		t.Fatal(err)
	}
	cmds := commands(fs.wire.String())
	if count(cmds, "LOGIN") != 5 || count(cmds, "EXAMINE") < 5 {
		t.Fatalf("the wire was not read: %v", cmds)
	}
	for _, w := range writeCommands {
		if n := count(cmds, w); n != 0 {
			t.Errorf("the mailbox sent %s %d time(s): %v", w, n, cmds)
		}
	}
}

// TestSentFolderWritesOnlyOneAppend: saving the copy sends exactly one
// APPEND and no other write.
func TestSentFolderWritesOnlyOneAppend(t *testing.T) {
	fs := newServer(t, modeTLS)
	if err := fs.user.Create("Sent", nil); err != nil {
		t.Fatal(err)
	}
	f := fs.sentFolder(t, "")
	if err := f.Save(context.Background(), []byte(plainMessage("copy", "", "hello"))); err != nil {
		t.Fatal(err)
	}
	cmds := commands(fs.wire.String())
	for _, w := range writeCommands {
		want := 0
		if w == "APPEND" {
			want = 1
		}
		if n := count(cmds, w); n != want {
			t.Errorf("%s sent %d time(s), want %d: %v", w, n, want, cmds)
		}
	}
}
