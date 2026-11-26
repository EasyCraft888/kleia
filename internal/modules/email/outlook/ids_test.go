package outlook

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
)

// folders answers the folder tree: Inbox, Projects and its child Kleia;
// each listing of messages a page at a time, through @odata.nextLink.
func folders(t *testing.T, g **graph, messages map[string][]map[string]any) func(w http.ResponseWriter, r *http.Request) {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1.0/me/")
		switch path {
		case "mailFolders/inbox":
			writeJSON(w, 200, map[string]any{"id": "F-inbox"})
			return
		case "mailFolders":
			writeJSON(w, 200, map[string]any{"value": []map[string]any{
				{"id": "F-inbox", "displayName": "Inbox", "childFolderCount": 0},
				{"id": "F-projects", "displayName": "Projects", "childFolderCount": 1},
			}})
			return
		case "mailFolders/F-projects/childFolders":
			writeJSON(w, 200, map[string]any{"value": []map[string]any{{"id": "F-kleia", "displayName": "Kleia", "childFolderCount": 0}}})
			return
		}
		folder, ok := strings.CutSuffix(strings.TrimPrefix(path, "mailFolders/"), "/messages")
		list, known := messages[folder]
		if !ok || !known {
			writeJSON(w, 404, map[string]any{"error": map[string]string{"code": "ErrorItemNotFound"}})
			return
		}
		page := map[string]any{}
		switch {
		case len(list) <= 1:
			page["value"] = list
		case r.URL.Query().Get("$skiptoken") == "":
			page["value"] = list[:1]
			page["@odata.nextLink"] = (*g).URL + r.URL.Path + "?$skiptoken=1"
		default:
			page["value"] = list[1:]
		}
		writeJSON(w, 200, page)
	}
}

func graphMsg(id, folder, date string) map[string]any {
	return map[string]any{
		"id": id, "parentFolderId": folder, "receivedDateTime": date,
		"from": map[string]any{"emailAddress": map[string]string{"name": "Bob", "address": "bob@example.test"}},
	}
}

func TestListIDsListsTheNamedFoldersExactlyWithImmutableIDs(t *testing.T) {
	var g *graph
	g = newGraph(t, folders(t, &g, map[string][]map[string]any{
		"F-inbox":    {graphMsg("I1", "F-inbox", "2026-03-13T10:00:00Z"), graphMsg("I2", "F-inbox", "2026-03-09T10:00:00Z")},
		"F-projects": {graphMsg("P1", "F-projects", "2026-03-14T10:00:00Z")},
		"F-kleia":    {graphMsg("K1", "F-kleia", "2026-03-15T10:00:00Z")},
	}))
	mb, _ := New(acc, allowed, g.opts()...)
	got, err := mb.ListIDs(context.Background(), email.IDQuery{
		Mailboxes: []string{"Inbox", "Projects/Kleia", "Nope"}, Since: time.Date(2026, 1, 1, 18, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range got {
		ids = append(ids, string(e.ID)+" "+strings.Join(e.Folders, ","))
	}
	if !slices.Equal(ids, []string{"I1 INBOX", "I2 INBOX", "K1 Projects/Kleia"}) {
		t.Fatalf("entries %q", ids)
	}
	if got[0].From.Email != "bob@example.test" || !got[0].Date.Equal(time.Date(2026, 3, 13, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("entry %+v", got[0])
	}
	for i, c := range g.calls() {
		if !strings.Contains(g.request(i).Header.Get("Prefer"), `IdType="ImmutableId"`) {
			t.Errorf("%s without immutable ids", c)
		}
		if strings.Contains(c, "/messages?$filter") && !strings.Contains(c, "$filter=receivedDateTime%20ge%202026-01-01T00%3A00%3A00Z") {
			t.Errorf("listing %s", c)
		}
		if strings.Contains(c, "/messages?$filter") && !strings.Contains(c, "$select=id%2Cfrom%2CreceivedDateTime%2CparentFolderId%2CchangeKey") {
			t.Errorf("listing %s", c)
		}
	}
}

func TestListIDsOfEveryFolder(t *testing.T) {
	var g *graph
	g = newGraph(t, folders(t, &g, map[string][]map[string]any{
		"F-inbox": {graphMsg("I1", "F-inbox", "2026-03-13T10:00:00Z")}, "F-projects": {}, "F-kleia": {graphMsg("K1", "F-kleia", "2026-03-15T10:00:00Z")},
	}))
	mb, _ := New(acc, allowed, g.opts()...)
	got, err := mb.ListIDs(context.Background(), email.IDQuery{})
	if err != nil || len(got) != 2 || got[1].Folders[0] != "Projects/Kleia" {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, c := range g.calls() {
		if strings.Contains(c, "$filter") {
			t.Errorf("no since, yet %s", c)
		}
	}
	folders, err := mb.Folders(context.Background())
	if err != nil || !slices.Equal(folders, []string{"INBOX", "Projects", "Projects/Kleia"}) {
		t.Errorf("folders %q, %v", folders, err)
	}
}

func TestListIDsSkipsAFolderGoneAndRefusesANextPageOffGraph(t *testing.T) {
	var g *graph
	g = newGraph(t, folders(t, &g, map[string][]map[string]any{"F-inbox": {graphMsg("I1", "F-inbox", "2026-03-13T10:00:00Z")}}))
	mb, _ := New(acc, allowed, g.opts()...)
	got, err := mb.ListIDs(context.Background(), email.IDQuery{})
	if err != nil || len(got) != 1 {
		t.Fatalf("a folder gone: %+v, %v", got, err)
	}
	off := newGraph(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"value": []map[string]any{}, "@odata.nextLink": "https://elsewhere.test/v1.0/me/mailFolders?$skiptoken=1"})
	})
	mb, _ = New(acc, allowed, off.opts()...)
	if _, err := mb.Folders(context.Background()); !errors.Is(err, errOffHost) {
		t.Errorf("off host: %v", err)
	}
	if calls := off.calls(); len(calls) != 2 || strings.Contains(strings.Join(calls, " "), "skiptoken") {
		t.Errorf("calls %q: the next page off Graph must not be asked", calls)
	}
}

func TestListIDsErrors(t *testing.T) {
	for status, want := range map[int]error{401: email.ErrAuthFailed, 404: email.ErrAuthFailed, 429: email.ErrUnreachable} {
		g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, status, nil) })
		mb, _ := New(acc, allowed, g.opts()...)
		if _, err := mb.ListIDs(context.Background(), email.IDQuery{}); !errors.Is(err, want) {
			t.Errorf("%d: %v, want %v", status, err, want)
		}
	}
	g := newGraph(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/messages") {
			writeJSON(w, 429, nil)
			return
		}
		writeJSON(w, 200, map[string]any{"value": []map[string]any{{"id": "F-inbox", "displayName": "Inbox"}}})
	})
	mb, _ := New(acc, allowed, g.opts()...)
	if _, err := mb.ListIDs(context.Background(), email.IDQuery{}); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("429 on messages: %v", err)
	}
}

// A localized inbox ("Boîte de réception") is INBOX, so a rule on INBOX keeps
// it: otherwise the source would list nothing and its mail be forgotten.
func TestTheInboxIsINBOXInEveryLanguage(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/v1.0/me/") {
		case "mailFolders/inbox":
			writeJSON(w, 200, map[string]any{"id": "F-inbox"})
		case "mailFolders":
			writeJSON(w, 200, map[string]any{"value": []map[string]any{
				{"id": "F-inbox", "displayName": "Boîte de réception"}, {"id": "F-sent", "displayName": "Éléments envoyés"},
			}})
		case "mailFolders/F-inbox/messages":
			writeJSON(w, 200, map[string]any{"value": []map[string]any{graphMsg("I1", "F-inbox", "2026-03-13T10:00:00Z")}})
		default:
			writeJSON(w, 404, map[string]any{"error": map[string]string{"code": "ErrorItemNotFound"}})
		}
	})
	mb, _ := New(acc, allowed, g.opts()...)
	got, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"INBOX"}})
	if err != nil || len(got) != 1 || !slices.Equal(got[0].Folders, []string{"INBOX"}) {
		t.Fatalf("%+v, %v", got, err)
	}
	folders, err := mb.Folders(context.Background())
	if err != nil || !slices.Equal(folders, []string{"INBOX", "Éléments envoyés"}) {
		t.Errorf("folders %q, %v", folders, err)
	}
}

// With no folder named, Deleted Items and Junk Email, and the folders under
// them, are left out: a mail deleted in a client is forgotten. Named, they
// are listed; the settings offer them all.
func TestListIDsOfEveryFolderLeavesOutTheTrashAndTheSpam(t *testing.T) {
	notFound := func(w http.ResponseWriter) {
		writeJSON(w, 404, map[string]any{"error": map[string]string{"code": "ErrorItemNotFound"}})
	}
	g := newGraph(t, func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1.0/me/")
		switch path {
		case "mailFolders/inbox":
			writeJSON(w, 200, map[string]any{"id": "F-inbox"})
			return
		case "mailFolders/deleteditems":
			writeJSON(w, 200, map[string]any{"id": "F-deleted"})
			return
		case "mailFolders/junkemail":
			writeJSON(w, 200, map[string]any{"id": "F-junk"})
			return
		case "mailFolders":
			writeJSON(w, 200, map[string]any{"value": []map[string]any{
				{"id": "F-inbox", "displayName": "Inbox"},
				{"id": "F-deleted", "displayName": "Deleted Items", "childFolderCount": 1},
				{"id": "F-junk", "displayName": "Junk Email"},
				{"id": "F-drafts", "displayName": "Drafts"},
			}})
			return
		case "mailFolders/F-deleted/childFolders":
			writeJSON(w, 200, map[string]any{"value": []map[string]any{{"id": "F-old", "displayName": "Old"}}})
			return
		}
		folder, ok := strings.CutSuffix(strings.TrimPrefix(path, "mailFolders/"), "/messages")
		if !ok {
			notFound(w)
			return
		}
		writeJSON(w, 200, map[string]any{"value": []map[string]any{graphMsg("M-"+folder, folder, "2026-03-13T10:00:00Z")}})
	})
	mb, _ := New(acc, allowed, g.opts()...)
	ctx := context.Background()
	folders := func(q email.IDQuery) string {
		t.Helper()
		got, err := mb.ListIDs(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range got {
			out = append(out, e.Folders...)
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	if got := folders(email.IDQuery{}); got != "Drafts,INBOX" {
		t.Errorf("every folder: %s", got)
	}
	if got := folders(email.IDQuery{Mailboxes: []string{"Deleted Items", "Junk Email", "Deleted Items/Old"}}); got != "Deleted Items,Deleted Items/Old,Junk Email" {
		t.Errorf("named: %s", got)
	}
	all, err := mb.Folders(ctx)
	if err != nil || strings.Join(all, ",") != "Deleted Items,Deleted Items/Old,Drafts,INBOX,Junk Email" {
		t.Errorf("folders %q, %v", all, err)
	}
	// A failure to resolve the trash fails the listing: nothing is
	// forgotten, and the trash is never listed instead.
	failing := newGraph(t, func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/v1.0/me/") {
		case "mailFolders/inbox":
			writeJSON(w, 200, map[string]any{"id": "F-inbox"})
		case "mailFolders":
			writeJSON(w, 200, map[string]any{"value": []map[string]any{{"id": "F-inbox", "displayName": "Inbox"}}})
		default:
			writeJSON(w, 503, nil)
		}
	})
	mb, _ = New(acc, allowed, failing.opts()...)
	if _, err := mb.ListIDs(ctx, email.IDQuery{}); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("trash unresolved: %v", err)
	}
}

// An edited draft keeps its immutable id: its changeKey is the entry's
// version, so the pass reads its new text.
func TestListIDsGivesTheChangeKeyAsVersion(t *testing.T) {
	key := "CQAAABYAAAA-v1"
	g := newGraph(t, func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/v1.0/me/") {
		case "mailFolders/inbox":
			writeJSON(w, 200, map[string]any{"id": "F-inbox"})
		case "mailFolders":
			writeJSON(w, 200, map[string]any{"value": []map[string]any{{"id": "F-drafts", "displayName": "Drafts"}}})
		case "mailFolders/F-drafts/messages":
			msg := graphMsg("D1", "F-drafts", "2026-03-13T10:00:00Z")
			msg["changeKey"] = key
			writeJSON(w, 200, map[string]any{"value": []map[string]any{msg}})
		default:
			writeJSON(w, 404, map[string]any{"error": map[string]string{"code": "ErrorItemNotFound"}})
		}
	})
	mb, _ := New(acc, allowed, g.opts()...)
	got, err := mb.ListIDs(context.Background(), email.IDQuery{})
	if err != nil || len(got) != 1 || got[0].Version != "CQAAABYAAAA-v1" {
		t.Fatalf("%+v, %v", got, err)
	}
	key = "CQAAABYAAAA-v2"
	again, err := mb.ListIDs(context.Background(), email.IDQuery{})
	if err != nil || len(again) != 1 || again[0].ID != got[0].ID || again[0].Version == got[0].Version {
		t.Errorf("edited: %+v, %v", again, err)
	}
}
