package imap

import (
	"cmp"
	"context"
	"slices"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/easycraft/kleia/internal/modules/email"
)

// Search runs a UID SEARCH on one mailbox, opened with EXAMINE, and returns
// the summaries of the highest matching UIDs, up to the limit, highest
// first. The client sends CHARSET UTF-8 when a criterion is not ASCII.
func (m *Mailbox) Search(ctx context.Context, q email.SearchQuery) ([]email.Summary, error) {
	if q.Empty() {
		return nil, email.ErrInvalidQuery
	}
	limit, err := queryLimit(q.Limit)
	if err != nil {
		return nil, err
	}
	name := q.Mailbox
	if name == "" {
		name = inbox
	}
	var out []email.Summary
	err = m.session(ctx, func(c *imapclient.Client) error {
		out, err = search(ctx, c, name, criteria(q), limit)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// criteria translates the query. Dates are the messages' own (the Date
// header, as listed), compared by day.
func criteria(q email.SearchQuery) *imap.SearchCriteria {
	sc := &imap.SearchCriteria{SentSince: q.Since, SentBefore: q.Before}
	if q.Text != "" {
		sc.Text = []string{q.Text}
	}
	if q.From != "" {
		sc.Header = []imap.SearchCriteriaHeaderField{{Key: "From", Value: q.From}}
	}
	if q.UnseenOnly {
		sc.NotFlag = []imap.Flag{imap.FlagSeen}
	}
	return sc
}

func search(ctx context.Context, c *imapclient.Client, name string, sc *imap.SearchCriteria, limit uint32) ([]email.Summary, error) {
	sel, err := examine(ctx, c, name, email.ErrInvalidQuery)
	if err != nil {
		return nil, err
	}
	data, err := c.UIDSearch(sc, nil).Wait()
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	uids := data.AllUIDs()
	if len(uids) == 0 {
		return []email.Summary{}, nil
	}
	slices.SortFunc(uids, func(a, b imap.UID) int { return cmp.Compare(b, a) })
	if len(uids) > int(limit) {
		uids = uids[:limit]
	}
	return summaries(ctx, c, imap.UIDSetNum(uids...), name, sel.UIDValidity)
}
