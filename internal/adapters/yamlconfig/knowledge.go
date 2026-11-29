package yamlconfig

import (
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// knowledgeFile holds the semantic search settings (E16): the named scopes
// of what the user chose to index (ADR 0064), the embedder and the vector
// store. Sources is the list of files and folders of the files written
// before scopes: it is read into the default scope and never written again.
type knowledgeFile struct {
	Sources      []string               `yaml:"sources,omitempty"`
	DefaultScope string                 `yaml:"default_scope,omitempty"`
	Scopes       []knowledgeScopeFile   `yaml:"scopes,omitempty"`
	Embedder     *knowledgeEmbedderFile `yaml:"embedder,omitempty"`
	Store        *knowledgeStoreFile    `yaml:"store,omitempty"`
	// MaxDocumentMiB and MaxExtractedTextMiB are the limits of an indexed
	// document (ADR 0066); absent is the default.
	MaxDocumentMiB      *int `yaml:"max_document_mib,omitempty"`
	MaxExtractedTextMiB *int `yaml:"max_extracted_text_mib,omitempty"`
	// EmailAttachments are the limits of the attachments of the indexed
	// mail (ADR 0068 § Attachments); absent is the default.
	EmailAttachments *emailAttachmentsFile `yaml:"email_attachments,omitempty"`
	// IdleSeconds was the idle delay of the embedded embedder, removed by
	// E38-17: a file that still has it loads, the value is ignored and
	// never written back.
	IdleSeconds any `yaml:"idle_seconds,omitempty"`
}

// knowledgeScopeFile is a named scope and its sources.
type knowledgeScopeFile struct {
	ID      string                `yaml:"id"`
	Name    string                `yaml:"name"`
	Sources []knowledgeSourceFile `yaml:"sources,omitempty"`
}

// knowledgeSourceFile is a source of a scope, its include and exclude
// rules.
type knowledgeSourceFile struct {
	Kind    string              `yaml:"kind"`
	Ref     string              `yaml:"ref,omitempty"`
	Include []knowledgeRuleFile `yaml:"include,omitempty"`
	Exclude []knowledgeRuleFile `yaml:"exclude,omitempty"`
}

type knowledgeRuleFile struct {
	Dimension string `yaml:"dimension"`
	Value     string `yaml:"value"`
}

// scopes reads the scopes of the section. A file written before scopes,
// with a sources list and no scope, is read as the default scope holding
// those paths: the same files are indexed, nothing is embedded again. A
// file with no scope at all has the empty default scope.
func (k *knowledgeFile) scopes(add func(string, ...any)) ([]ports.KnowledgeScope, string) {
	if len(k.Scopes) == 0 {
		var paths []string
		for i, s := range k.Sources {
			if strings.TrimSpace(s) == "" || !filepath.IsAbs(s) {
				add("knowledge.sources[%d]: %s", i, errcode.New(errcode.KnowledgeInvalidSource, "path", s))
				continue
			}
			paths = append(paths, filepath.Clean(s))
		}
		return []ports.KnowledgeScope{scope.Default(paths)}, scope.DefaultID
	}
	if len(k.Sources) > 0 {
		add("knowledge.sources: %s", errcode.New(errcode.KnowledgeInvalidSource, "path", strings.Join(k.Sources, ", ")))
	}
	out := make([]ports.KnowledgeScope, 0, len(k.Scopes))
	for _, s := range k.Scopes {
		sc := ports.KnowledgeScope{ID: s.ID, Name: s.Name}
		for _, src := range s.Sources {
			ref := src.Ref
			if src.Kind == ports.KnowledgeFile && filepath.IsAbs(ref) {
				ref = filepath.Clean(ref)
			}
			sc.Sources = append(sc.Sources, ports.KnowledgeScopeSource{
				Kind: src.Kind, Ref: ref, Include: rules(src.Include), Exclude: rules(src.Exclude),
			})
		}
		out = append(out, sc)
	}
	return out, k.DefaultScope
}

func rules(in []knowledgeRuleFile) []ports.KnowledgeRule {
	var out []ports.KnowledgeRule
	for _, r := range in {
		out = append(out, ports.KnowledgeRule{Dimension: r.Dimension, Value: r.Value})
	}
	return out
}

func rulesToFile(in []ports.KnowledgeRule) []knowledgeRuleFile {
	var out []knowledgeRuleFile
	for _, r := range in {
		out = append(out, knowledgeRuleFile{Dimension: r.Dimension, Value: r.Value})
	}
	return out
}

// emptyDefault tells whether the scopes are only the empty default scope,
// which a file with no scope reads as: nothing to write.
func emptyDefault(k ports.KnowledgeSettings) bool {
	return k.DefaultScope == scope.DefaultID && len(k.Scopes) == 1 && k.Scopes[0].ID == scope.DefaultID &&
		k.Scopes[0].Name == scope.DefaultName && len(k.Scopes[0].Sources) == 0
}

func scopesToFile(k ports.KnowledgeSettings) (string, []knowledgeScopeFile) {
	if len(k.Scopes) == 0 || emptyDefault(k) {
		return "", nil
	}
	out := make([]knowledgeScopeFile, 0, len(k.Scopes))
	for _, s := range k.Scopes {
		f := knowledgeScopeFile{ID: s.ID, Name: s.Name}
		for _, src := range s.Sources {
			f.Sources = append(f.Sources, knowledgeSourceFile{
				Kind: src.Kind, Ref: src.Ref, Include: rulesToFile(src.Include), Exclude: rulesToFile(src.Exclude),
			})
		}
		out = append(out, f)
	}
	return k.DefaultScope, out
}

// knowledgeStoreFile is the vector store (E38-12); absent is the local
// index. The key stays in the keychain: api_key is its reference.
type knowledgeStoreFile struct {
	Kind   string `yaml:"kind,omitempty"`
	URL    string `yaml:"url,omitempty"`
	APIKey string `yaml:"api_key,omitempty"`
	// APIKeyFor is the address the key was typed for: it is sent there
	// only.
	APIKeyFor   string `yaml:"api_key_for,omitempty"`
	Collection  string `yaml:"collection,omitempty"`
	Trusted     bool   `yaml:"trusted,omitempty"`
	ConsentedAt string `yaml:"consented_at,omitempty"`
}

// defaultCollection is the Qdrant collection when the file names none.
const defaultCollection = "kleia"

// store validates the vector store section.
func (f *knowledgeStoreFile) store(add func(string, ...any)) ports.KnowledgeStore {
	if f == nil {
		return ports.KnowledgeStore{}
	}
	out := ports.KnowledgeStore{APIKey: ports.SecretRef(f.APIKey), APIKeyFor: f.APIKeyFor}
	if f.APIKey != "" && !out.APIKey.Valid() {
		add("knowledge.store.api_key must be a reference to the keyring (e.g. provider/qdrant), never the key itself")
	}
	switch f.Kind {
	case "":
		return out
	case ports.KnowledgeStoreQdrant:
	case ports.KleiaToolkit:
		// The toolkit's index (E45-5) uses the toolkit's address, trust and
		// key: the section holds the kind and the consent only.
		out.Provider, out.ConsentedAt = f.Kind, f.consentedAt(add)
		return out
	default:
		add("knowledge.store.kind: unknown store %q", f.Kind)
		return out
	}
	if u, err := url.Parse(f.URL); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		add("knowledge.store.url: an http or https address is required")
	}
	out.Provider, out.URL, out.Collection, out.Trusted = f.Kind, f.URL, f.Collection, f.Trusted
	if out.Collection == "" {
		out.Collection = defaultCollection
	}
	if f.ConsentedAt != "" {
		at, err := time.Parse(time.RFC3339, f.ConsentedAt)
		if err != nil {
			add("knowledge.store.consented_at: an RFC 3339 date is required")
		}
		out.ConsentedAt = at
	}
	return out
}

// consentedAt is the date of the consent to the store, zero for none.
func (f *knowledgeStoreFile) consentedAt(add func(string, ...any)) time.Time {
	if f.ConsentedAt == "" {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339, f.ConsentedAt)
	if err != nil {
		add("knowledge.store.consented_at: an RFC 3339 date is required")
	}
	return at
}

func storeToFile(s ports.KnowledgeStore) *knowledgeStoreFile {
	if s.Local() && s.APIKey == "" {
		return nil
	}
	f := &knowledgeStoreFile{APIKey: string(s.APIKey)}
	if s.APIKey != "" {
		f.APIKeyFor = s.APIKeyFor
	}
	if s.Chosen() {
		f.Kind, f.URL, f.Collection, f.Trusted = s.Provider, s.URL, s.Collection, s.Trusted
		if !s.ConsentedAt.IsZero() {
			f.ConsentedAt = s.ConsentedAt.UTC().Format(time.RFC3339)
		}
	}
	return f
}

type knowledgeEmbedderFile struct {
	Provider   string `yaml:"provider"`
	Model      string `yaml:"model"`
	Dimensions int    `yaml:"dimensions"`
	// ConsentedAt is the date of the consent to a remote provider, RFC 3339;
	// absent from the files written before E38-10.
	ConsentedAt string `yaml:"consented_at,omitempty"`
}

// knowledge validates the section; providers are the ids of the settings.
func (k *knowledgeFile) knowledge(providers map[string]bool, problems []string) (ports.KnowledgeSettings, []string) {
	out := ports.KnowledgeSettings{Scopes: []ports.KnowledgeScope{scope.Default(nil)}, DefaultScope: scope.DefaultID}
	if k == nil {
		return out, problems
	}
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	out.Scopes, out.DefaultScope = k.scopes(add)
	if err := scope.Validate(out); err != nil {
		add("knowledge.scopes: %s", err)
	}
	if e := k.Embedder; e != nil && e.Provider != "" {
		// The Kleia toolkit is an endpoint, not a provider of the list; an
		// empty model is its own (ADR 0065).
		toolkit := e.Provider == ports.KleiaToolkit
		switch {
		case !providers[e.Provider] && !toolkit:
			add("knowledge.embedder.provider: unknown provider %q", e.Provider)
		case (e.Model == "" && !toolkit) || e.Dimensions <= 0:
			add("knowledge.embedder: a model and its dimensions are required")
		}
		out.Embedder = ports.KnowledgeEmbedder{
			CapabilityChoice: ports.CapabilityChoice{Provider: e.Provider, Model: e.Model}, Dimensions: e.Dimensions,
		}
		if e.ConsentedAt != "" {
			at, err := time.Parse(time.RFC3339, e.ConsentedAt)
			if err != nil {
				add("knowledge.embedder.consented_at: an RFC 3339 date is required")
			}
			out.Embedder.ConsentedAt = at
		}
	}
	out.Store = k.Store.store(add)
	out.MaxDocumentBytes = positiveMiB("knowledge.max_document_mib", k.MaxDocumentMiB, add)
	out.MaxExtractedTextBytes = positiveMiB("knowledge.max_extracted_text_mib", k.MaxExtractedTextMiB, add)
	out.EmailAttachments = k.EmailAttachments.limits(add)
	return out, problems
}

// emailAttachmentsFile are the limits of the attachments of the indexed
// mail: a size in MiB, and the formats, as extensions without their dot.
type emailAttachmentsFile struct {
	MaxMiB *int     `yaml:"max_mib,omitempty"`
	Types  []string `yaml:"types,omitempty"`
}

// limits validates the limits: a positive size, known types. A key absent,
// or refused, is the default.
func (f *emailAttachmentsFile) limits(add func(string, ...any)) ports.KnowledgeAttachmentLimits {
	var out ports.KnowledgeAttachmentLimits
	if f == nil {
		return out
	}
	if f.MaxMiB != nil {
		if *f.MaxMiB <= 0 {
			add("knowledge.email_attachments.max_mib: %s", errcode.New(errcode.KnowledgeInvalidAttachmentSize))
		} else {
			out.MaxBytes = int64(*f.MaxMiB) * mib
		}
	}
	if f.Types == nil {
		return out
	}
	known := ports.KnowledgeIndexedTypes()
	types := make([]string, 0, len(f.Types))
	for _, t := range f.Types {
		if !slices.Contains(known, t) {
			add("knowledge.email_attachments.types: %s", errcode.New(errcode.KnowledgeUnknownAttachmentType, "type", t))
			return ports.KnowledgeAttachmentLimits{MaxBytes: out.MaxBytes}
		}
		if !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	if len(types) == 0 {
		add("knowledge.email_attachments.types: %s", errcode.New(errcode.KnowledgeUnknownAttachmentType, "type", ""))
		return ports.KnowledgeAttachmentLimits{MaxBytes: out.MaxBytes}
	}
	out.Types = types
	return out
}

// emailAttachmentsToFile are the limits as the file writes them: nil when
// they are the default.
func emailAttachmentsToFile(l ports.KnowledgeAttachmentLimits) *emailAttachmentsFile {
	if l.MaxBytes <= 0 && l.Types == nil {
		return nil
	}
	return &emailAttachmentsFile{MaxMiB: mibOf(l.MaxBytes), Types: slices.Clone(l.Types)}
}

// positiveMiB is a limit given in MiB, in bytes: 0 when absent or not a
// positive whole number (a problem).
func positiveMiB(key string, v *int, add func(string, ...any)) int64 {
	if v == nil {
		return 0
	}
	if *v <= 0 {
		add("%s: must be a positive whole number", key)
		return 0
	}
	return int64(*v) * mib
}

// mibOf is a limit in bytes as the file writes it: nil when it is the
// default.
func mibOf(bytes int64) *int {
	if bytes <= 0 {
		return nil
	}
	v := int(bytes / mib)
	return &v
}

func knowledgeToFile(k ports.KnowledgeSettings) *knowledgeFile {
	store := storeToFile(k.Store)
	defaultScope, scopes := scopesToFile(k)
	maxDocument, maxText := mibOf(k.MaxDocumentBytes), mibOf(k.MaxExtractedTextBytes)
	attachments := emailAttachmentsToFile(k.EmailAttachments)
	if scopes == nil && !k.Embedder.Chosen() && store == nil && maxDocument == nil && maxText == nil && attachments == nil {
		return nil
	}
	f := &knowledgeFile{
		DefaultScope: defaultScope, Scopes: scopes, Store: store,
		MaxDocumentMiB: maxDocument, MaxExtractedTextMiB: maxText, EmailAttachments: attachments,
	}
	if k.Embedder.Chosen() {
		f.Embedder = &knowledgeEmbedderFile{Provider: k.Embedder.Provider, Model: k.Embedder.Model, Dimensions: k.Embedder.Dimensions}
		if !k.Embedder.ConsentedAt.IsZero() {
			f.Embedder.ConsentedAt = k.Embedder.ConsentedAt.UTC().Format(time.RFC3339)
		}
	}
	return f
}
