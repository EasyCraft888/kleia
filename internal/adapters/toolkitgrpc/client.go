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
	"sync/atomic"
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
	// Dialer opens the connection to address (host:port); nil is the network.
	// The tests reach an in-memory gateway through it.
	Dialer func(ctx context.Context, address string) (net.Conn, error)
	// Secrets is the keychain the toolkit's key is read from, at each keyed
	// call (E45-2); nil reads none: a saved key is
	// settings.keychain_unavailable.
	Secrets ports.Secrets
	// Installation is this installation's id (<data>/installation-id),
	// sent on the Index calls only: the gateway keeps one index per
	// computer.
	Installation string
	// Jobs bound the long operations' job flow (documents).
	Jobs JobOptions
}

// Client holds the connections to the toolkit gateway: one for the toolkit
// settings it was last used with (current), plus the ones calls are still
// using after the settings changed; those close when their last call ends,
// never under it. It never holds the key itself, only its SHA-256. It is
// safe for concurrent use.
type Client struct {
	options Options

	mu          sync.Mutex
	current     connectionKey
	connections map[connectionKey]*pooled
}

// pooled is a connection, the number of calls using it, and its
// gateway's API revision verdict (E45-6): see revisionState.
type pooled struct {
	conn     *grpc.ClientConn
	inFlight int
	revision atomic.Uint64
}

// connectionKey is what a connection is bound to: the base URL and the SHA-256
// of the key sent on it (noKey when none).
type connectionKey struct {
	baseURL string
	key     [sha256.Size]byte
}

// noKey is the fingerprint of a connection that carries no key.
var noKey = sha256.Sum256(nil)

// New returns a client; it connects on first use.
func New(options Options) *Client {
	return &Client{options: options, connections: map[connectionKey]*pooled{}}
}

// Close closes every connection, in use or not: calls still running fail
// as the capability's unavailable sentinel.
func (client *Client) Close() error {
	client.mu.Lock()
	defer client.mu.Unlock()
	var errs []error
	for key, entry := range client.connections {
		errs = append(errs, entry.conn.Close())
		delete(client.connections, key)
	}
	return errors.Join(errs...)
}

// connection returns the connection for key, built as needed, and the
// release the caller must call once its call is over. A new address or key
// becomes the current one: the previous connections close as soon as no
// call uses them. anyKey takes a connection to the same address whatever
// its key, for the calls that carry none (health, Info), so that they do
// not retire a keyed one.
func (client *Client) connection(key connectionKey, anyKey bool) (*grpc.ClientConn, func(), error) {
	client.mu.Lock()
	defer client.mu.Unlock()
	if anyKey {
		if found, ok := client.sameAddress(key.baseURL); ok {
			key = found
		}
	}
	entry, ok := client.connections[key]
	if !ok {
		entry = &pooled{}
		conn, err := client.dial(key.baseURL, entry)
		if err != nil {
			return nil, nil, err
		}
		entry.conn = conn
		client.connections[key] = entry
	}
	entry.inFlight++
	if client.current != key {
		client.current = key
		client.retireIdle()
	}
	return entry.conn, func() { client.release(key, entry) }, nil
}

// sameAddress is a connection to baseURL, the current one first.
func (client *Client) sameAddress(baseURL string) (connectionKey, bool) {
	if _, ok := client.connections[client.current]; ok && client.current.baseURL == baseURL {
		return client.current, true
	}
	for key := range client.connections {
		if key.baseURL == baseURL {
			return key, true
		}
	}
	return connectionKey{}, false
}

// release ends a call on entry, bound to key: a connection that is no longer
// the current one closes with its last call. Called with client.mu unlocked.
func (client *Client) release(key connectionKey, entry *pooled) {
	client.mu.Lock()
	defer client.mu.Unlock()
	entry.inFlight--
	if entry.inFlight == 0 && key != client.current && client.connections[key] == entry {
		_ = entry.conn.Close()
		delete(client.connections, key)
	}
}

// retireIdle closes the connections other than the current one that no
// call uses. Called with client.mu held.
func (client *Client) retireIdle() {
	for key, entry := range client.connections {
		if key != client.current && entry.inFlight == 0 {
			_ = entry.conn.Close()
			delete(client.connections, key)
		}
	}
}

// dial builds the connection to baseURL, for entry; it connects on first
// call. Its interceptors check the gateway's API revision before every
// capability call on it (ensureRevision).
func (client *Client) dial(baseURL string, entry *pooled) (*grpc.ClientConn, error) {
	target, transport, err := dialTarget(baseURL)
	if err != nil {
		return nil, err
	}
	options := []grpc.DialOption{
		grpc.WithTransportCredentials(transport),
		grpc.WithChainUnaryInterceptor(entry.unaryRevision), grpc.WithChainStreamInterceptor(entry.streamRevision),
	}
	options = append(options, grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(wire.MaxMessageSize))) // the gateway sends up to 64 MiB
	if client.options.Dialer != nil {
		options = append(options, grpc.WithContextDialer(client.options.Dialer))
	}
	conn, err := grpc.NewClient("passthrough:///"+target, options...)
	if err != nil {
		return nil, fmt.Errorf("toolkit: connect: %w", err)
	}
	return conn, nil
}

// call is the connection to t's gateway, the context of a call on it,
// carrying the toolkit's key (keyed), and the release the caller defers:
// the one place a call of the job flow is prepared. Its error is the
// resolver's coded one, or the dial's.
func (client *Client) call(ctx context.Context, toolkit ports.ToolkitSettings) (context.Context, *grpc.ClientConn, func(), error) {
	return client.keyed(ctx, toolkit)
}

// dialTarget is the host:port of a base URL and its transport: TLS with
// the system's roots for https, none for http. The path is ignored.
func dialTarget(baseURL string) (string, credentials.TransportCredentials, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Hostname() == "" {
		return "", nil, fmt.Errorf("toolkit: address %q: %w", baseURL, errInvalidAddress)
	}
	port := parsed.Port()
	switch parsed.Scheme {
	case "https":
		if port == "" {
			port = "443"
		}
		return net.JoinHostPort(parsed.Hostname(), port), credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12}), nil
	case "http":
		if port == "" {
			port = "80"
		}
		return net.JoinHostPort(parsed.Hostname(), port), insecure.NewCredentials(), nil
	}
	return "", nil, fmt.Errorf("toolkit: address %q: %w", baseURL, errInvalidAddress)
}

var errInvalidAddress = errors.New("not an http or https address")

// unkeyed is the connection to t's gateway for a call that needs no key,
// and its release.
func (client *Client) unkeyed(toolkit ports.ToolkitSettings) (*grpc.ClientConn, func(), error) {
	return client.connection(connectionKey{baseURL: toolkit.BaseURL(), key: noKey}, true)
}

// keyed resolves the toolkit's key for a keyed call (ADR 0084), read at
// each call: the connection to use, its release, and ctx carrying
// "authorization: Bearer <key>". With no key saved, or one saved for another
// host or under another host's reference (ToolkitSettings.KeyFits), nothing
// is read from the keychain and nothing is sent. A key that would travel over plain http off loopback is
// settings.insecure_transport, with nothing dialled; a key missing from
// the keychain settings.provider_key_missing, a keychain that fails
// settings.keychain_unavailable. Every keyed RPC goes through it.
func (client *Client) keyed(ctx context.Context, toolkit ports.ToolkitSettings) (context.Context, *grpc.ClientConn, func(), error) {
	if !toolkit.KeyFits() {
		conn, release, err := client.connection(connectionKey{baseURL: toolkit.BaseURL(), key: noKey}, false)
		return ctx, conn, release, err
	}
	if !toolkit.KeyTransportAllowed() {
		return ctx, nil, nil, fmt.Errorf("toolkit: %w", errcode.New(errcode.SettingsInsecureTransport, "id", ports.KleiaToolkit))
	}
	if client.options.Secrets == nil {
		return ctx, nil, nil, fmt.Errorf("toolkit: no keychain: %w", errcode.New(errcode.SettingsKeychainUnavailable))
	}
	key, err := client.options.Secrets.Get(ctx, toolkit.APIKey)
	switch {
	case errors.Is(err, ports.ErrSecretNotFound) || (err == nil && key == ""):
		return ctx, nil, nil, fmt.Errorf("toolkit: %w", errcode.New(errcode.SettingsProviderKeyMissing, "id", ports.KleiaToolkit))
	case err != nil:
		return ctx, nil, nil, fmt.Errorf("toolkit: %w", errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
	}
	conn, release, err := client.connection(connectionKey{baseURL: toolkit.BaseURL(), key: sha256.Sum256([]byte(key))}, false)
	if err != nil {
		return ctx, nil, nil, err
	}
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+key), conn, release, nil
}

// Health tells whether the gateway at toolkit answers grpc.health.v1 SERVING,
// within a few seconds.
func (client *Client) Health(ctx context.Context, toolkit ports.ToolkitSettings) bool {
	conn, release, err := client.unkeyed(toolkit)
	if err != nil {
		return false
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	response, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	return err == nil && response.GetStatus() == healthpb.HealthCheckResponse_SERVING
}

// Info describes the gateway (Toolkit.Info).
type Info struct {
	Version      string
	APIRevision  uint32
	Capabilities []ports.Capability
}

// Info asks the gateway at toolkit what it is and serves. It needs no key.
func (client *Client) Info(ctx context.Context, toolkit ports.ToolkitSettings) (Info, error) {
	conn, release, err := client.unkeyed(toolkit)
	if err != nil {
		return Info{}, fmt.Errorf("toolkit: info: %w", wire.FromStatus(ctx, "", err))
	}
	defer release()
	info, err := infoOf(ctx, conn)
	if err != nil {
		return Info{}, fmt.Errorf("toolkit: info: %w", wire.FromStatus(ctx, "", err))
	}
	return info, nil
}

// infoOf asks conn's gateway Toolkit.Info, with no metadata (a keyed
// caller's key is never sent with it); err is the call's, undecoded.
func infoOf(ctx context.Context, conn *grpc.ClientConn) (Info, error) {
	response, err := toolkitpb.NewToolkitClient(conn).Info(metadata.NewOutgoingContext(ctx, metadata.MD{}), &toolkitpb.InfoRequest{})
	if err != nil {
		return Info{}, err //nolint:wrapcheck // decoded by the callers (wire.FromStatus)
	}
	return Info{
		Version: response.GetServerVersion(), APIRevision: response.GetApiRevision(),
		Capabilities: wire.CapabilitiesFromProto(response.GetCapabilities()),
	}, nil
}

// CheckKey tells whether the gateway at toolkit accepts the saved key
// (Toolkit.CheckKey): nil when it does, or needs none;
// settings.provider_unauthorized {id: kleia_toolkit} when it refuses it,
// missing or wrong; the resolver's codes (keyed) before any call.
func (client *Client) CheckKey(ctx context.Context, toolkit ports.ToolkitSettings) error {
	ctx, conn, release, err := client.keyed(ctx, toolkit)
	if err != nil {
		return fmt.Errorf("toolkit: check key: %w", err)
	}
	defer release()
	if _, err := toolkitpb.NewToolkitClient(conn).CheckKey(ctx, &toolkitpb.CheckKeyRequest{}); err != nil {
		return fmt.Errorf("toolkit: check key: %w", wire.FromStatus(ctx, "", err))
	}
	return nil
}

// ProbeEmbeddings is the "Test" of the toolkit embedder: the size of the
// vectors of the gateway's model (Embeddings.Model), which embeds a fixed
// probe text, never the user's. model is the model the choice names: one
// the gateway does not serve is settings.provider_unsupported. A failure
// writes one line to the application log.
func (client *Client) ProbeEmbeddings(ctx context.Context, toolkit ports.ToolkitSettings, model string) (int, error) {
	dimensions, err := client.probeEmbeddings(ctx, toolkit, model)
	if err != nil {
		embedder.LogFailure(ports.KleiaToolkit, err)
	}
	return dimensions, err
}

func (client *Client) probeEmbeddings(ctx context.Context, toolkit ports.ToolkitSettings, model string) (int, error) {
	ctx, conn, release, err := client.keyed(ctx, toolkit)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	defer release()
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, probeTimeout)
		defer cancel()
	}
	response, err := toolkitpb.NewEmbeddingsClient(conn).Model(ctx, &toolkitpb.ModelRequest{})
	if err != nil {
		return 0, fmt.Errorf("toolkit: model: %w", wire.FromStatus(ctx, ports.CapabilityEmbedding, err))
	}
	if model != "" && response.GetId() != model {
		return 0, fmt.Errorf("toolkit: the gateway serves another model: %w", errcode.New(errcode.SettingsProviderUnsupported,
			"id", ports.KleiaToolkit, "capability", string(ports.CapabilityEmbedding)))
	}
	if response.GetDimensions() <= 0 {
		return 0, fmt.Errorf("toolkit: %w", errcode.Wrap(errcode.KnowledgeEmbedderNoVector, ports.ErrEmbeddingMismatch))
	}
	return int(response.GetDimensions()), nil
}

// Embedder is the toolkit's embedder for the choice of model and
// dimensions: its vectors are checked to have dimensions values (none
// when 0). Its Model is "kleia_toolkit/<model>", so the index's label
// names the model that made its vectors. It matches
// embedder.ToolkitFactory.
func (client *Client) Embedder(toolkit ports.ToolkitSettings, model string, dimensions int) ports.Embedder {
	return &toolkitEmbedder{client: client, toolkit: toolkit, model: model, dimensions: dimensions}
}

type toolkitEmbedder struct {
	client     *Client
	toolkit    ports.ToolkitSettings
	model      string
	dimensions int
}

func (remote *toolkitEmbedder) Model() ports.EmbeddingModel {
	return ports.EmbeddingModel{ID: ports.KleiaToolkit + "/" + remote.model, Dimensions: remote.dimensions}
}

// Embed sends texts to the gateway in batches under its message limit. A
// failure writes one line to the application log: the code, never a text.
func (remote *toolkitEmbedder) Embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	vectors, err := remote.embed(ctx, purpose, texts)
	if err != nil {
		embedder.LogFailure(ports.KleiaToolkit, err)
	}
	return vectors, err
}

func (remote *toolkitEmbedder) embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	ctx, conn, release, err := remote.client.keyed(ctx, remote.toolkit)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	defer release()
	client := toolkitpb.NewEmbeddingsClient(conn)
	out := make([][]float32, 0, len(texts))
	for _, batch := range batches(texts) {
		response, err := client.Embed(ctx, &toolkitpb.EmbedRequest{Model: remote.model, Purpose: wire.PurposeToProto(purpose), Texts: batch})
		if err != nil {
			return nil, fmt.Errorf("toolkit: embed: %w", wire.FromStatus(ctx, ports.CapabilityEmbedding, err))
		}
		vectors := wire.VectorsFromProto(response.GetVectors())
		if err := remote.check(vectors, len(batch)); err != nil {
			return nil, err
		}
		out = append(out, vectors...)
	}
	return out, nil
}

// check wants one vector per text, each of remote.dimensions values (any non-zero
// size when remote.dimensions is 0).
func (remote *toolkitEmbedder) check(vectors [][]float32, texts int) error {
	if len(vectors) != texts {
		return fmt.Errorf("toolkit: %d vectors for %d texts: %w", len(vectors), texts, ports.ErrEmbeddingMismatch)
	}
	for i, vector := range vectors {
		if len(vector) == 0 || (remote.dimensions > 0 && len(vector) != remote.dimensions) {
			return fmt.Errorf("toolkit: vector %d of %d values, want %d: %w", i, len(vector), remote.dimensions, ports.ErrEmbeddingMismatch)
		}
	}
	return nil
}

// batches splits texts into requests of at most embedder.DefaultBatch
// texts and maxBatchBytes bytes; a single larger text goes alone.
func batches(texts []string) [][]string {
	var out [][]string
	start, size := 0, 0
	for i, text := range texts {
		if i > start && (i-start == embedder.DefaultBatch || size+len(text) > maxBatchBytes) {
			out = append(out, texts[start:i])
			start, size = i, 0
		}
		size += len(text)
	}
	return append(out, texts[start:])
}
