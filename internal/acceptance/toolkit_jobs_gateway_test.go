package acceptance_test

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/pandoc"
	"github.com/easycraft/kleia/internal/adapters/redis"
	toolkitwire "github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/adapters/uploaddir"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// The documents of the fake gateway (E45-3): its jobs in an in-memory
// Redis (miniredis) and its uploads in a temporary folder, both kept
// across a restart of the gateway, and its upstreams the scenarios' fake
// docling-serve and pandoc-server. No network: the upstreams are httptest
// servers on loopback.

// intruderKey is the key of the scenarios' second identity, "intruder".
const intruderKey = "intruder-key"

// jobIdentities are the identities of a gateway with jobs: no key is the
// default identity, intruderKey another one.
type jobIdentities struct{}

func (jobIdentities) Resolve(_ context.Context, key string) (gateway.Identity, error) {
	switch key {
	case "":
		return gateway.DefaultIdentity, nil
	case intruderKey:
		return "intruder", nil
	}
	return "", gateway.ErrUnauthenticated
}

// gatewayJobs are a fake gateway's document upstreams and job stores.
type gatewayJobs struct {
	redis *miniredis.Miniredis
	dir   string
	// docling and pandoc are the upstreams' URLs; "" is none.
	docling, pandoc string
	// doclingTimeout is docling-serve's own timeout; 0 is the default.
	doclingTimeout time.Duration
	// transcriber is the speaches upstream (E45-4); nil is none.
	transcriber ports.Transcriber
	limits      gateway.Limits
	// lose names, by method, the call whose answer is lost after the
	// gateway did the work ("kleia.toolkit.v1.Uploads/Append": 2).
	lose map[string]int

	client *goredis.Client
	cancel context.CancelFunc
	done   chan struct{}
}

func newGatewayJobs() (*gatewayJobs, error) {
	m, err := miniredis.Run()
	if err != nil {
		return nil, fmt.Errorf("miniredis: %w", err)
	}
	dir, err := os.MkdirTemp("", "kleia-uploads-")
	if err != nil {
		m.Close()
		return nil, fmt.Errorf("upload folder: %w", err)
	}
	return &gatewayJobs{redis: m, dir: dir, lose: map[string]int{}}, nil
}

// startJobsGateway starts a gateway with jobs at addr (host:port),
// requiring key ("" for none: then intruderKey is another identity).
func startJobsGateway(addr string, jobs *gatewayJobs, key string) (*fakeGateway, error) {
	g := &fakeGateway{url: "http://" + addr, addr: addr, jobs: jobs, key: key}
	return g, g.serve()
}

// gatewayAddress is the host:port a toolkit's base URL dials, the port
// of its scheme when it names none.
func gatewayAddress(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("toolkit address: %w", err)
	}
	if u.Port() != "" {
		return u.Host, nil
	}
	port := "80"
	if u.Scheme == "https" {
		port = "443"
	}
	return net.JoinHostPort(u.Hostname(), port), nil
}

// restart stops the gateway and starts it again over the same stores: the
// jobs it was running are lost.
func (g *fakeGateway) restart() error {
	g.stop()
	return g.serve()
}

// wire fills deps with the stores and the documents' upstreams.
func (j *gatewayJobs) wire(deps *gateway.Dependencies) error {
	j.client = goredis.NewClient(&goredis.Options{Addr: j.redis.Addr()})
	files, err := uploaddir.Open(j.dir)
	if err != nil {
		return err
	}
	deps.JobStore, deps.JobEvents, deps.Uploads = redis.NewJobs(j.client), redis.NewEvents(j.client), redis.NewUploads(j.client)
	deps.UploadFiles, deps.Errors, deps.Limits = files, toolkitwire.Registry{}, j.limits
	if j.docling != "" {
		deps.Upstreams.Documents = docling.Extractor(j.docling, docling.Options{ID: ports.KleiaToolkit, Timeout: j.doclingTimeout})
	}
	deps.Upstreams.Transcriber = j.transcriber
	if j.pandoc != "" {
		books, err := pandoc.New(pandoc.Options{ID: ports.KleiaToolkit, URL: j.pandoc})
		if err != nil {
			return err
		}
		deps.Upstreams.Books = books
	}
	return nil
}

// run runs the gateway's jobs until stop.
func (j *gatewayJobs) run(core *gateway.Gateway) {
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel, j.done = cancel, make(chan struct{})
	go func() {
		defer close(j.done)
		_ = core.Run(ctx)
	}()
}

// stop stops the jobs and waits for their workers.
func (j *gatewayJobs) stop() {
	if j.cancel != nil {
		j.cancel()
		<-j.done
		j.cancel = nil
	}
	if j.client != nil {
		_ = j.client.Close()
		j.client = nil
	}
}

// close removes the stores.
func (j *gatewayJobs) close() {
	j.redis.Close()
	_ = os.RemoveAll(j.dir)
}

// uploads are the files of the upload folder.
func (j *gatewayJobs) uploads() ([]string, error) {
	entries, err := os.ReadDir(j.dir)
	if err != nil {
		return nil, fmt.Errorf("upload folder: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names, nil
}

// keys are Redis' keys matching pattern.
func (j *gatewayJobs) keys(pattern string) []string {
	var out []string
	for _, k := range j.redis.Keys() {
		if ok, _ := path.Match(pattern, k); ok {
			out = append(out, k)
		}
	}
	return out
}
