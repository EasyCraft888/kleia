// Package toolkitgrpc is the desktop's client of the Kleia toolkit gateway
// (ADR 0084): choosing kleia_toolkit for a capability always goes through
// it, over gRPC, loopback included. The server side lives in
// toolkitgrpc/server, what both share in toolkitgrpc/wire.
package toolkitgrpc

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// healthTimeout bounds a health check: a gateway that does not answer is
// told so quickly.
const healthTimeout = 3 * time.Second

// probeTimeout bounds Embeddings.Model when the caller set no deadline: the
// gateway may load its model on the first call.
var probeTimeout = 30 * time.Second

// maxBatchBytes bounds the texts of one Embed request, under the gateway's
// 4 MiB receive limit with room for the message's framing.
const maxBatchBytes = 3 << 20

// Options configure a Client.
type Options struct {
	// Dialer opens the connection to addr (host:port); nil is the network.
	// The tests reach an in-memory gateway through it.
	Dialer func(ctx context.Context, addr string) (net.Conn, error)
	// Secrets is the keychain the toolkit's key is read from, at each keyed
	// call (E45-2); nil reads none: a saved key is
	// settings.keychain_unavailable.
	Secrets ports.Secrets
}

// Client holds one connection to the toolkit gateway, for the toolkit
// settings it was last used with: a new address or key rebuilds it. It
// never holds the key itself, only its SHA-256. It is safe for concurrent
// use.
type Client struct {
	opts Options

	mu   sync.Mutex
	key  connKey
	conn *grpc.ClientConn
}

// connKey is what a connection is bound to: the base URL and the SHA-256
// of the key sent on it (noKey when none).
type connKey struct {
	baseURL string
	key     [sha256.Size]byte
}

// noKey is the fingerprint of a connection that carries no key.
var noKey = sha256.Sum256(nil)

// New returns a client; it connects on first use.
func New(o Options) *Client { return &Client{opts: o} }

// Close closes the connection, if any.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err //nolint:wrapcheck // the caller only logs it
}

// connection returns the connection for k, built or rebuilt as needed: a
// new address or key closes the previous one. anyKey takes the current
// connection to the same address whatever its key, for the calls that
// carry none (health, Info), so that they do not close a keyed one.
func (c *Client) connection(k connKey, anyKey bool) (*grpc.ClientConn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil && (c.key == k || (anyKey && c.key.baseURL == k.baseURL)) {
		return c.conn, nil
	}
	target, creds, err := dialTarget(k.baseURL)
	if err != nil {
		return nil, err
	}
	opts := []grpc.DialOption{grpc.WithTransportCredentials(creds)}
	if c.opts.Dialer != nil {
		opts = append(opts, grpc.WithContextDialer(c.opts.Dialer))
	}
	conn, err := grpc.NewClient("passthrough:///"+target, opts...)
	if err != nil {
		return nil, fmt.Errorf("toolkit: connect: %w", err)
	}
	if c.conn != nil {
		_ = c.conn.Close()
	}
	c.key, c.conn = k, conn
	return conn, nil
}

// dialTarget is the host:port of a base URL and its transport: TLS with
// the system's roots for https, none for http. The path is ignored.
func dialTarget(baseURL string) (string, credentials.TransportCredentials, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" {
		return "", nil, fmt.Errorf("toolkit: address %q: %w", baseURL, errInvalidAddress)
	}
	port := u.Port()
	switch u.Scheme {
	case "https":
		if port == "" {
			port = "443"
		}
		return net.JoinHostPort(u.Hostname(), port), credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12}), nil
	case "http":
		if port == "" {
			port = "80"
		}
		return net.JoinHostPort(u.Hostname(), port), insecure.NewCredentials(), nil
	}
	return "", nil, fmt.Errorf("toolkit: address %q: %w", baseURL, errInvalidAddress)
}

var errInvalidAddress = errors.New("not an http or https address")

// unkeyed is the connection to t's gateway for a call that needs no key.
func (c *Client) unkeyed(t ports.ToolkitSettings) (*grpc.ClientConn, error) {
	return c.connection(connKey{baseURL: t.BaseURL(), key: noKey}, true)
}

// keyed resolves the toolkit's key for a keyed call (ADR 0084), read at
// each call: the connection to use and ctx carrying "authorization: Bearer
// <key>". With no key saved, or one saved for another host, nothing is
// sent. A key that would travel over plain http off loopback is
// settings.insecure_transport, with nothing dialled; a key missing from
// the keychain settings.provider_key_missing, a keychain that fails
// settings.keychain_unavailable. Every keyed RPC goes through it.
func (c *Client) keyed(ctx context.Context, t ports.ToolkitSettings) (context.Context, *grpc.ClientConn, error) {
	if !t.KeyFits() {
		conn, err := c.connection(connKey{baseURL: t.BaseURL(), key: noKey}, false)
		return ctx, conn, err
	}
	if !t.KeyTransportAllowed() {
		return ctx, nil, fmt.Errorf("toolkit: %w", errcode.New(errcode.SettingsInsecureTransport, "id", ports.KleiaToolkit))
	}
	if c.opts.Secrets == nil {
		return ctx, nil, fmt.Errorf("toolkit: no keychain: %w", errcode.New(errcode.SettingsKeychainUnavailable))
	}
	key, err := c.opts.Secrets.Get(ctx, t.APIKey)
	switch {
	case errors.Is(err, ports.ErrSecretNotFound) || (err == nil && key == ""):
		return ctx, nil, fmt.Errorf("toolkit: %w", errcode.New(errcode.SettingsProviderKeyMissing, "id", ports.KleiaToolkit))
	case err != nil:
		return ctx, nil, fmt.Errorf("toolkit: %w", errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
	}
	conn, err := c.connection(connKey{baseURL: t.BaseURL(), key: sha256.Sum256([]byte(key))}, false)
	if err != nil {
		return ctx, nil, err
	}
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+key), conn, nil
}

// Health tells whether the gateway at t answers grpc.health.v1 SERVING,
// within a few seconds.
func (c *Client) Health(ctx context.Context, t ports.ToolkitSettings) bool {
	conn, err := c.unkeyed(t)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	resp, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	return err == nil && resp.GetStatus() == healthpb.HealthCheckResponse_SERVING
}

// Info describes the gateway (Toolkit.Info).
type Info struct {
	Version      string
	APIRevision  uint32
	Capabilities []ports.Capability
}

// Info asks the gateway at t what it is and serves. It needs no key.
func (c *Client) Info(ctx context.Context, t ports.ToolkitSettings) (Info, error) {
	conn, err := c.unkeyed(t)
	if err != nil {
		return Info{}, fmt.Errorf("toolkit: info: %w", wire.FromStatus("", err))
	}
	resp, err := toolkitpb.NewToolkitClient(conn).Info(ctx, &toolkitpb.InfoRequest{})
	if err != nil {
		return Info{}, fmt.Errorf("toolkit: info: %w", wire.FromStatus("", err))
	}
	return Info{
		Version: resp.GetServerVersion(), APIRevision: resp.GetApiRevision(),
		Capabilities: wire.CapabilitiesFromProto(resp.GetCapabilities()),
	}, nil
}

// CheckKey tells whether the gateway at t accepts the saved key
// (Toolkit.CheckKey): nil when it does, or needs none;
// settings.provider_unauthorized {id: kleia_toolkit} when it refuses it,
// missing or wrong; the resolver's codes (keyed) before any call.
func (c *Client) CheckKey(ctx context.Context, t ports.ToolkitSettings) error {
	ctx, conn, err := c.keyed(ctx, t)
	if err != nil {
		return fmt.Errorf("toolkit: check key: %w", err)
	}
	if _, err := toolkitpb.NewToolkitClient(conn).CheckKey(ctx, &toolkitpb.CheckKeyRequest{}); err != nil {
		return fmt.Errorf("toolkit: check key: %w", wire.FromStatus("", err))
	}
	return nil
}

// ProbeEmbeddings is the "Test" of the toolkit embedder: the size of the
// vectors of the gateway's model (Embeddings.Model), which embeds a fixed
// probe text, never the user's. model is the model the choice names: one
// the gateway does not serve is settings.provider_unsupported. A failure
// writes one line to the application log.
func (c *Client) ProbeEmbeddings(ctx context.Context, t ports.ToolkitSettings, model string) (int, error) {
	dims, err := c.probeEmbeddings(ctx, t, model)
	if err != nil {
		embedder.LogFailure(ports.KleiaToolkit, err)
	}
	return dims, err
}

func (c *Client) probeEmbeddings(ctx context.Context, t ports.ToolkitSettings, model string) (int, error) {
	ctx, conn, err := c.keyed(ctx, t)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, probeTimeout)
		defer cancel()
	}
	resp, err := toolkitpb.NewEmbeddingsClient(conn).Model(ctx, &toolkitpb.ModelRequest{})
	if err != nil {
		return 0, fmt.Errorf("toolkit: model: %w", wire.FromStatus(ports.CapabilityEmbedding, err))
	}
	if model != "" && resp.GetId() != model {
		return 0, fmt.Errorf("toolkit: the gateway serves another model: %w", errcode.New(errcode.SettingsProviderUnsupported,
			"id", ports.KleiaToolkit, "capability", string(ports.CapabilityEmbedding)))
	}
	if resp.GetDimensions() <= 0 {
		return 0, fmt.Errorf("toolkit: %w", errcode.Wrap(errcode.KnowledgeEmbedderNoVector, ports.ErrEmbeddingMismatch))
	}
	return int(resp.GetDimensions()), nil
}

// Embedder is the toolkit's embedder for the choice of model and
// dimensions: its vectors are checked to have dimensions values (none
// when 0). Its Model is "kleia_toolkit/<model>", so the index's label
// names the model that made its vectors. It matches
// embedder.ToolkitFactory.
func (c *Client) Embedder(t ports.ToolkitSettings, model string, dimensions int) ports.Embedder {
	return &toolkitEmbedder{c: c, t: t, model: model, dims: dimensions}
}

type toolkitEmbedder struct {
	c     *Client
	t     ports.ToolkitSettings
	model string
	dims  int
}

func (e *toolkitEmbedder) Model() ports.EmbeddingModel {
	return ports.EmbeddingModel{ID: ports.KleiaToolkit + "/" + e.model, Dimensions: e.dims}
}

// Embed sends texts to the gateway in batches under its message limit. A
// failure writes one line to the application log: the code, never a text.
func (e *toolkitEmbedder) Embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	vectors, err := e.embed(ctx, purpose, texts)
	if err != nil {
		embedder.LogFailure(ports.KleiaToolkit, err)
	}
	return vectors, err
}

func (e *toolkitEmbedder) embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	ctx, conn, err := e.c.keyed(ctx, e.t)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	client := toolkitpb.NewEmbeddingsClient(conn)
	out := make([][]float32, 0, len(texts))
	for _, batch := range batches(texts) {
		resp, err := client.Embed(ctx, &toolkitpb.EmbedRequest{Model: e.model, Purpose: wire.PurposeToProto(purpose), Texts: batch})
		if err != nil {
			return nil, fmt.Errorf("toolkit: embed: %w", wire.FromStatus(ports.CapabilityEmbedding, err))
		}
		vectors := wire.VectorsFromProto(resp.GetVectors())
		if err := e.check(vectors, len(batch)); err != nil {
			return nil, err
		}
		out = append(out, vectors...)
	}
	return out, nil
}

// check wants one vector per text, each of e.dims values (any non-zero
// size when e.dims is 0).
func (e *toolkitEmbedder) check(vectors [][]float32, texts int) error {
	if len(vectors) != texts {
		return fmt.Errorf("toolkit: %d vectors for %d texts: %w", len(vectors), texts, ports.ErrEmbeddingMismatch)
	}
	for i, v := range vectors {
		if len(v) == 0 || (e.dims > 0 && len(v) != e.dims) {
			return fmt.Errorf("toolkit: vector %d of %d values, want %d: %w", i, len(v), e.dims, ports.ErrEmbeddingMismatch)
		}
	}
	return nil
}

// batches splits texts into requests of at most embedder.DefaultBatch
// texts and maxBatchBytes bytes; a single larger text goes alone.
func batches(texts []string) [][]string {
	var out [][]string
	start, size := 0, 0
	for i, t := range texts {
		if i > start && (i-start == embedder.DefaultBatch || size+len(t) > maxBatchBytes) {
			out = append(out, texts[start:i])
			start, size = i, 0
		}
		size += len(t)
	}
	return append(out, texts[start:])
}
