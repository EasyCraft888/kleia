package outlook

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/email"
)

var (
	_ email.IDLister     = (*Mailbox)(nil)
	_ email.FolderLister = (*Mailbox)(nil)
)

// idsPage is how many messages one page of a listing of ids asks for:
// Graph's maximum for messages.
const idsPage = 1000

// foldersPage is how many folders one page of a folder listing asks for.
const foldersPage = 100

// folderNode is a mail folder: its id, its path, the display names from
// the top joined by "/" (Projects/Kleia), and its parent's id ("" at the
// top).
type folderNode struct {
	id, path, parent string
}

// errNoFolder: a folder is gone since it was listed.
var errNoFolder = errors.New("outlook: no such folder")

// errOffHost: Graph gave a next page on another host; the token is never
// sent there.
var errOffHost = errors.New("outlook: a next page off Graph's host")

// pages calls r and the pages that follow it (@odata.nextLink), and visits
// every item. A 404 is missing.
func pages[T any](ctx context.Context, c *client, r request, missing error, visit func(T)) error {
	for {
		var page struct {
			Value    []T    `json:"value"`
			NextLink string `json:"@odata.nextLink"`
		}
		if err := c.do(ctx, r, &page, nil); err != nil {
			return readError(err, missing)
		}
		for _, v := range page.Value {
			visit(v)
		}
		if page.NextLink == "" {
			return nil
		}
		if !c.sameOrigin(page.NextLink) {
			return errOffHost
		}
		r = request{method: http.MethodGet, link: page.NextLink, prefer: r.prefer}
	}
}

// sameOrigin tells whether link is on the scheme and host of Graph's base
// URL.
func (c *client) sameOrigin(link string) bool {
	base, err := url.Parse(c.base)
	if err != nil {
		return false
	}
	u, err := url.Parse(link)
	return err == nil && u.Scheme == base.Scheme && u.Host == base.Host
}

// tree is every mail folder of the account, child folders included, top
// folders first. The inbox is named INBOX whatever its display name
// ("Boîte de réception"), as IMAP and Gmail name it, so a rule on INBOX
// keeps it in every language.
func (m *Mailbox) tree(ctx context.Context) ([]folderNode, error) {
	var inbox struct {
		ID string `json:"id"`
	}
	q := url.Values{"$select": {"id"}}
	if err := m.c.do(ctx, request{method: http.MethodGet, path: "mailFolders/inbox", query: q}, &inbox, nil); err != nil {
		return nil, readError(err, email.ErrAuthFailed)
	}
	var out []folderNode
	queue := []folderNode{{}} // the root
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		// A 404 on the top folders is the mailbox Graph cannot reach, as
		// readError says of the account.
		path, missing := "mailFolders", email.ErrAuthFailed
		if parent.id != "" {
			path, missing = "mailFolders/"+url.PathEscape(parent.id)+"/childFolders", errNoFolder
		}
		q := url.Values{"$select": {"id,displayName,childFolderCount"}, "$top": {strconv.Itoa(foldersPage)}}
		var children []folderNode
		err := pages(ctx, m.c, request{method: http.MethodGet, path: path, query: q}, missing, func(f struct {
			ID               string `json:"id"`
			DisplayName      string `json:"displayName"`
			ChildFolderCount int    `json:"childFolderCount"`
		}) {
			if !messageIDRe.MatchString(f.ID) || f.DisplayName == "" {
				return
			}
			node := folderNode{id: f.ID, path: f.DisplayName, parent: parent.id}
			if f.ID == inbox.ID {
				node.path = "INBOX"
			}
			if parent.path != "" {
				node.path = parent.path + "/" + f.DisplayName
			}
			out = append(out, node)
			if f.ChildFolderCount > 0 {
				children = append(children, node)
			}
		})
		switch {
		case errors.Is(err, errNoFolder):
			continue // gone since its parent was listed
		case err != nil:
			return nil, err
		}
		queue = append(queue, children...)
	}
	return out, nil
}

// Folders are the paths of the account's mail folders, child folders
// included (Projects/Kleia), for the settings (ADR 0068).
func (m *Mailbox) Folders(ctx context.Context) ([]string, error) {
	tree, err := m.tree(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(tree))
	for _, f := range tree {
		out = append(out, f.path)
	}
	slices.Sort(out)
	return out, nil
}

// withoutTrash is the tree but the well-known folders left out and the
// folders under them. A mailbox without one of them leaves nothing out
// for it.
func (m *Mailbox) withoutTrash(ctx context.Context, tree []folderNode) ([]folderNode, error) {
	out := map[string]bool{}
	for _, name := range leftOut {
		var f struct {
			ID string `json:"id"`
		}
		q := url.Values{"$select": {"id"}}
		err := m.c.do(ctx, request{method: http.MethodGet, path: "mailFolders/" + name, query: q}, &f, nil)
		switch err = readError(err, errNoFolder); {
		case errors.Is(err, errNoFolder):
			continue
		case err != nil:
			return nil, err
		}
		if f.ID != "" {
			out[f.ID] = true
		}
	}
	parents := make(map[string]string, len(tree))
	for _, f := range tree {
		parents[f.id] = f.parent
	}
	under := func(id string) bool {
		for ; id != ""; id = parents[id] {
			if out[id] {
				return true
			}
		}
		return false
	}
	return slices.DeleteFunc(slices.Clone(tree), func(f folderNode) bool { return under(f.id) }), nil
}

// idsSelect are the properties a listing of ids reads: changeKey is the
// entry's version, since an edited draft keeps its immutable id.
const idsSelect = "id,from,receivedDateTime,parentFolderId,changeKey"

// leftOut are the well-known folders a listing of every folder leaves
// out, with the folders under them: the trash and the spam, so that a mail
// deleted in a client is forgotten.
var leftOut = []string{"deleteditems", "junkemail"}

// ListIDs implements email.IDLister: the messages of each folder named, by
// its path exactly, but INBOX in any case as scope.Folder compares it (a
// folder's child folders are not its own), or of every folder when none is
// named but Deleted Items and Junk Email and the folders under them,
// received since q.Since, each with its immutable id, its folder's path,
// its sender, its date and its changeKey as version. A folder the account does not have lists
// nothing.
func (m *Mailbox) ListIDs(ctx context.Context, q email.IDQuery) ([]email.Entry, error) {
	tree, err := m.tree(ctx)
	if err != nil {
		return nil, err
	}
	var targets []folderNode
	if len(q.Mailboxes) == 0 {
		if targets, err = m.withoutTrash(ctx, tree); err != nil {
			return nil, err
		}
	} else {
		targets = slices.DeleteFunc(slices.Clone(tree), func(f folderNode) bool {
			return !slices.ContainsFunc(q.Mailboxes, func(n string) bool { return scope.Folder(n) == scope.Folder(f.path) })
		})
	}
	paths := make(map[string]string, len(tree))
	for _, f := range tree {
		paths[f.id] = f.path
	}
	query := url.Values{"$select": {idsSelect}, "$top": {strconv.Itoa(idsPage)}}
	if !q.Since.IsZero() {
		since := time.Date(q.Since.Year(), q.Since.Month(), q.Since.Day(), 0, 0, 0, 0, time.UTC)
		query.Set("$filter", "receivedDateTime ge "+since.Format(time.RFC3339))
	}
	var out []email.Entry
	seen := map[string]bool{}
	for _, f := range targets {
		r := request{method: http.MethodGet, path: "mailFolders/" + url.PathEscape(f.id) + "/messages", query: query}
		err := pages(ctx, m.c, r, errNoFolder, func(msg graphMessage) {
			if seen[msg.ID] || !messageIDRe.MatchString(msg.ID) {
				return
			}
			seen[msg.ID] = true
			folder, ok := paths[msg.ParentFolderID]
			if !ok {
				folder = f.path
			}
			out = append(out, email.Entry{
				ID: email.MessageID(msg.ID), Folders: []string{folder}, From: msg.From.address(), Date: msg.ReceivedDateTime.UTC(),
				Version: msg.ChangeKey,
			})
		})
		switch {
		case errors.Is(err, errNoFolder):
			continue // gone since the folders were listed
		case err != nil:
			return nil, err
		}
	}
	return out, nil
}
