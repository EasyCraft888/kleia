package netguard

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

// publicAddress is a public address (TEST-NET-3) the tests route to a
// local server through their dial.
var publicAddress = netip.MustParseAddr("203.0.113.7")

// network is a test's name resolution and wire: names resolve as it says,
// a dial to publicAddress reaches the site, any other reaches the machine.
type network struct {
	names   map[string][]netip.Addr
	site    *httptest.Server
	machine *httptest.Server
	dialled atomic.Int32
	reached atomic.Bool
}

func newNetwork(t *testing.T, site http.HandlerFunc) *network {
	t.Helper()
	world := &network{names: map[string][]netip.Addr{}}
	world.site = httptest.NewServer(site)
	world.machine = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		world.reached.Store(true)
		_, _ = io.WriteString(writer, "internal")
	}))
	t.Cleanup(func() {
		world.site.Close()
		world.machine.Close()
	})
	return world
}

func (world *network) client() *http.Client {
	return NewClient(Config{
		Lookup: func(_ context.Context, host string) ([]netip.Addr, error) {
			if addresses, ok := world.names[host]; ok {
				return addresses, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		},
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			world.dialled.Add(1)
			target := world.machine.Listener.Addr().String()
			if host, _, err := net.SplitHostPort(address); err == nil && host == publicAddress.String() {
				target = world.site.Listener.Addr().String()
			}
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, target)
		},
	})
}

func get(client *http.Client, address string) (string, error) {
	response, err := client.Get(address) //nolint:noctx // a test request
	if err != nil {
		return "", err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	return string(body), err
}

func TestAPublicNameIsReachedAtItsCheckedAddress(t *testing.T) {
	world := newNetwork(t, func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(writer, "public")
	})
	world.names["site.example"] = []netip.Addr{publicAddress}
	body, err := get(world.client(), "http://site.example/data")
	if err != nil || body != "public" {
		t.Fatalf("body %q, %v", body, err)
	}
}

func TestANameResolvingToTheMachineIsRefusedBeforeAnyDial(t *testing.T) {
	world := newNetwork(t, func(http.ResponseWriter, *http.Request) { t.Error("the site was reached") })
	world.names["intranet.example"] = []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	// A resolution mixing a public and a local address is refused whole.
	world.names["mixed.example"] = []netip.Addr{publicAddress, netip.MustParseAddr("10.0.0.1")}
	for _, address := range []string{"http://intranet.example/admin", "http://mixed.example/", "http://127.0.0.1/", "http://[::1]/"} {
		if _, err := get(world.client(), address); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: %v, want blocked", address, err)
		}
	}
	if world.dialled.Load() != 0 || world.reached.Load() {
		t.Error("a refused address was dialled")
	}
}

func TestARedirectToTheMachineIsRefused(t *testing.T) {
	world := newNetwork(t, func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, "http://127.0.0.1/admin", http.StatusFound)
	})
	world.names["site.example"] = []netip.Addr{publicAddress}
	if _, err := get(world.client(), "http://site.example/moved"); !errors.Is(err, ErrBlocked) {
		t.Errorf("redirect: %v, want blocked", err)
	}
	if world.reached.Load() {
		t.Error("the machine was reached")
	}
}

func TestRedirectsAreBounded(t *testing.T) {
	world := newNetwork(t, func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, "/again", http.StatusFound)
	})
	world.names["site.example"] = []netip.Addr{publicAddress}
	if _, err := get(world.client(), "http://site.example/"); !errors.Is(err, ErrTooManyRedirects) {
		t.Errorf("redirect loop: %v", err)
	}
}

func TestAnUnknownNameFails(t *testing.T) {
	world := newNetwork(t, func(http.ResponseWriter, *http.Request) {})
	world.names["empty.example"] = nil
	for _, address := range []string{"http://unknown.example/", "http://empty.example/"} {
		if _, err := get(world.client(), address); err == nil || errors.Is(err, ErrBlocked) {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestADialFailureIsReported(t *testing.T) {
	client := NewClient(Config{
		Lookup: func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{publicAddress}, nil },
		Dial: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("refused")
		},
	})
	if _, err := get(client, "http://site.example/"); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("dial failure: %v", err)
	}
}

func TestTheClientHasNoProxyNorCookieJar(t *testing.T) {
	client := NewClient(Config{})
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil || client.Jar != nil || client.CheckRedirect == nil {
		t.Errorf("client %+v", client)
	}
	// The default dial still refuses a local address, before connecting.
	if _, err := get(client, "http://127.0.0.1:1/"); !errors.Is(err, ErrBlocked) {
		t.Errorf("loopback: %v", err)
	}
	guarded := &guardedDialer{}
	if _, err := guarded.dialContext(context.Background(), "tcp", "nohost"); !errors.Is(err, ErrBlocked) {
		t.Errorf("an address without a port: %v", err)
	}
}

func TestCheckURL(t *testing.T) {
	cases := map[string]error{
		"https://example.org/":           nil,
		"http://93.184.215.14/":          nil,
		"ftp://example.org/file":         ErrInvalidURL,
		"file:///etc/passwd":             ErrInvalidURL,
		"data:text/plain,hello":          ErrInvalidURL,
		"https://":                       ErrInvalidURL,
		"https://user:pass@example.org/": ErrInvalidURL,
		"http://localhost:8080/admin":    ErrBlocked,
		"http://api.localhost/":          ErrBlocked,
		"http://LOCALHOST./":             ErrBlocked,
		"http://127.0.0.1/":              ErrBlocked,
		"http://[::ffff:127.0.0.1]/":     ErrBlocked,
		"http://169.254.169.254/latest/": ErrBlocked,
	}
	for raw, want := range cases {
		parsed, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckURL(parsed); !errors.Is(err, want) || (want == nil && err != nil) {
			t.Errorf("%q: %v, want %v", raw, err, want)
		}
	}
}

func TestBlocked(t *testing.T) {
	public := []string{"93.184.215.14", "2606:2800:220:1:248:1893:25c8:1946", "8.8.8.8"}
	local := []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.1.1", "0.1.2.3",
		"100.100.0.1", "198.18.0.1", "224.0.0.1", "::", "::1", "fe80::1", "fc00::1", "::ffff:10.0.0.1"}
	for _, address := range public {
		if Blocked(netip.MustParseAddr(address)) {
			t.Errorf("%s blocked", address)
		}
	}
	for _, address := range local {
		if !Blocked(netip.MustParseAddr(address)) {
			t.Errorf("%s not blocked", address)
		}
	}
}
