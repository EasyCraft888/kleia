package gmail

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/easycraft/kleia/internal/modules/email"
)

var (
	_ email.IDLister     = (*Mailbox)(nil)
	_ email.FolderLister = (*Mailbox)(nil)
)

// idsPage is how many ids one page of messages.list asks for: the API's
// maximum.
const idsPage = 500

// stateLabels are system labels that are a state of the message, not a
// place: neither offered as folders nor indexed, so that reading or
// starring a mail does not index it again.
var stateLabels = []string{"UNREAD", "STARRED", "IMPORTANT"}

// label is a Gmail label: its id, and its name as Gmail shows it (a system
// label's name is its id, INBOX).
type label struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// labels is labels.list, the state labels left out.
func (m *Mailbox) labels(ctx context.Context) ([]label, error) {
	var out struct {
		Labels []label `json:"labels"`
	}
	if err := m.c.do(ctx, request{method: http.MethodGet, path: "labels"}, &out, nil); err != nil {
		return nil, readError(err)
	}
	return slices.DeleteFunc(out.Labels, func(l label) bool { return slices.Contains(stateLabels, l.ID) }), nil
}

// Folders are the names of the account's labels, system ones included, for
// the settings (ADR 0068).
func (m *Mailbox) Folders(ctx context.Context) ([]string, error) {
	labels, err := m.labels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		out = append(out, l.Name)
	}
	slices.Sort(out)
	return out, nil
}

// ListIDs implements email.IDLister: the messages under each label named,
// by its name (every message, spam and trash aside, when none is named),
// received since q.Since, each once with the names of all its labels, its
// sender and its date, read in batches of their metadata. A label the
// account does not have lists nothing.
func (m *Mailbox) ListIDs(ctx context.Context, q email.IDQuery) ([]email.Entry, error) {
	labels, err := m.labels(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	seen := map[string]bool{}
	add := func(found []string) {
		for _, id := range found {
			if !seen[id] && messageIDRe.MatchString(id) {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(q.Mailboxes) == 0 {
		found, err := m.listIDs(ctx, "", q)
		if err != nil {
			return nil, err
		}
		add(found)
	}
	for _, name := range q.Mailboxes {
		i := slices.IndexFunc(labels, func(l label) bool { return l.Name == name })
		if i < 0 {
			continue
		}
		found, err := m.listIDs(ctx, labels[i].ID, q)
		if err != nil {
			return nil, err
		}
		add(found)
	}
	return m.entries(ctx, ids, labels)
}

// listIDs is messages.list on a label ("" for every message), page by
// page.
func (m *Mailbox) listIDs(ctx context.Context, labelID string, q email.IDQuery) ([]string, error) {
	query := url.Values{"maxResults": {strconv.Itoa(idsPage)}}
	if labelID != "" {
		query.Set("labelIds", labelID)
	}
	if labelID == "SPAM" || labelID == "TRASH" {
		query.Set("includeSpamTrash", "true")
	}
	if !q.Since.IsZero() {
		query.Set("q", "after:"+strconv.FormatInt(midnight(q.Since).Unix()-1, 10))
	}
	var out []string
	for {
		var page struct {
			Messages []struct {
				ID string `json:"id"`
			} `json:"messages"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := m.c.do(ctx, request{method: http.MethodGet, path: "messages", query: query}, &page, nil); err != nil {
			return nil, readError(err)
		}
		for _, ref := range page.Messages {
			out = append(out, ref.ID)
		}
		if page.NextPageToken == "" {
			return out, nil
		}
		query.Set("pageToken", page.NextPageToken)
	}
}

// entryHeaders are the headers an entry reads.
var entryHeaders = []string{"From", "Date"}

// entries reads the metadata of the messages, batchSize at a time; a
// message gone since the listing is left out.
func (m *Mailbox) entries(ctx context.Context, ids []string, labels []label) ([]email.Entry, error) {
	names := make(map[string]string, len(labels))
	for _, l := range labels {
		names[l.ID] = l.Name
	}
	query := url.Values{"format": {"metadata"}, "metadataHeaders": entryHeaders}
	out := make([]email.Entry, 0, len(ids))
	for chunk := range slices.Chunk(ids, batchSize) {
		paths := make([]string, len(chunk))
		for i, id := range chunk {
			paths[i] = "messages/" + id + "?" + query.Encode()
		}
		msgs, err := m.c.batch(ctx, paths)
		if err != nil {
			return nil, err
		}
		for _, msg := range msgs {
			if msg == nil || !messageIDRe.MatchString(msg.ID) {
				continue
			}
			var folders []string
			for _, id := range msg.LabelIDs {
				if name, ok := names[id]; ok {
					folders = append(folders, name)
				}
			}
			slices.Sort(folders)
			out = append(out, email.Entry{
				ID: email.MessageID(msg.ID), Folders: folders,
				From: firstAddress(msg.Payload.header("From")), Date: msg.date(),
			})
		}
	}
	return out, nil
}
