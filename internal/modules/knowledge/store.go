package knowledge

import (
	"errors"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// StoreFailure returns the coded error of a failure of the vector store
// (E38-12), and whether err is one: a store that does not answer, refuses
// the key or the request, holds a foreign collection, or whose key cannot
// be read (settings.provider_key_missing, settings.keychain_unavailable).
// The cause is not kept: it never reaches the model nor the interface.
func StoreFailure(err error) (*errcode.Error, bool) {
	c, coded := errcode.As(err)
	store := errors.Is(err, ports.ErrKnowledgeStoreUnreachable) || errors.Is(err, ports.ErrKnowledgeStoreUnauthorized) ||
		errors.Is(err, ports.ErrKnowledgeStoreKey) || (coded && strings.HasPrefix(string(c.Code), "knowledge.store_"))
	switch {
	case !store:
		return nil, false
	case !coded:
		return errcode.New(errcode.KnowledgeStoreUnreachable), true
	}
	out := errcode.New(c.Code)
	out.Params = c.Params
	return out, true
}

// StoreCode tells whether code, the failure of a pass, comes from the
// store: the embedder's failures are knowledge.embedder_* (and the local
// runtime's), never a settings code. The Kleia toolkit's index adds its
// key refused (settings.provider_unauthorized) or kept off plain http
// (settings.insecure_transport), and an outdated toolkit gateway
// (settings.toolkit_outdated, E45-6).
func StoreCode(code errcode.Code) bool {
	return strings.HasPrefix(string(code), "knowledge.store_") ||
		code == errcode.SettingsProviderKeyMissing || code == errcode.SettingsKeychainUnavailable ||
		code == errcode.SettingsProviderUnauthorized || code == errcode.SettingsInsecureTransport ||
		code == errcode.SettingsToolkitOutdated
}
