package wails

import (
	"context"
	"log/slog"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// The vector store of the semantic search section (ADR 0086): the local
// index or the Kleia toolkit's (E45-5), which has no address, collection or
// key of its own.

// KnowledgeStoreView is a vector store as the form sends it: kind
// "kleia_toolkit", or "" for the local index.
type KnowledgeStoreView struct {
	Kind string `json:"kind"`
}

// KnowledgeStoreStateView is the chosen vector store. For the toolkit's
// index, URL is the toolkit's address, Remote tells that the indexed
// content leaves the machine for it (ToolkitSettings.LeavesMachine; never
// for the local index), ConsentedAt is the date of the consent to it (zero
// for none) and Error the code of the store's failure that stopped the
// last pass.
type KnowledgeStoreStateView struct {
	Kind        string    `json:"kind"`
	URL         string    `json:"url"`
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
func (service *KnowledgeService) indexed(ctx context.Context, store ports.KnowledgeStore) ([]ports.KnowledgeSource, string, error) {
	if store.Local() {
		indexed, err := service.dependencies.Indexed(ctx)
		return indexed, "", fail(err)
	}
	bounded, cancel := context.WithTimeout(ctx, indexTimeout)
	defer cancel()
	indexed, err := service.dependencies.Indexed(bounded)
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

// storeState is the chosen store as the section shows it. The toolkit's
// index is shown with the toolkit's address and its failure: the listing
// of Get first, then the last pass's. There is no store key to check.
func storeState(settings ports.Settings, progress knowledge.Progress, listing string) KnowledgeStoreStateView {
	store := settings.Knowledge.Store
	if store.Local() {
		return KnowledgeStoreStateView{}
	}
	view := KnowledgeStoreStateView{
		Kind: store.Provider, URL: settings.Toolkit.BaseURL(), Remote: settings.Toolkit.LeavesMachine(), ConsentedAt: store.ConsentedAt,
	}
	switch {
	case listing != "":
		view.Error = listing
	case progress.State == knowledge.Failed && knowledge.StoreCode(progress.Error):
		view.Error = string(progress.Error)
	}
	return view
}

// storeOf validates the form: the local index or the toolkit's.
func storeOf(view KnowledgeStoreView) (ports.KnowledgeStore, error) {
	switch view.Kind {
	case "":
		return ports.KnowledgeStore{}, nil
	case ports.KleiaToolkit:
		return ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: view.Kind}}, nil
	default:
		return ports.KnowledgeStore{}, fail(errcode.New(errcode.SettingsUnknownProvider, "id", view.Kind))
	}
}

// SetStore chooses the vector store. The interface announces the full
// reindex before calling: the new store starts empty and the pass the save
// starts fills it; the previous store is left as it is. The toolkit's
// index, when the toolkit is on another computer and not trusted, stores
// the user's consent, dated; it is kept while the toolkit's index stays
// chosen. A change of kind writes one line to the application log. Nothing
// is sent to the store: saving does not test.
func (service *KnowledgeService) SetStore(view KnowledgeStoreView) error {
	choice, err := storeOf(view)
	if err != nil {
		return err
	}
	settings := service.dependencies.Store.Current()
	previous := settings.Knowledge.Store
	if choice.Provider == ports.KleiaToolkit && settings.Toolkit.LeavesMachine() {
		choice.ConsentedAt = previous.ConsentedAt
		if previous.Provider != ports.KleiaToolkit || choice.ConsentedAt.IsZero() {
			choice.ConsentedAt = service.dependencies.Now().UTC().Truncate(time.Second)
		}
	}
	settings.Knowledge.Store = choice
	if err := service.save(settings); err != nil {
		return err
	}
	if previous.Provider != choice.Provider {
		slog.Info("provider choice changed", "capability", string(ports.CapabilityVectorStore),
			"from", choiceID(previous.CapabilityChoice), "to", choiceID(choice.CapabilityChoice))
	}
	return nil
}

// TestStore tests the store of the form, reading only: the gateway's check
// of this installation's index, with the toolkit's address and key. The
// local index is not tested. It saves nothing.
func (service *KnowledgeService) TestStore(ctx context.Context, view KnowledgeStoreView) error {
	store, err := storeOf(view)
	if err != nil || store.Local() {
		return err
	}
	if service.dependencies.CheckStore == nil {
		return fail(errcode.New(errcode.KnowledgeStoreUnreachable))
	}
	return fail(service.dependencies.CheckStore(ctx))
}
