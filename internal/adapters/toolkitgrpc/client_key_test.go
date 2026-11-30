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

func (v *vault) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.reads++
	if v.fail != nil {
		return "", v.fail
	}
	s, ok := v.value[ref]
	if !ok {
		return "", fmt.Errorf("vault: %w", ports.ErrSecretNotFound)
	}
	return s, nil
}

func (v *vault) set(key string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.value = map[ports.SecretRef]string{keyRef: key}
}

// authorizations records the authorization metadata of each call.
type authorizations struct {
	mu   sync.Mutex
	seen [][]string
}

func (a *authorizations) interceptor() grpc.ServerOption {
	return grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		a.mu.Lock()
		a.seen = append(a.seen, md.Get("authorization"))
		a.mu.Unlock()
		return next(ctx, req)
	})
}

func (a *authorizations) last() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.seen) == 0 {
		return nil
	}
	return a.seen[len(a.seen)-1]
}

// keyedSetup is a gateway requiring gatewayKey on the default address, and
// a client reading the key from v.
func keyedSetup(t *testing.T, v *vault) (*toolkitgrpc.Client, *gateways, *authorizations, *embeddertest.Embedder) {
	t.Helper()
	up := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	auth := &authorizations{}
	g := &gateways{lis: map[string]*bufconn.Listener{}}
	lis := bufconn.Listen(1 << 20)
	srv := server.New(gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Embedder: up}, Version: "v-test"}),
		gateway.SingleKey(gatewayKey), auth.interceptor())
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	g.lis["127.0.0.1:8765"] = lis
	c := toolkitgrpc.New(toolkitgrpc.Options{Dialer: g.Dial, Secrets: v})
	t.Cleanup(func() { _ = c.Close() })
	return c, g, auth, up
}

// saved is the default toolkit with a key saved for its address.
var saved = ports.ToolkitSettings{APIKey: keyRef, APIKeyFor: ports.DefaultToolkitURL}

func codeOf(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return ""
}

func TestTheKeyIsSentAsABearer(t *testing.T) {
	v := &vault{}
	v.set(gatewayKey)
	c, _, auth, up := keyedSetup(t, v)
	if _, err := c.Embedder(saved, ports.ToolkitEmbeddingModel, 4).Embed(context.Background(), ports.EmbedQuery, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if got := auth.last(); !slices.Equal(got, []string{"Bearer " + gatewayKey}) {
		t.Errorf("authorization %v", got)
	}
	if d, err := c.ProbeEmbeddings(context.Background(), saved, ""); err != nil || d != 4 {
		t.Errorf("probe: %d, %v", d, err)
	}
	if err := c.CheckKey(context.Background(), saved); err != nil {
		t.Errorf("check key: %v", err)
	}
	if len(up.Calls()) != 2 {
		t.Errorf("upstream calls %d", len(up.Calls()))
	}
}

func TestARefusedKeyIsUnauthorized(t *testing.T) {
	v := &vault{}
	v.set("wrong")
	c, _, _, up := keyedSetup(t, v)
	_, err := c.Embedder(saved, ports.ToolkitEmbeddingModel, 4).Embed(context.Background(), ports.EmbedQuery, []string{"x"})
	if codeOf(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("wrong key: %v", err)
	}
	if err := c.CheckKey(context.Background(), saved); codeOf(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("check wrong key: %v", err)
	}
	// No key saved: nothing sent, and the gateway refuses.
	if err := c.CheckKey(context.Background(), ports.ToolkitSettings{}); codeOf(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("check without key: %v", err)
	}
	if len(up.Calls()) != 0 {
		t.Error("a refused call reached the upstream")
	}
}

func TestAKeySavedForAnotherHostIsNotSent(t *testing.T) {
	v := &vault{}
	v.set(gatewayKey)
	c, _, auth, _ := keyedSetup(t, v)
	other := ports.ToolkitSettings{APIKey: keyRef, APIKeyFor: "https://elsewhere.example.com"}
	if err := c.CheckKey(context.Background(), other); codeOf(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("check: %v", err)
	}
	if got := auth.last(); len(got) != 0 || v.reads != 0 {
		t.Errorf("authorization %v, keychain read %d times", got, v.reads)
	}
}

// TestAReferenceOfAnotherHostIsNotRead: a binding to the toolkit's address
// whose reference is not that host's (a stale snapshot, a hand edit) reads
// nothing from the keychain and sends nothing.
func TestAReferenceOfAnotherHostIsNotRead(t *testing.T) {
	v := &vault{value: map[ports.SecretRef]string{ports.ToolkitKeyRef("https://elsewhere.example.com"): gatewayKey}}
	c, _, auth, _ := keyedSetup(t, v)
	for _, ref := range []ports.SecretRef{ports.ToolkitKeyRef("https://elsewhere.example.com"), ports.ToolkitKeyRefPrefix, "provider/openai"} {
		mismatched := ports.ToolkitSettings{APIKey: ref, APIKeyFor: ports.DefaultToolkitURL}
		if err := c.CheckKey(context.Background(), mismatched); codeOf(err) != errcode.SettingsProviderUnauthorized {
			t.Errorf("%s: check: %v", ref, err)
		}
	}
	if got := auth.last(); len(got) != 0 || v.reads != 0 {
		t.Errorf("authorization %v, keychain read %d times", got, v.reads)
	}
}

func TestAKeyOverPlainHTTPOffLoopbackIsNeverDialled(t *testing.T) {
	v := &vault{}
	v.set(gatewayKey)
	c, g, _, _ := keyedSetup(t, v)
	lan := ports.ToolkitSettings{URL: "http://192.168.1.10:8765", Trusted: true, APIKey: ports.ToolkitKeyRef("http://192.168.1.10:8765"), APIKeyFor: "http://192.168.1.10:8765"}
	if err := c.CheckKey(context.Background(), lan); codeOf(err) != errcode.SettingsInsecureTransport {
		t.Errorf("check: %v", err)
	}
	_, err := c.Embedder(lan, ports.ToolkitEmbeddingModel, 4).Embed(context.Background(), ports.EmbedQuery, []string{"x"})
	if cd, ok := errcode.As(err); !ok || cd.Code != errcode.SettingsInsecureTransport || cd.Params["id"] != ports.KleiaToolkit {
		t.Errorf("embed: %v", err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.dial) != 0 || v.reads != 0 {
		t.Errorf("dialled %v, keychain read %d times", g.dial, v.reads)
	}
}

func TestKeychainFailures(t *testing.T) {
	missing := &vault{}
	c, _, _, _ := keyedSetup(t, missing)
	if err := c.CheckKey(context.Background(), saved); codeOf(err) != errcode.SettingsProviderKeyMissing {
		t.Errorf("missing: %v", err)
	}
	empty := &vault{}
	empty.set("")
	c, _, _, _ = keyedSetup(t, empty)
	if err := c.CheckKey(context.Background(), saved); codeOf(err) != errcode.SettingsProviderKeyMissing {
		t.Errorf("empty: %v", err)
	}
	broken := &vault{fail: errors.New("locked")}
	c, _, _, _ = keyedSetup(t, broken)
	if _, err := c.ProbeEmbeddings(context.Background(), saved, ""); codeOf(err) != errcode.SettingsKeychainUnavailable {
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
	v := &vault{}
	v.set("first")
	c, g, auth, _ := keyedSetup(t, v)
	_ = c.CheckKey(context.Background(), saved)
	_ = c.CheckKey(context.Background(), saved)
	v.set(gatewayKey)
	if err := c.CheckKey(context.Background(), saved); err != nil {
		t.Fatal(err)
	}
	// Health and Info need no key: they reuse the keyed connection, and
	// never read the keychain.
	reads := v.reads
	if !c.Health(context.Background(), saved) {
		t.Error("health")
	}
	if _, err := c.Info(context.Background(), saved); err != nil {
		t.Error(err)
	}
	if v.reads != reads {
		t.Errorf("health and info read the keychain")
	}
	g.mu.Lock()
	dialled := len(g.dial)
	g.mu.Unlock()
	if dialled != 2 {
		t.Errorf("dialled %d times, want one per key", dialled)
	}
	if got := auth.last(); len(got) != 0 {
		t.Errorf("Info carried %v", got)
	}
}
