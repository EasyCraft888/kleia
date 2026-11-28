package wails

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/adapters/qdrant"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// The vector store of the semantic search section (E38-12): the local
// index or a Qdrant server, its key and its connection test.

// storeKeyRef is the keychain reference of the Qdrant key.
const storeKeyRef = ports.SecretRef("provider/" + ports.KnowledgeStoreQdrant)

// defaultStoreCollection is the collection when the form names none.
const defaultStoreCollection = "kleia"

// KnowledgeStoreView is a vector store as the form sends it: kind
// "qdrant", or "" for the local index.
type KnowledgeStoreView struct {
	Kind       string `json:"kind"`
	URL        string `json:"url"`
	Collection string `json:"collection"`
	Trusted    bool   `json:"trusted"`
	// APIKey is the key typed in the form, read by TestStore only; SetStore
	// ignores it (SetStoreKey writes the key).
	APIKey string `json:"apiKey,omitempty"`
}

// KnowledgeStoreStateView is the chosen vector store: ConsentedAt is the
// date of the consent to a server on another computer (zero for none),
// Error the code of the store's failure that stopped the last pass.
// Remote: the indexed content leaves the machine for the store
// (ports.LeavesMachine; never for the local index).
type KnowledgeStoreStateView struct {
	Kind        string    `json:"kind"`
	URL         string    `json:"url"`
	Collection  string    `json:"collection"`
	Trusted     bool      `json:"trusted"`
	Remote      bool      `json:"remote"`
	ConsentedAt time.Time `json:"consentedAt"`
	Error       string    `json:"error"`
}

// indexTimeout bounds the listing of a remote store's sources in Get: a
// server that does not answer must not hold the section.
const indexTimeout = 3 * time.Second

// indexed lists the indexed sources. A remote store that fails shows no
// counts and its code with the store (storeErr): the section stays usable
// to choose another store. A failure of the local index fails the section.
func (s *KnowledgeService) indexed(ctx context.Context, store ports.KnowledgeStore) ([]ports.KnowledgeSource, string, error) {
	if store.Local() {
		indexed, err := s.deps.Indexed(ctx)
		return indexed, "", fail(err)
	}
	bounded, cancel := context.WithTimeout(ctx, indexTimeout)
	defer cancel()
	indexed, err := s.deps.Indexed(bounded)
	switch {
	case err == nil:
		return indexed, "", nil
	case ctx.Err() != nil:
		return nil, "", fail(ctx.Err())
	case bounded.Err() != nil:
		return nil, string(errcode.KnowledgeStoreUnreachable), nil
	}
	if coded, ok := knowledge.StoreFailure(err); ok {
		return nil, string(coded.Code), nil
	}
	return nil, string(errcode.KnowledgeStoreUnreachable), nil
}

// storeState is the chosen store and its failure: a key saved for another
// address first, then the listing of Get, then the last pass's.
func storeState(s ports.KnowledgeStore, p knowledge.Progress, listing string) KnowledgeStoreStateView {
	v := KnowledgeStoreStateView{
		Kind: s.Provider, URL: s.URL, Collection: s.Collection, Trusted: s.Trusted, ConsentedAt: s.ConsentedAt,
		Remote: !s.Local() && ports.LeavesMachine(s.URL, s.Trusted),
	}
	switch {
	case s.Local():
	case s.APIKey != "" && !s.KeyFits(s.URL):
		v.Error = string(errcode.SettingsProviderKeyMissing)
	case listing != "":
		v.Error = listing
	case p.State == knowledge.Failed && knowledge.StoreCode(p.Error):
		v.Error = string(p.Error)
	}
	return v
}

// storeOf validates the form: a Qdrant store needs an http or https
// address with no path or query (qdrant.CheckAddress: the index would
// refuse it); an empty collection is the default one.
func storeOf(v KnowledgeStoreView) (ports.KnowledgeStore, error) {
	switch v.Kind {
	case "":
		return ports.KnowledgeStore{}, nil
	case ports.KleiaToolkit:
		// The toolkit's index uses the toolkit's address and trust: the
		// form's are ignored.
		return ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: v.Kind}}, nil
	case ports.KnowledgeStoreQdrant:
	default:
		return ports.KnowledgeStore{}, fail(errcode.New(errcode.SettingsUnknownProvider, "id", v.Kind))
	}
	url, err := normalizeBaseURL(v.URL)
	if err == nil && url == "" {
		err = errcode.New(errcode.SettingsInvalidURL)
	}
	if err == nil {
		err = qdrant.CheckAddress(url)
	}
	if err != nil {
		return ports.KnowledgeStore{}, fail(err)
	}
	collection := strings.TrimSpace(v.Collection)
	if collection == "" {
		collection = defaultStoreCollection
	}
	return ports.KnowledgeStore{
		CapabilityChoice: ports.CapabilityChoice{Provider: v.Kind}, URL: url, Collection: collection, Trusted: v.Trusted,
	}, nil
}

// SetStore chooses the vector store. The interface announces the full
// reindex before calling: the new store starts empty and the pass the save
// starts fills it; the previous store is left as it is. A store on another
// computer, unless trusted, stores the user's consent, dated; it is kept
// while the same kind, address and collection are saved again. A change of
// kind writes one line to the application log. Nothing is sent to the
// store: saving does not test.
func (s *KnowledgeService) SetStore(v KnowledgeStoreView) error {
	choice, err := storeOf(v)
	if err != nil {
		return err
	}
	settings := s.deps.Store.Current()
	previous := settings.Knowledge.Store
	// The key stays bound to the address it was typed for: another host
	// needs it typed again (SetStoreKey). A key typed before any address
	// is bound to the first one.
	choice.APIKey, choice.APIKeyFor = previous.APIKey, previous.APIKeyFor
	if choice.APIKey != "" && choice.APIKeyFor == "" && choice.Provider == ports.KnowledgeStoreQdrant {
		choice.APIKeyFor = choice.URL
	}
	if choice.Provider == ports.KleiaToolkit {
		toolkitStoreConsent(&choice, previous, settings.Toolkit, s.deps.Now())
	} else if !choice.Local() && ports.LeavesMachine(choice.URL, choice.Trusted) {
		same := previous.Provider == choice.Provider && previous.URL == choice.URL && previous.Collection == choice.Collection
		choice.ConsentedAt = previous.ConsentedAt
		if !same || choice.ConsentedAt.IsZero() {
			choice.ConsentedAt = s.deps.Now().UTC().Truncate(time.Second)
		}
	}
	settings.Knowledge.Store = choice
	if err := s.save(settings); err != nil {
		return err
	}
	if previous.Provider != choice.Provider {
		slog.Info("provider choice changed", "capability", string(ports.CapabilityVectorStore),
			"from", choiceID(previous.CapabilityChoice), "to", choiceID(choice.CapabilityChoice))
	}
	return nil
}

// SetStoreKey writes the vector store's key to the keychain, for the
// address of the chosen store: it is sent to that host only. The
// configuration keeps its reference, provider/qdrant, and that address. An
// empty key deletes the saved one: the store is reached without a key.
func (s *KnowledgeService) SetStoreKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if s.deps.Secrets == nil {
		return fail(errcode.New(errcode.SettingsKeychainUnavailable))
	}
	settings := s.deps.Store.Current()
	store := &settings.Knowledge.Store
	if key == "" {
		if store.APIKey != "" {
			if err := s.deps.Secrets.Delete(ctx, store.APIKey); err != nil && !errors.Is(err, ports.ErrSecretNotFound) {
				return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
			}
		}
		store.APIKey, store.APIKeyFor = "", ""
		return s.save(settings)
	}
	if store.APIKey == "" {
		store.APIKey = storeKeyRef
	}
	if err := s.deps.Secrets.Set(ctx, store.APIKey, key); err != nil {
		return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
	}
	store.APIKeyFor = ""
	if !store.Local() {
		store.APIKeyFor = store.URL
	}
	return s.save(settings)
}

// TestStore tests the store of the form, reading only: the server's
// version, the key, and that the collection, if it exists, is Kleia's. The
// key typed in the form is used when given, else the keychain's, only for
// the address it was saved for. It saves nothing.
func (s *KnowledgeService) TestStore(ctx context.Context, v KnowledgeStoreView) error {
	store, err := storeOf(v)
	if err != nil || store.Local() {
		return err
	}
	if s.deps.CheckStore == nil {
		return fail(errcode.New(errcode.KnowledgeStoreUnreachable))
	}
	if store.Provider == ports.KleiaToolkit {
		// The toolkit's key is the toolkit's: no store key to read.
		return fail(s.deps.CheckStore(ctx, store))
	}
	saved := s.deps.Store.Current().Knowledge.Store
	store.APIKey, store.APIKeyFor = saved.APIKey, saved.APIKeyFor
	if key := strings.TrimSpace(v.APIKey); key != "" {
		if store.APIKey == "" {
			store.APIKey = storeKeyRef
		}
		store.APIKeyFor = store.URL
		ctx = context.WithValue(ctx, typedStoreKey{}, key)
	} else if store.APIKey != "" && !store.KeyFits(store.URL) {
		// The saved key is for another address: it is not sent here.
		return fail(errcode.Wrap(errcode.SettingsProviderKeyMissing, ports.ErrKnowledgeStoreKey, "id", ports.KnowledgeStoreQdrant))
	}
	return fail(s.deps.CheckStore(ctx, store))
}

type typedStoreKey struct{}

// TypedStoreKey is the key typed in the form of a connection test, if any:
// CheckStore reads it instead of the keychain's, which TestStore never
// writes.
func TypedStoreKey(ctx context.Context) (string, bool) {
	key, ok := ctx.Value(typedStoreKey{}).(string)
	return key, ok
}

// toolkitStoreConsent records the consent to the toolkit's index when the
// toolkit at t leaves the machine: kept while the toolkit's index stays
// chosen, dated now otherwise.
func toolkitStoreConsent(choice *ports.KnowledgeStore, previous ports.KnowledgeStore, t ports.ToolkitSettings, now time.Time) {
	if !t.LeavesMachine() {
		return
	}
	choice.ConsentedAt = previous.ConsentedAt
	if previous.Provider != ports.KleiaToolkit || choice.ConsentedAt.IsZero() {
		choice.ConsentedAt = now.UTC().Truncate(time.Second)
	}
}

// toolkitStoreState is the toolkit's index as the section shows it: the
// toolkit's address, remote when content leaves the machine for it, and
// its failure; there is no store key to check.
func toolkitStoreState(t ports.ToolkitSettings, s ports.KnowledgeStore, p knowledge.Progress, listing string) KnowledgeStoreStateView {
	v := KnowledgeStoreStateView{
		Kind: s.Provider, URL: t.BaseURL(), Trusted: t.Trusted, Remote: t.LeavesMachine(), ConsentedAt: s.ConsentedAt,
	}
	switch {
	case listing != "":
		v.Error = listing
	case p.State == knowledge.Failed && knowledge.StoreCode(p.Error):
		v.Error = string(p.Error)
	}
	return v
}
