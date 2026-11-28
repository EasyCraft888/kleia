package knowledge_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

func TestStoreFailureKeepsTheStoreCodes(t *testing.T) {
	for _, c := range []struct {
		err  error
		code errcode.Code
	}{
		{errcode.Wrap(errcode.KnowledgeStoreForeignCollection, errors.New("x"), "collection", "notes"), errcode.KnowledgeStoreForeignCollection},
		{errcode.Wrap(errcode.SettingsProviderKeyMissing, fmt.Errorf("k: %w", ports.ErrKnowledgeStoreKey), "id", "qdrant"), errcode.SettingsProviderKeyMissing},
		{errcode.Wrap(errcode.SettingsKeychainUnavailable, fmt.Errorf("k: %w", ports.ErrKnowledgeStoreKey)), errcode.SettingsKeychainUnavailable},
		{fmt.Errorf("plain: %w", ports.ErrKnowledgeStoreUnreachable), errcode.KnowledgeStoreUnreachable},
		{errcode.Wrap(errcode.SettingsProviderUnauthorized, fmt.Errorf("k: %w", ports.ErrKnowledgeStoreUnauthorized), "id", ports.KleiaToolkit), errcode.SettingsProviderUnauthorized},
		{errcode.Wrap(errcode.SettingsInsecureTransport, fmt.Errorf("t: %w", ports.ErrKnowledgeStoreKey), "id", ports.KleiaToolkit), errcode.SettingsInsecureTransport},
		{errcode.Wrap(errcode.KnowledgeStoreNotHosted, fmt.Errorf("t: %w", ports.ErrKnowledgeStoreUnreachable), "id", ports.KleiaToolkit), errcode.KnowledgeStoreNotHosted},
	} {
		got, ok := knowledge.StoreFailure(c.err)
		if !ok || got.Code != c.code || errors.Unwrap(got) != nil {
			t.Errorf("%v: %v %v, want %s without its cause", c.err, got, ok, c.code)
		}
		if !knowledge.StoreCode(c.code) {
			t.Errorf("%s is not a code of the store", c.code)
		}
	}
	if got, _ := knowledge.StoreFailure(errcode.Wrap(errcode.KnowledgeStoreForeignCollection, nil, "collection", "notes")); got.Params["collection"] != "notes" {
		t.Errorf("params lost: %v", got)
	}
	for _, err := range []error{errors.New("boom"), errcode.New(errcode.SettingsProviderKeyMissing, "id", "openai")} {
		if _, ok := knowledge.StoreFailure(err); ok {
			t.Errorf("%v taken for a failure of the store", err)
		}
	}
	if !knowledge.StoreCode(errcode.SettingsToolkitOutdated) {
		t.Error("an outdated toolkit gateway is not named by the store section")
	}
	if knowledge.StoreCode(errcode.KnowledgeEmbedderUnavailable) {
		t.Error("an embedder code taken for the store's")
	}
}
