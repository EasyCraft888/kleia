package ports

import (
	"context"
	"errors"
	"slices"
	"time"
)

// KnowledgeIndex is the semantic search index (E16): text chunks of the
// user's sources with their vectors, searched by meaning and by keyword. It
// is derived data, rebuilt from the sources at will (ADR 0014).
//
// Every vector of the index comes from one embedding model, set by
// SetModel. The index has its own store, apart from the conversations.
type KnowledgeIndex interface {
	// SetModel declares the model of the vectors to come. When it differs
	// from the model of the indexed chunks, the index is emptied and
	// rebuild is true: vectors of two models are never compared, so every
	// source must be embedded again.
	SetModel(ctx context.Context, m EmbeddingModel) (rebuild bool, err error)
	// Model returns the model of the index, zero before the first SetModel.
	Model(ctx context.Context) (EmbeddingModel, error)
	// Upsert replaces every chunk of a source with chunks, whose vectors
	// come from the index's model (ErrKnowledgeModelMismatch otherwise),
	// for a kind of KnowledgeKinds (ErrKnowledgeUnknownKind otherwise). A
	// source with no chunk is recorded with its fingerprint, so an empty
	// file is not read again until it changes.
	Upsert(ctx context.Context, src KnowledgeSource, chunks []KnowledgeChunk) error
	// Search returns at most q.Limit chunks, the most relevant first,
	// merging the nearest vectors and the best keyword matches. A query
	// with a filter returns only chunks that match it (ADR 0064): the
	// filter applies to both lists before they are merged.
	Search(ctx context.Context, q KnowledgeQuery) ([]KnowledgeHit, error)
	// Forget removes a source with all its chunks and vectors. Forgetting
	// an unknown source is not an error.
	Forget(ctx context.Context, ref KnowledgeRef) error
	// Sources lists the indexed sources, by kind then reference.
	Sources(ctx context.Context) ([]KnowledgeSource, error)
}

// KnowledgeRef identifies a source of the index: its kind (one of
// KnowledgeKinds) and its reference within the kind (an absolute path for
// a file, an id for an email or a note).
type KnowledgeRef struct {
	Kind string
	Ref  string
}

// Kinds of knowledge sources (ADR 0064).
const (
	KnowledgeFile         = "file"
	KnowledgeNote         = "note"
	KnowledgeEmail        = "email"
	KnowledgeContact      = "contact"
	KnowledgeEvent        = "event"
	KnowledgeConversation = "conversation"
	KnowledgeMemory       = "memory"
)

// KnowledgeKinds are the kinds of sources the index holds, in the order of
// ADR 0064.
func KnowledgeKinds() []string {
	return []string{
		KnowledgeFile, KnowledgeNote, KnowledgeEmail, KnowledgeContact, KnowledgeEvent,
		KnowledgeConversation, KnowledgeMemory,
	}
}

// KnownKnowledgeKind tells whether kind is one of KnowledgeKinds.
func KnownKnowledgeKind(kind string) bool { return slices.Contains(KnowledgeKinds(), kind) }

// KnowledgeSource is an indexed source.
type KnowledgeSource struct {
	KnowledgeRef
	// Fingerprint is the content's fingerprint when it was indexed: a
	// source whose fingerprint did not change is not embedded again.
	Fingerprint string
	// Chunks is the number of chunks of the source (read back only).
	Chunks    int
	IndexedAt time.Time
}

// KnowledgeChunk is a piece of a source, its vector and its metadata.
type KnowledgeChunk struct {
	Text   string
	Vector []float32
	Meta   KnowledgeMeta
}

// KnowledgeMeta are what a chunk's source tells of it, when it knows
// (ADR 0064): the scope rules filter on them at search time, so a change
// of rule never re-embeds anything. Every field is optional.
type KnowledgeMeta struct {
	// Account is the account the chunk comes from (an email, a contact,
	// an event).
	Account string
	// Folders are its folders: the mail folders or labels of an email
	// (several for a Gmail message, ADR 0068), a calendar, a notes folder,
	// the groups of a contact (their references, ADR 0081: a group rule
	// filters on this field).
	Folders []string
	// Sender is the address of an email's sender, lowercase.
	Sender string
	// SenderDomain is the domain of Sender, lowercase, without its "@".
	SenderDomain string
	// Date is the date of the chunk's content (an email's, an event's),
	// to the second; zero when unknown.
	Date time.Time
	// Page is the 1-based page of a chunk of a paged document (a PDF), 0
	// for none (ADR 0066). It is shown, never filtered on.
	Page int
	// Chapter is the title of the chapter of a chunk of a book, "" for
	// none (ADR 0067). It is shown, never filtered on.
	Chapter string
	// Project is a field of the index and of the toolkit protocol, which
	// only grows: projects are gone (ADR 0086), the desktop always writes
	// it empty and never filters on it.
	Project string
}

// Fields of KnowledgeMeta a KnowledgeMatch filters on.
const (
	KnowledgeFieldAccount      = "account"
	KnowledgeFieldFolder       = "folder"
	KnowledgeFieldSender       = "sender"
	KnowledgeFieldSenderDomain = "sender_domain"
	KnowledgeFieldProject      = "project"
)

// KnowledgeQuery is a search of the index. Text feeds the keyword search;
// Vector, the query's embedding, feeds the vector search. Either may be
// empty. Limit <= 0 asks for KnowledgeDefaultResults; above
// KnowledgeMaxResults it is capped. Filter, when set, restricts both
// searches; nil searches the whole index.
type KnowledgeQuery struct {
	Text   string
	Vector []float32
	Limit  int
	Filter *KnowledgeFilter
}

// KnowledgeFilter restricts a search (ADR 0064): a chunk matches when it
// matches at least one clause and lies in the date range. A filter with
// no clause matches nothing.
type KnowledgeFilter struct {
	Clauses []KnowledgeClause
	// From and To bound the chunk's date, both included; zero is no
	// bound. With a bound, a chunk with no date does not match.
	From, To time.Time
}

// KnowledgeClause matches the chunks of one kind, among some references,
// that meet every metadata predicate.
type KnowledgeClause struct {
	Kind string
	// Refs are the exact references the chunk's source must be one of;
	// empty is any reference of the kind.
	Refs []string
	// ExceptRefs are references the chunk's source must not be: the
	// conversation a search runs in (ADR 0066).
	ExceptRefs []string
	// Meta are predicates on the chunk's metadata, all to be met.
	Meta []KnowledgeMatch
	// Since, when set, keeps the chunks dated that instant or later; a
	// chunk with no date does not match.
	Since time.Time
}

// KnowledgeMatch is a predicate on a field of the chunk's metadata
// (KnowledgeFieldAccount…): one of the field's values is among Values,
// or, with Not, none of them is (a chunk without the field then matches).
// Every field has one value but folder, which may have several.
type KnowledgeMatch struct {
	Field  string
	Values []string
	Not    bool
}

// Matches tells whether a chunk of ref, with meta, matches the filter: the
// reference semantics every store implements.
func (f KnowledgeFilter) Matches(ref KnowledgeRef, meta KnowledgeMeta) bool {
	if !f.From.IsZero() || !f.To.IsZero() {
		if meta.Date.IsZero() || (!f.From.IsZero() && meta.Date.Before(f.From)) || (!f.To.IsZero() && meta.Date.After(f.To)) {
			return false
		}
	}
	return slices.ContainsFunc(f.Clauses, func(c KnowledgeClause) bool { return c.matches(ref, meta) })
}

func (c KnowledgeClause) matches(ref KnowledgeRef, meta KnowledgeMeta) bool {
	if c.Kind != ref.Kind || (len(c.Refs) > 0 && !slices.Contains(c.Refs, ref.Ref)) || slices.Contains(c.ExceptRefs, ref.Ref) {
		return false
	}
	if !c.Since.IsZero() && (meta.Date.IsZero() || meta.Date.Before(c.Since)) {
		return false
	}
	for _, m := range c.Meta {
		present := slices.ContainsFunc(meta.field(m.Field), func(v string) bool { return slices.Contains(m.Values, v) })
		if present == m.Not {
			return false
		}
	}
	return true
}

// field are the values of a metadata field.
func (m KnowledgeMeta) field(name string) []string {
	switch name {
	case KnowledgeFieldAccount:
		return []string{m.Account}
	case KnowledgeFieldFolder:
		return m.Folders
	case KnowledgeFieldSender:
		return []string{m.Sender}
	case KnowledgeFieldSenderDomain:
		return []string{m.SenderDomain}
	case KnowledgeFieldProject:
		return []string{m.Project}
	}
	return nil
}

// KnowledgeHit is a chunk found by a search.
type KnowledgeHit struct {
	KnowledgeRef
	// Chunk is the position of the chunk in its source, from 0.
	Chunk int
	Text  string
	Meta  KnowledgeMeta
	// Score is the fused relevance: higher is better, only comparable
	// within one search.
	Score float64
}

// Bounds of the number of results of a knowledge search.
const (
	KnowledgeDefaultResults = 8
	KnowledgeMaxResults     = 50
)

// Failures of the knowledge index.
var (
	// ErrKnowledgeModelMismatch: the vectors given do not come from the
	// index's model (no model set, another model, or other dimensions).
	ErrKnowledgeModelMismatch = errors.New("knowledge: vectors of another model")
	// ErrKnowledgeUnknownKind: a source of a kind the index does not know.
	ErrKnowledgeUnknownKind = errors.New("knowledge: unknown source kind")
	// ErrKnowledgeStoreUnreachable: a remote store did not answer, failed
	// or answered something unreadable (E38-11).
	ErrKnowledgeStoreUnreachable = errors.New("knowledge: store unreachable")
	// ErrKnowledgeStoreUnauthorized: a remote store refused the key.
	ErrKnowledgeStoreUnauthorized = errors.New("knowledge: store refused the key")
	// ErrKnowledgeStoreKey: the key of a remote store could not be read
	// (missing, empty, for another address, or the keychain unavailable).
	ErrKnowledgeStoreKey = errors.New("knowledge: store key unavailable")
)
