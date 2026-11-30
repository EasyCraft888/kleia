package main

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/test/bufconn"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/server"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// TestTheToolkitStoreSwapsWithItsConsent: the Kleia toolkit's index is
// opened through the gateway client, refused while its consent is missing,
// and swapped again when the consent or the toolkit's address changes.
func TestTheToolkitStoreSwapsWithItsConsent(t *testing.T) {
	client := toolkitgrpc.New(toolkitgrpc.Options{Installation: "6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b"})
	t.Cleanup(func() { _ = client.Close() })
	k := &knowledgeEngine{index: &storeIndex{}, toolkit: client}
	s := ports.Settings{Toolkit: ports.ToolkitSettings{URL: "https://toolkit.example.com"}}
	s.Knowledge.Store = ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}}
	if !k.remember(s) {
		t.Fatal("choosing the toolkit's index changed nothing")
	}
	ctx := context.Background()
	if _, err := k.index.Sources(ctx); codeOf(err) != errcode.KnowledgeStoreConsentRequired {
		t.Fatalf("without consent: %v", err)
	}
	s.Knowledge.Store.ConsentedAt = time.Unix(1, 0)
	if !k.remember(s) {
		t.Fatal("the consent changed nothing")
	}
	if _, ok := k.index.get().(*toolkitgrpc.Index); !ok {
		t.Fatalf("index %T", k.index.get())
	}
	if k.remember(s) {
		t.Error("the same settings changed something")
	}
	s.Toolkit.URL = "https://other.example.com"
	if !k.remember(s) {
		t.Error("a new toolkit address changed nothing")
	}
}

// TestTheToolkitStoreIsCheckedByTheGateway: the store's test asks the
// gateway at the toolkit's address; one that does not answer is
// knowledge.store_unreachable.
func TestTheToolkitStoreIsCheckedByTheGateway(t *testing.T) {
	var (
		mu     sync.Mutex
		dialed []string
	)
	client := toolkitgrpc.New(toolkitgrpc.Options{
		Installation: "6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b",
		Dialer: func(_ context.Context, addr string) (net.Conn, error) {
			mu.Lock()
			dialed = append(dialed, addr)
			mu.Unlock()
			return nil, errors.New("down")
		},
	})
	t.Cleanup(func() { _ = client.Close() })
	s := ports.Settings{Toolkit: ports.ToolkitSettings{URL: "http://toolkit.lan:8765"}}
	k := &knowledgeEngine{toolkit: client, settings: func() ports.Settings { return s }}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := k.checkStore(ctx, ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}})
	if c, ok := knowledge.StoreFailure(err); !ok || c.Code != errcode.KnowledgeStoreUnreachable {
		t.Errorf("%v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(dialed) == 0 || dialed[0] != "toolkit.lan:8765" {
		t.Errorf("dialed %v", dialed)
	}
}

// noSources is a gateway index that holds nothing.
type noSources struct{ unavailableIndex }

func (noSources) Sources(context.Context) ([]ports.KnowledgeSource, error) { return nil, nil }
func (noSources) Check(context.Context) error                              { return nil }

// TestTheToolkitStoreFollowsItsKey: a key saved for the toolkit after its
// index was opened goes with the index's next call, with no restart and no
// new index (the store's inputs are unchanged).
func TestTheToolkitStoreFollowsItsKey(t *testing.T) {
	key := strings.Repeat("k", 32)
	lis := bufconn.Listen(1 << 20)
	srv := server.New(gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{
		Index: func(string) (gateway.Index, error) { return noSources{}, nil },
	}}), gateway.SingleKey(key))
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	ref := ports.ToolkitKeyRef(ports.DefaultToolkitURL)
	client := toolkitgrpc.New(toolkitgrpc.Options{
		Installation: "6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b", Secrets: keychain{ref: key},
		Dialer: func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) },
	})
	t.Cleanup(func() { _ = client.Close() })
	var (
		mu sync.Mutex
		s  ports.Settings
	)
	s.Knowledge.Store = ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}}
	current := func() ports.Settings {
		mu.Lock()
		defer mu.Unlock()
		return s
	}
	k := &knowledgeEngine{index: &storeIndex{}, toolkit: client, settings: current}
	k.remember(current())
	ctx := context.Background()
	if _, err := k.index.Sources(ctx); err == nil {
		t.Fatal("the gateway answered a call with no key")
	}
	opened := k.index.get()
	mu.Lock()
	s.Toolkit.APIKey, s.Toolkit.APIKeyFor = ref, ports.DefaultToolkitURL
	mu.Unlock()
	k.remember(current())
	if _, err := k.index.Sources(ctx); err != nil {
		t.Errorf("with the key saved since: %v", err)
	}
	if k.index.get() != opened {
		t.Error("the key reopened the index")
	}
}
