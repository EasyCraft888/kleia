package email

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Feed is the mail of the semantic search (ADR 0068): the knowledge
// indexer lists through it the mail the email sources keep, and reads each
// new one. It only reads, as the email tools do.
type Feed struct {
	in          *Inbox
	attachments attachmentCache
}

var _ ports.KnowledgeFeed = (*Feed)(nil)

// NewFeed returns the feed of the accounts of d.
func NewFeed(d Deps) *Feed {
	return &Feed{in: NewInbox(d)}
}

// Kind is the email kind.
func (*Feed) Kind() string { return ports.KnowledgeEmail }

// List lists, for each account an email source names, the mail in each
// source's window (its folders, minus those it excludes, since its
// earliest since), and keeps what one of the account's sources keeps
// (scope.KeepsEmail): an excluded sender is never read.
//
// Only an account the settings no longer declare is skipped, its mail
// forgotten. An account the settings declare but that cannot be used now
// (disabled, the module disabled, a configuration that does not decode)
// has its indexed mail held. An account of a kind that cannot be indexed
// (email.indexing_unsupported), or that fails, is a failure, its indexed
// mail held.
func (f *Feed) List(ctx context.Context, sources []ports.KnowledgeScopeSource, indexed []ports.KnowledgeSource) (ports.KnowledgeListing, error) {
	byAccount := map[string][]ports.KnowledgeScopeSource{}
	var names []string
	for _, src := range sources {
		if _, ok := byAccount[src.Ref]; !ok {
			names = append(names, src.Ref)
		}
		byAccount[src.Ref] = append(byAccount[src.Ref], src)
	}
	slices.Sort(names)
	f.attachments.reset()
	var declared ports.ModuleConfig
	if f.in.deps.Settings != nil {
		declared = f.in.deps.Settings().Modules[ID]
	}
	usable, _ := f.in.accounts() // none: every declared account is held
	var out ports.KnowledgeListing
	hold := func(name string) {
		for _, s := range indexed {
			if account, _, _, err := ParseRef(s.Ref); err == nil && account == name {
				out.Held = append(out.Held, s.Ref)
			}
		}
	}
	for _, name := range names {
		if _, ok := declared.Accounts[name]; !ok {
			continue // gone: its mail is forgotten
		}
		i := slices.IndexFunc(usable, func(a account) bool { return a.id == name })
		if i < 0 {
			hold(name)
			continue
		}
		items, err := f.list(ctx, usable[i], byAccount[name], indexed)
		if err != nil {
			if ctx.Err() != nil {
				return ports.KnowledgeListing{}, ctx.Err() //nolint:wrapcheck // the pass's own cancellation
			}
			out.Failures = append(out.Failures, ports.KnowledgeFeedFailure{Account: name, Err: coded(name, err)})
			hold(name)
			continue
		}
		out.Items = append(out.Items, items...)
	}
	return out, nil
}

// Folders are the folders of the account named, for the choice of an
// email source's folders in the settings; an account whose mail cannot be
// indexed (IndexingSupported) is email.indexing_unsupported, without
// reaching its server. The errors carry their code.
func (f *Feed) Folders(ctx context.Context, name string) ([]string, error) {
	all, err := f.in.accounts()
	if err == nil {
		all, err = pick(all, name)
	}
	if err != nil {
		return nil, coded(name, err)
	}
	a := all[0]
	if !IndexingSupported(a.kind) {
		return nil, coded(name, errIndexingUnsupported)
	}
	mb, err := f.in.open(a)
	if err != nil {
		return nil, coded(name, err)
	}
	lister, ok := mb.(FolderLister)
	if !ok {
		return nil, coded(name, errIndexingUnsupported)
	}
	folders, err := lister.Folders(ctx)
	if err != nil {
		return nil, coded(name, err)
	}
	return folders, nil
}

// errIndexingUnsupported: the mail of this kind of account cannot be
// indexed yet.
var errIndexingUnsupported = errors.New("email: the mail of this account cannot be indexed yet")

// list is the mail of one account its sources keep, each mail followed by
// its attachments.
func (f *Feed) list(ctx context.Context, a account, sources []ports.KnowledgeScopeSource, indexed []ports.KnowledgeSource) ([]ports.KnowledgeItem, error) {
	if !IndexingSupported(a.kind) {
		return nil, errIndexingUnsupported
	}
	mb, err := f.in.open(a)
	if err != nil {
		return nil, err
	}
	lister, ok := mb.(IDLister)
	if !ok {
		return nil, errIndexingUnsupported
	}
	var out []ports.KnowledgeItem
	seen := map[MessageID]bool{}
	for _, src := range sources {
		q, ok := window(src)
		if !ok {
			continue
		}
		entries, err := lister.ListIDs(ctx, q)
		if err != nil {
			return nil, err //nolint:wrapcheck // the port's errors, wrapped by the adapter
		}
		for _, e := range entries {
			meta := scope.EmailMeta{Folders: e.Folders, Sender: e.From.Email, Date: e.Date}
			if seen[e.ID] || !slices.ContainsFunc(sources, func(s ports.KnowledgeScopeSource) bool { return scope.KeepsEmail(s, meta) }) {
				continue
			}
			seen[e.ID] = true
			out = append(out, ports.KnowledgeItem{Ref: Ref(a.id, a.stamp, e.ID), Meta: scope.EmailChunkMeta(a.id, meta), Version: e.Version})
		}
	}
	return f.listAttachments(ctx, a, mb, out, indexed)
}

// window is what a source lists: its included folders but the excluded
// ones (every folder when it includes none), since its earliest since. A
// source whose included folders are all excluded lists nothing. INBOX is
// named in capitals whatever the case of the rule (scope.Folder).
func window(src ports.KnowledgeScopeSource) (IDQuery, bool) {
	var q IDQuery
	var excluded []string
	for _, r := range src.Exclude {
		if r.Dimension == ports.RuleFolder {
			excluded = append(excluded, scope.Folder(r.Value))
		}
	}
	folders := 0
	for _, r := range src.Include {
		switch r.Dimension {
		case ports.RuleFolder:
			folders++
			name := scope.Folder(r.Value)
			if !slices.Contains(excluded, name) && !slices.Contains(q.Mailboxes, name) {
				q.Mailboxes = append(q.Mailboxes, name)
			}
		case ports.RuleSince:
			if since, err := time.Parse(time.DateOnly, r.Value); err == nil && (q.Since.IsZero() || since.Before(q.Since)) {
				q.Since = since
			}
		}
	}
	return q, folders == 0 || len(q.Mailboxes) > 0
}

// readStop carries the error of the indexer's callback out of a read.
type readStop struct{ err error }

func (s readStop) Error() string { return s.err.Error() }
func (s readStop) Unwrap() error { return s.err }

// Read reads the mail of refs, account by account, over one session per
// account when its mailbox offers it (SessionReader), and calls each with
// its index text (IndexText), one section: its chunks carry the
// metadata of the listing. A mail gone since the listing, or that cannot
// be read, is skipped; a failure of the account (its connection, its
// credentials) ends its reading and is returned among the failures.
func (f *Feed) Read(ctx context.Context, refs []string, each func(ref string, sections []ports.KnowledgeSection) error) ([]ports.KnowledgeFeedFailure, error) {
	byAccount := map[string][]string{}
	var names []string
	for _, ref := range refs {
		name, _, _, err := ParseRef(ref)
		if err != nil {
			continue // never listed
		}
		if _, ok := byAccount[name]; !ok {
			names = append(names, name)
		}
		byAccount[name] = append(byAccount[name], ref)
	}
	usable, _ := f.in.accounts()
	var failures []ports.KnowledgeFeedFailure
	for _, name := range names {
		i := slices.IndexFunc(usable, func(a account) bool { return a.id == name })
		if i < 0 {
			continue // gone since the listing: left for the next pass
		}
		err := f.read(ctx, usable[i], byAccount[name], each)
		var stop readStop
		switch {
		case err == nil:
		case errors.As(err, &stop):
			return failures, stop.err
		case ctx.Err() != nil:
			return failures, ctx.Err() //nolint:wrapcheck // the pass's own cancellation
		default:
			failures = append(failures, ports.KnowledgeFeedFailure{Account: name, Err: coded(name, err)})
		}
	}
	return failures, nil
}

// read reads the mail of refs in the account a.
func (f *Feed) read(ctx context.Context, a account, refs []string, each func(ref string, sections []ports.KnowledgeSection) error) error {
	if !IndexingSupported(a.kind) {
		return errIndexingUnsupported
	}
	mb, err := f.in.open(a)
	if err != nil {
		return err
	}
	var mails, attachments, orphans []string
	attached := map[string][]string{}
	for _, ref := range refs {
		if _, stamp, _, _ := ParseRef(ref); stamp != a.stamp {
			continue // an earlier account of that name: never listed
		}
		if _, _, isAttachment := SplitAttachmentRef(ref); !isAttachment {
			mails = append(mails, ref)
			attached[ref] = nil
		}
	}
	for _, ref := range refs {
		mail, _, isAttachment := SplitAttachmentRef(ref)
		if _, stamp, _, _ := ParseRef(mail); !isAttachment || stamp != a.stamp {
			continue
		}
		attachments = append(attachments, ref)
		if _, ok := attached[mail]; ok {
			attached[mail] = append(attached[mail], ref)
		} else {
			orphans = append(orphans, ref)
		}
	}
	if _, ok := mb.(AttachmentReader); !ok || len(attachments) == 0 {
		return f.readMails(ctx, a, mb, mails, nil, each)
	}
	// A mail's attachments are handed before the mail: a mail in the index
	// has every attachment recorded, so a pass stopped half-way never
	// loses the attachments of a mail it stored.
	return withAttachments(ctx, mb, func(r AttachmentReader) error {
		before := func(mail string) error { return f.handAttachments(ctx, a, r, attached[mail], each) }
		if err := f.readMails(ctx, a, mb, mails, before, each); err != nil {
			return err
		}
		return f.handAttachments(ctx, a, r, orphans, each)
	})
}

// readMails reads the mail of refs in the account a, calling before, when
// set, before each mail is read.
func (f *Feed) readMails(ctx context.Context, a account, mb Mailbox, refs []string, before func(string) error,
	each func(ref string, sections []ports.KnowledgeSection) error,
) error {
	if len(refs) == 0 {
		return nil
	}
	all := func(get func(MessageID) (Message, error)) error {
		for _, ref := range refs {
			if err := ctx.Err(); err != nil {
				return err //nolint:wrapcheck // the pass's own cancellation
			}
			if before != nil {
				if err := before(ref); err != nil {
					return err
				}
			}
			_, _, id, _ := ParseRef(ref)
			m, err := get(id)
			if err != nil {
				if ctx.Err() != nil || accountFailure(a.id, err) {
					return err
				}
				// This mail only: gone since the listing, or unreadable.
				slog.Warn("email: a mail is not indexed", "account", a.id, "code", itemCode(a.id, err))
				continue
			}
			// One section, which carries the metadata of the listing.
			if err := each(ref, []ports.KnowledgeSection{{Text: IndexText(m)}}); err != nil {
				return readStop{err: err}
			}
		}
		return nil
	}
	if s, ok := mb.(SessionReader); ok {
		return s.ReadSession(ctx, all) //nolint:wrapcheck // the port's errors, wrapped by the adapter
	}
	return all(func(id MessageID) (Message, error) { return mb.Get(ctx, id) })
}

// gone tells whether err, reading one message, says it is gone since the
// listing (or names none): any other error is the account's.
func gone(account string, err error) bool {
	c := ErrorCode(account, err)
	return c != nil && (c.Code == errcode.EmailMessageNotFound || c.Code == errcode.EmailInvalidMessageID)
}

// accountFailure tells whether err, reading one mail, is the account's (its
// connection, its credentials…), not the mail's.
func accountFailure(account string, err error) bool {
	c := ErrorCode(account, err)
	return c != nil && c.Code != errcode.EmailMessageNotFound && c.Code != errcode.EmailInvalidMessageID
}

func itemCode(account string, err error) errcode.Code {
	if c := ErrorCode(account, err); c != nil {
		return c.Code
	}
	return errcode.Internal
}

// coded is the failure of an account as its code.
func coded(account string, err error) error {
	if errors.Is(err, errIndexingUnsupported) {
		return errcode.Wrap(errcode.EmailIndexingUnsupported, err, "account", account)
	}
	if c := ErrorCode(account, err); c != nil {
		return c
	}
	return errcode.Wrap(errcode.Internal, err)
}
