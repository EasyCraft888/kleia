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
func (knowledge *knowledgeFile) scopes(add func(string, ...any)) ([]ports.KnowledgeScope, string) {
	if len(knowledge.Scopes) == 0 {
		var paths []string
		for i, source := range knowledge.Sources {
			if strings.TrimSpace(source) == "" || !filepath.IsAbs(source) {
				add("knowledge.sources[%d]: %s", i, errcode.New(errcode.KnowledgeInvalidSource, "path", source))
				continue
			}
			paths = append(paths, filepath.Clean(source))
		}
		return []ports.KnowledgeScope{scope.Default(paths)}, scope.DefaultID
	}
	if len(knowledge.Sources) > 0 {
		add("knowledge.sources: %s", errcode.New(errcode.KnowledgeInvalidSource, "path", strings.Join(knowledge.Sources, ", ")))
	}
	out := make([]ports.KnowledgeScope, 0, len(knowledge.Scopes))
	for _, entry := range knowledge.Scopes {
		scope := ports.KnowledgeScope{ID: entry.ID, Name: entry.Name}
		for _, source := range entry.Sources {
			ref := source.Ref
			if source.Kind == ports.KnowledgeFile && filepath.IsAbs(ref) {
				ref = filepath.Clean(ref)
			}
			scope.Sources = append(scope.Sources, ports.KnowledgeScopeSource{
				Kind: source.Kind, Ref: ref, Include: rules(source.Include), Exclude: rules(source.Exclude),
			})
		}
		out = append(out, scope)
	}
	return out, knowledge.DefaultScope
}

func rules(files []knowledgeRuleFile) []ports.KnowledgeRule {
	var out []ports.KnowledgeRule
	for _, rule := range files {
		out = append(out, ports.KnowledgeRule{Dimension: rule.Dimension, Value: rule.Value})
	}
	return out
}

func rulesToFile(knowledgeRules []ports.KnowledgeRule) []knowledgeRuleFile {
	var out []knowledgeRuleFile
	for _, rule := range knowledgeRules {
		out = append(out, knowledgeRuleFile{Dimension: rule.Dimension, Value: rule.Value})
	}
	return out
}

// emptyDefault tells whether the scopes are only the empty default scope,
// which a file with no scope reads as: nothing to write.
func emptyDefault(settings ports.KnowledgeSettings) bool {
	return settings.DefaultScope == scope.DefaultID && len(settings.Scopes) == 1 && settings.Scopes[0].ID == scope.DefaultID &&
		settings.Scopes[0].Name == scope.DefaultName && len(settings.Scopes[0].Sources) == 0
}

func scopesToFile(settings ports.KnowledgeSettings) (string, []knowledgeScopeFile) {
	if len(settings.Scopes) == 0 || emptyDefault(settings) {
		return "", nil
	}
	out := make([]knowledgeScopeFile, 0, len(settings.Scopes))
	for _, scope := range settings.Scopes {
		knowledgeScope := knowledgeScopeFile{ID: scope.ID, Name: scope.Name}
		for _, source := range scope.Sources {
			knowledgeScope.Sources = append(knowledgeScope.Sources, knowledgeSourceFile{
				Kind: source.Kind, Ref: source.Ref, Include: rulesToFile(source.Include), Exclude: rulesToFile(source.Exclude),
			})
		}
		out = append(out, knowledgeScope)
	}
	return settings.DefaultScope, out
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
func (store *knowledgeStoreFile) store(add func(string, ...any)) ports.KnowledgeStore {
	if store == nil {
		return ports.KnowledgeStore{}
	}
	out := ports.KnowledgeStore{APIKey: ports.SecretRef(store.APIKey), APIKeyFor: store.APIKeyFor}
	if store.APIKey != "" && !out.APIKey.Valid() {
		add("knowledge.store.api_key must be a reference to the keyring (e.g. provider/qdrant), never the key itself")
	}
	switch store.Kind {
	case "":
		return out
	case ports.KnowledgeStoreQdrant:
	case ports.KleiaToolkit:
		// The toolkit's index (E45-5) uses the toolkit's address, trust and
		// key: the section holds the kind and the consent only.
		out.Provider, out.ConsentedAt = store.Kind, store.consentedAt(add)
		return out
	default:
		add("knowledge.store.kind: unknown store %q", store.Kind)
		return out
	}
	if parsed, err := url.Parse(store.URL); err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		add("knowledge.store.url: an http or https address is required")
	}
	out.Provider, out.URL, out.Collection, out.Trusted = store.Kind, store.URL, store.Collection, store.Trusted
	if out.Collection == "" {
		out.Collection = defaultCollection
	}
	if store.ConsentedAt != "" {
		consentedAt, err := time.Parse(time.RFC3339, store.ConsentedAt)
		if err != nil {
			add("knowledge.store.consented_at: an RFC 3339 date is required")
		}
		out.ConsentedAt = consentedAt
	}
	return out
}

// consentedAt is the date of the consent to the store, zero for none.
func (store *knowledgeStoreFile) consentedAt(add func(string, ...any)) time.Time {
	if store.ConsentedAt == "" {
		return time.Time{}
	}
	consentedAt, err := time.Parse(time.RFC3339, store.ConsentedAt)
	if err != nil {
		add("knowledge.store.consented_at: an RFC 3339 date is required")
	}
	return consentedAt
}

func storeToFile(store ports.KnowledgeStore) *knowledgeStoreFile {
	if store.Local() && store.APIKey == "" {
		return nil
	}
	knowledgeStore := &knowledgeStoreFile{APIKey: string(store.APIKey)}
	if store.APIKey != "" {
		knowledgeStore.APIKeyFor = store.APIKeyFor
	}
	if store.Chosen() {
		knowledgeStore.Kind, knowledgeStore.URL, knowledgeStore.Collection, knowledgeStore.Trusted = store.Provider, store.URL, store.Collection, store.Trusted
		if !store.ConsentedAt.IsZero() {
			knowledgeStore.ConsentedAt = store.ConsentedAt.UTC().Format(time.RFC3339)
		}
	}
	return knowledgeStore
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
func (knowledge *knowledgeFile) knowledge(providers map[string]bool, problems []string) (ports.KnowledgeSettings, []string) {
	out := ports.KnowledgeSettings{Scopes: []ports.KnowledgeScope{scope.Default(nil)}, DefaultScope: scope.DefaultID}
	if knowledge == nil {
		return out, problems
	}
	add := func(format string, arguments ...any) { problems = append(problems, fmt.Sprintf(format, arguments...)) }
	out.Scopes, out.DefaultScope = knowledge.scopes(add)
	if err := scope.Validate(out); err != nil {
		add("knowledge.scopes: %s", err)
	}
	if embedder := knowledge.Embedder; embedder != nil && embedder.Provider != "" {
		// The Kleia toolkit is an endpoint, not a provider of the list; an
		// empty model is its own (ADR 0065).
		toolkit := embedder.Provider == ports.KleiaToolkit
		switch {
		case !providers[embedder.Provider] && !toolkit:
			add("knowledge.embedder.provider: unknown provider %q", embedder.Provider)
		case (embedder.Model == "" && !toolkit) || embedder.Dimensions <= 0:
			add("knowledge.embedder: a model and its dimensions are required")
		}
		out.Embedder = ports.KnowledgeEmbedder{
			CapabilityChoice: ports.CapabilityChoice{Provider: embedder.Provider, Model: embedder.Model}, Dimensions: embedder.Dimensions,
		}
		if embedder.ConsentedAt != "" {
			consentedAt, err := time.Parse(time.RFC3339, embedder.ConsentedAt)
			if err != nil {
				add("knowledge.embedder.consented_at: an RFC 3339 date is required")
			}
			out.Embedder.ConsentedAt = consentedAt
		}
	}
	out.Store = knowledge.Store.store(add)
	out.MaxDocumentBytes = positiveMiB("knowledge.max_document_mib", knowledge.MaxDocumentMiB, add)
	out.MaxExtractedTextBytes = positiveMiB("knowledge.max_extracted_text_mib", knowledge.MaxExtractedTextMiB, add)
	out.EmailAttachments = knowledge.EmailAttachments.limits(add)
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
func (emailAttachments *emailAttachmentsFile) limits(add func(string, ...any)) ports.KnowledgeAttachmentLimits {
	var out ports.KnowledgeAttachmentLimits
	if emailAttachments == nil {
		return out
	}
	if emailAttachments.MaxMiB != nil {
		if *emailAttachments.MaxMiB <= 0 {
			add("knowledge.email_attachments.max_mib: %s", errcode.New(errcode.KnowledgeInvalidAttachmentSize))
		} else {
			out.MaxBytes = int64(*emailAttachments.MaxMiB) * mib
		}
	}
	if emailAttachments.Types == nil {
		return out
	}
	known := ports.KnowledgeIndexedTypes()
	types := make([]string, 0, len(emailAttachments.Types))
	for _, name := range emailAttachments.Types {
		if !slices.Contains(known, name) {
			add("knowledge.email_attachments.types: %s", errcode.New(errcode.KnowledgeUnknownAttachmentType, "type", name))
			return ports.KnowledgeAttachmentLimits{MaxBytes: out.MaxBytes}
		}
		if !slices.Contains(types, name) {
			types = append(types, name)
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
func emailAttachmentsToFile(limits ports.KnowledgeAttachmentLimits) *emailAttachmentsFile {
	if limits.MaxBytes <= 0 && limits.Types == nil {
		return nil
	}
	return &emailAttachmentsFile{MaxMiB: mibOf(limits.MaxBytes), Types: slices.Clone(limits.Types)}
}

// positiveMiB is a limit given in MiB, in bytes: 0 when absent or not a
// positive whole number (a problem).
func positiveMiB(key string, mebibytes *int, add func(string, ...any)) int64 {
	if mebibytes == nil {
		return 0
	}
	if *mebibytes <= 0 {
		add("%s: must be a positive whole number", key)
		return 0
	}
	return int64(*mebibytes) * mib
}

// mibOf is a limit in bytes as the file writes it: nil when it is the
// default.
func mibOf(bytes int64) *int {
	if bytes <= 0 {
		return nil
	}
	mebibytes := int(bytes / mib)
	return &mebibytes
}

func knowledgeToFile(settings ports.KnowledgeSettings) *knowledgeFile {
	store := storeToFile(settings.Store)
	defaultScope, scopes := scopesToFile(settings)
	maxDocument, maxText := mibOf(settings.MaxDocumentBytes), mibOf(settings.MaxExtractedTextBytes)
	attachments := emailAttachmentsToFile(settings.EmailAttachments)
	if scopes == nil && !settings.Embedder.Chosen() && store == nil && maxDocument == nil && maxText == nil && attachments == nil {
		return nil
	}
	knowledge := &knowledgeFile{
		DefaultScope: defaultScope, Scopes: scopes, Store: store,
		MaxDocumentMiB: maxDocument, MaxExtractedTextMiB: maxText, EmailAttachments: attachments,
	}
	if settings.Embedder.Chosen() {
		knowledge.Embedder = &knowledgeEmbedderFile{Provider: settings.Embedder.Provider, Model: settings.Embedder.Model, Dimensions: settings.Embedder.Dimensions}
		if !settings.Embedder.ConsentedAt.IsZero() {
			knowledge.Embedder.ConsentedAt = settings.Embedder.ConsentedAt.UTC().Format(time.RFC3339)
		}
	}
	return knowledge
}
