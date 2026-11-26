package ports

import "context"

// KnowledgeFeed is how a kind of source other than files reaches the
// knowledge indexer (ADR 0068 § The seam): Kleia's own content (the notes,
// the conversations, the memory, ADR 0066) and the mail of the email
// module. The feed lists and reads; the indexer stays the only embedder
// and the only writer of the index.
type KnowledgeFeed interface {
	// Kind is the kind of the sources the feed serves (KnowledgeNote,
	// KnowledgeEmail…).
	Kind() string
	// List returns what the sources of the feed's kind keep, every scope
	// together, given what the index holds of the kind. No source (no
	// scope includes the kind) lists nothing: the pass forgets the kind.
	// An item indexed that is neither among the items nor held is
	// forgotten by the pass. An error fails the whole pass: a failing
	// account is a failure of the listing, never an error.
	List(ctx context.Context, sources []KnowledgeScopeSource, indexed []KnowledgeSource) (KnowledgeListing, error)
	// Read reads the items of refs, from its listing, and calls each with
	// the sections to index of each one, in order: each embeds and stores
	// it before the next is read. A feed may keep one connection per
	// account for the whole read. An item that cannot be read (gone since
	// the listing) is skipped; an account that fails is a failure, its
	// other items left for the next pass. An error of each, or the end of
	// ctx, stops the read and is returned.
	Read(ctx context.Context, refs []string, each func(ref string, sections []KnowledgeSection) error) ([]KnowledgeFeedFailure, error)
}

// KnowledgeListing is what a feed's sources keep.
type KnowledgeListing struct {
	// Items are the items to index, in the order to read them.
	Items []KnowledgeItem
	// Held are the references of indexed items the feed could not list
	// (their account failed, its store could not be read): they are
	// neither forgotten nor read again.
	Held []string
	// Failures are the accounts that could not be listed.
	Failures []KnowledgeFeedFailure
}

// KnowledgeItem is an item a feed's sources keep: its reference, and the
// metadata its chunks carry when a section has none (a mail's).
type KnowledgeItem struct {
	Ref  string
	Meta KnowledgeMeta
	// Fingerprint tells the version of the item's text (a SHA-256 of a
	// note's text): an item indexed with the same one is not read again.
	// Empty, the content behind the reference does not change (a mail's
	// reference names one version of it, or Version tells it): the
	// indexer derives the fingerprint from the reference, a fixed set of
	// the metadata and Version, and an item indexed with the same ones is
	// not read again.
	Fingerprint string
	// Version, with no Fingerprint, is the provider's version of a content
	// that can change behind its reference (an edited Outlook draft keeps
	// its id): part of the derived fingerprint, so a new version is read
	// again. Empty when the content behind the reference never changes.
	Version string
	// Later: the item is still changing (a conversation going on); the
	// pass leaves it as it is indexed, or not indexed, and does not read
	// it.
	Later bool
	// Attached: the item is part of another one (an attachment of a mail,
	// ADR 0068 § Attachments). The progress counts the items it is part
	// of, not it; only a document of it the pass skips is counted.
	Attached bool
}

// KnowledgeSection is a part of an item, chunked on its own (an exchange
// of a conversation); its chunks carry its metadata, or the item's when it
// has none.
type KnowledgeSection struct {
	Text string
	Meta KnowledgeMeta
	// Document, when set, is a document the item is made of (an attachment
	// of a mail, ADR 0068 § Attachments), and Text is ignored: the indexer
	// reads its text as it reads a document of an indexed folder (ADR
	// 0066), within the limits of the attachments, or skips it.
	Document *KnowledgeDocument
}

// KnowledgeDocument is a document a feed hands the indexer: what it is,
// and how to get its bytes, which the indexer asks for only when the
// document is within its limits, during the call of Read's each.
type KnowledgeDocument struct {
	// Name is its file name; its extension tells its type, else MediaType.
	Name      string
	MediaType string
	// Size is its size in bytes as the source estimates it before any
	// download (the decoded size of a part); 0 when unknown.
	Size int64
	// Bytes downloads it.
	Bytes func(ctx context.Context) ([]byte, error)
}

// KnowledgeFeedFailure is an account a feed could not list or read.
// Its indexed items are held: neither forgotten nor read again.
type KnowledgeFeedFailure struct {
	Account string
	// Err is the failure, an *errcode.Error naming the account.
	Err error
}
