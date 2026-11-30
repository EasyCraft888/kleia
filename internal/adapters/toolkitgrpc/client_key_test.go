package toolkitgrpc_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/server"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// The toolkit's key (E45-2): read at each keyed call, sent as a bearer
// metadata, to the host it was saved for only, never over plain http off
// loopback.

var gatewayKey = strings.Repeat("g", 32)

// keyRef is the reference of the key bound to the default toolkit's host.
var keyRef = ports.ToolkitKeyRef(ports.DefaultToolkitURL)

// vault is an in-memory keychain that counts its reads.
type vault struct {
	mu    sync.Mutex
	value map[ports.SecretRef]string
	fail  error
	reads int
}

func (fake *vault) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.reads++
	if fake.fail != nil {
		return "", fake.fail
	}
	secret, ok := fake.value[ref]
	if !ok {
		return "", fmt.Errorf("vault: %w", ports.ErrSecretNotFound)
	}
	return secret, nil
}

func (fake *vault) set(key string) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.value = map[ports.SecretRef]string{keyRef: key}
}

// authorizations records the authorization metadata of each call.
type authorizations struct {
	mu   sync.Mutex
	seen [][]string
}

func (recorded *authorizations) interceptor() grpc.ServerOption {
	return grpc.ChainUnaryInterceptor(func(ctx context.Context, request any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		incoming, _ := metadata.FromIncomingContext(ctx)
		recorded.mu.Lock()
		recorded.seen = append(recorded.seen, incoming.Get("authorization"))
		recorded.mu.Unlock()
		return next(ctx, request)
	})
}

func (recorded *authorizations) last() []string {
	recorded.mu.Lock()
	defer recorded.mu.Unlock()
	if len(recorded.seen) == 0 {
		return nil
	}
	return recorded.seen[len(recorded.seen)-1]
}

// keyedSetup is a gateway requiring gatewayKey on the default address, and
// a client reading the key from secrets.
func keyedSetup(t *testing.T, secrets *vault) (*toolkitgrpc.Client, *gateways, *authorizations, *embeddertest.Embedder) {
	t.Helper()
	embedder := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	seen := &authorizations{}
	servers := &gateways{listener: map[string]*bufconn.Listener{}}
	listener := bufconn.Listen(1 << 20)
	grpcServer := server.New(gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Embedder: embedder}, Version: "v-test"}),
		gateway.SingleKey(gatewayKey), seen.interceptor())
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)
	servers.listener["127.0.0.1:8765"] = listener
	client := toolkitgrpc.New(toolkitgrpc.Options{Dialer: servers.Dial, Secrets: secrets})
	t.Cleanup(func() { _ = client.Close() })
	return client, servers, seen, embedder
}

// saved is the default toolkit with a key saved for its address.
var saved = ports.ToolkitSettings{APIKey: keyRef, APIKeyFor: ports.DefaultToolkitURL}

func codeOf(err error) errcode.Code {
	if coded, ok := errcode.As(err); ok {
		return coded.Code
	}
	return ""
}

func TestTheKeyIsSentAsABearer(t *testing.T) {
	secrets := &vault{}
	secrets.set(gatewayKey)
	client, _, seen, embedder := keyedSetup(t, secrets)
	if _, err := client.Embedder(saved, ports.ToolkitEmbeddingModel, 4).Embed(context.Background(), ports.EmbedQuery, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if got := seen.last(); !slices.Equal(got, []string{"Bearer " + gatewayKey}) {
		t.Errorf("authorization %v", got)
	}
	if dimensions, err := client.ProbeEmbeddings(context.Background(), saved, ""); err != nil || dimensions != 4 {
		t.Errorf("probe: %d, %v", dimensions, err)
	}
	if err := client.CheckKey(context.Background(), saved); err != nil {
		t.Errorf("check key: %v", err)
	}
	if len(embedder.Calls()) != 2 {
		t.Errorf("upstream calls %d", len(embedder.Calls()))
	}
}

func TestARefusedKeyIsUnauthorized(t *testing.T) {
	secrets := &vault{}
	secrets.set("wrong")
	client, _, _, embedder := keyedSetup(t, secrets)
	_, err := client.Embedder(saved, ports.ToolkitEmbeddingModel, 4).Embed(context.Background(), ports.EmbedQuery, []string{"x"})
	if codeOf(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("wrong key: %v", err)
	}
	if err := client.CheckKey(context.Background(), saved); codeOf(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("check wrong key: %v", err)
	}
	// No key saved: nothing sent, and the gateway refuses.
	if err := client.CheckKey(context.Background(), ports.ToolkitSettings{}); codeOf(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("check without key: %v", err)
	}
	if len(embedder.Calls()) != 0 {
		t.Error("a refused call reached the upstream")
	}
}

func TestAKeySavedForAnotherHostIsNotSent(t *testing.T) {
	secrets := &vault{}
	secrets.set(gatewayKey)
	client, _, seen, _ := keyedSetup(t, secrets)
	other := ports.ToolkitSettings{APIKey: keyRef, APIKeyFor: "https://elsewhere.example.com"}
	if err := client.CheckKey(context.Background(), other); codeOf(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("check: %v", err)
	}
	if got := seen.last(); len(got) != 0 || secrets.reads != 0 {
		t.Errorf("authorization %v, keychain read %d times", got, secrets.reads)
	}
}

// TestAReferenceOfAnotherHostIsNotRead: a binding to the toolkit's address
// whose reference is not that host's (a stale snapshot, a hand edit) reads
// nothing from the keychain and sends nothing.
func TestAReferenceOfAnotherHostIsNotRead(t *testing.T) {
	secrets := &vault{value: map[ports.SecretRef]string{ports.ToolkitKeyRef("https://elsewhere.example.com"): gatewayKey}}
	client, _, seen, _ := keyedSetup(t, secrets)
	for _, ref := range []ports.SecretRef{ports.ToolkitKeyRef("https://elsewhere.example.com"), ports.ToolkitKeyRefPrefix, "provider/openai"} {
		mismatched := ports.ToolkitSettings{APIKey: ref, APIKeyFor: ports.DefaultToolkitURL}
		if err := client.CheckKey(context.Background(), mismatched); codeOf(err) != errcode.SettingsProviderUnauthorized {
			t.Errorf("%s: check: %v", ref, err)
		}
	}
	if got := seen.last(); len(got) != 0 || secrets.reads != 0 {
		t.Errorf("authorization %v, keychain read %d times", got, secrets.reads)
	}
}

func TestAKeyOverPlainHTTPOffLoopbackIsNeverDialled(t *testing.T) {
	secrets := &vault{}
	secrets.set(gatewayKey)
	client, servers, _, _ := keyedSetup(t, secrets)
	lan := ports.ToolkitSettings{URL: "http://192.168.1.10:8765", Trusted: true, APIKey: ports.ToolkitKeyRef("http://192.168.1.10:8765"), APIKeyFor: "http://192.168.1.10:8765"}
	if err := client.CheckKey(context.Background(), lan); codeOf(err) != errcode.SettingsInsecureTransport {
		t.Errorf("check: %v", err)
	}
	_, err := client.Embedder(lan, ports.ToolkitEmbeddingModel, 4).Embed(context.Background(), ports.EmbedQuery, []string{"x"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInsecureTransport || coded.Params["id"] != ports.KleiaToolkit {
		t.Errorf("embed: %v", err)
	}
	servers.mu.Lock()
	defer servers.mu.Unlock()
	if len(servers.dial) != 0 || secrets.reads != 0 {
		t.Errorf("dialled %v, keychain read %d times", servers.dial, secrets.reads)
	}
}

func TestKeychainFailures(t *testing.T) {
	missing := &vault{}
	client, _, _, _ := keyedSetup(t, missing)
	if err := client.CheckKey(context.Background(), saved); codeOf(err) != errcode.SettingsProviderKeyMissing {
		t.Errorf("missing: %v", err)
	}
	empty := &vault{}
	empty.set("")
	client, _, _, _ = keyedSetup(t, empty)
	if err := client.CheckKey(context.Background(), saved); codeOf(err) != errcode.SettingsProviderKeyMissing {
		t.Errorf("empty: %v", err)
	}
	broken := &vault{fail: errors.New("locked")}
	client, _, _, _ = keyedSetup(t, broken)
	if _, err := client.ProbeEmbeddings(context.Background(), saved, ""); codeOf(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("broken: %v", err)
	}
	none := toolkitgrpc.New(toolkitgrpc.Options{})
	if err := none.CheckKey(context.Background(), saved); codeOf(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("no keychain: %v", err)
	}
	if err := none.CheckKey(context.Background(), ports.ToolkitSettings{URL: "ftp://x"}); err == nil || codeOf(err) != "" {
		t.Errorf("bad address: %v", err)
	}
}

func TestANewKeyRebuildsTheConnection(t *testing.T) {
	secrets := &vault{}
	secrets.set("first")
	client, servers, seen, _ := keyedSetup(t, secrets)
	_ = client.CheckKey(context.Background(), saved)
	_ = client.CheckKey(context.Background(), saved)
	secrets.set(gatewayKey)
	if err := client.CheckKey(context.Background(), saved); err != nil {
		t.Fatal(err)
	}
	// Health and Info need no key: they reuse the keyed connection, and
	// never read the keychain.
	reads := secrets.reads
	if !client.Health(context.Background(), saved) {
		t.Error("health")
	}
	if _, err := client.Info(context.Background(), saved); err != nil {
		t.Error(err)
	}
	if secrets.reads != reads {
		t.Errorf("health and info read the keychain")
	}
	servers.mu.Lock()
	dialled := len(servers.dial)
	servers.mu.Unlock()
	if dialled != 2 {
		t.Errorf("dialled %d times, want one per key", dialled)
	}
	if got := seen.last(); len(got) != 0 {
		t.Errorf("Info carried %v", got)
	}
}
