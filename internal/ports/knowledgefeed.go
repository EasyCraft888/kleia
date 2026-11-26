package ports

import "context"

// KnowledgeFeed is how a module offers the knowledge indexer a kind of
// source other than files (ADR 0068 § The seam): the email module for the
// email kind. The feed lists and reads; the indexer stays the only embedder
// and the only writer of the index.
type KnowledgeFeed interface {
	// Kind is the kind of the sources the feed serves (KnowledgeEmail…).
	Kind() string
	// List returns what the sources of the feed's kind keep, every scope
	// together, given what the index holds of the kind. An item indexed
	// that is neither among the items nor held is forgotten by the pass.
	// An error fails the whole pass: a failing account is a failure of
	// the listing, never an error.
	List(ctx context.Context, sources []KnowledgeScopeSource, indexed []KnowledgeSource) (KnowledgeListing, error)
	// Read reads the items of refs, from its listing, and calls each with
	// the text to index of each one, in order: each embeds and stores it
	// before the next is read. A feed may keep one connection per account
	// for the whole read. An item that cannot be read (gone since the
	// listing) is skipped; an account that fails is a failure, its other
	// items left for the next pass. An error of each, or the end of ctx,
	// stops the read and is returned.
	Read(ctx context.Context, refs []string, each func(ref, text string) error) ([]KnowledgeFeedFailure, error)
}

// KnowledgeListing is what a feed's sources keep.
type KnowledgeListing struct {
	// Items are the items to index, in the order to read them.
	Items []KnowledgeItem
	// Held are the references of indexed items the feed could not list
	// (their account failed): they are neither forgotten nor read again.
	Held []string
	// Failures are the accounts that could not be listed.
	Failures []KnowledgeFeedFailure
}

// KnowledgeItem is an item a feed's sources keep: its reference, and the
// metadata its chunks carry. The content behind a reference does not
// change (a mail's reference names one version of it): an item indexed
// with the same metadata is not read again.
type KnowledgeItem struct {
	Ref  string
	Meta KnowledgeMeta
}

// KnowledgeFeedFailure is an account a feed could not list or read.
// Its indexed items are held: neither forgotten nor read again.
type KnowledgeFeedFailure struct {
	Account string
	// Err is the failure, an *errcode.Error naming the account.
	Err error
}
