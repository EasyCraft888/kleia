package webpage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// roundTrip adapts a function to http.RoundTripper.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reader(rt http.RoundTripper) *Adapter {
	return New(Config{HTTPClient: &http.Client{Transport: rt}})
}

func replay(file string) http.RoundTripper {
	return &cassette.Transport{Path: "testdata/" + file}
}

func noCall(t *testing.T) roundTrip {
	return func(*http.Request) (*http.Response, error) {
		t.Error("unexpected HTTP call")
		return nil, errors.New("unexpected")
	}
}

func fetch(a *Adapter, raw string) (ports.WebPage, error) {
	return a.Fetch(context.Background(), raw)
}

func TestArticle(t *testing.T) {
	var got *http.Request
	a := reader(roundTrip(func(r *http.Request) (*http.Response, error) {
		got = r
		return replay("article.cassette").RoundTrip(r)
	}))
	page, err := fetch(a, "https://blog.example.org/hexagonal#ports")
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "Hexagonal architecture explained" {
		t.Errorf("title %q", page.Title)
	}
	if page.URL != "https://blog.example.org/hexagonal" {
		t.Errorf("url %q, want the address without its fragment", page.URL)
	}
	for _, want := range []string{"ports and adapters", "the core never imports an adapter"} {
		if !strings.Contains(page.Text, want) {
			t.Errorf("text misses %q: %q", want, page.Text)
		}
	}
	for _, chrome := range []string{"Careers", "All rights reserved", "Privacy policy"} {
		if strings.Contains(page.Text, chrome) {
			t.Errorf("text keeps the page chrome %q: %q", chrome, page.Text)
		}
	}
	if got.Header.Get("Accept") != accept || !strings.Contains(got.Header.Get("User-Agent"), "Kleia") {
		t.Errorf("headers %v", got.Header)
	}
}

func TestPlainText(t *testing.T) {
	page, err := fetch(reader(replay("plain.cassette")), "https://example.org/notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "" || page.Text != "RFC-style notes on ports and adapters.\nThe core depends on ports only." {
		t.Errorf("page %+v", page)
	}
}

func TestCharsetConverted(t *testing.T) {
	latin1 := "caf\xe9 cr\xe8me"
	a := reader(roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/plain; charset=iso-8859-1"}},
			Body: io.NopCloser(strings.NewReader(latin1))}, nil
	}))
	page, err := fetch(a, "https://example.org/")
	if err != nil {
		t.Fatal(err)
	}
	if page.Text != "café crème" {
		t.Errorf("text %q", page.Text)
	}
}

func TestFailures(t *testing.T) {
	cases := map[string]struct {
		rt   http.RoundTripper
		want error
	}{
		"not a page":   {replay("document.cassette"), ports.ErrWebFetchNotPage},
		"script only":  {replay("script_only.cassette"), ports.ErrWebFetchNoText},
		"not found":    {replay("not_found.cassette"), ports.ErrWebFetchUnavailable},
		"network":      {roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("reset") }), ports.ErrWebFetchUnavailable},
		"too big":      {body("text/plain", strings.Repeat("a", MaxBodyBytes+1), -1), ports.ErrWebFetchTooLarge},
		"declared big": {body("text/plain", "a", MaxBodyBytes+1), ports.ErrWebFetchTooLarge},
		"bad type":     {body("text/", "a", -1), ports.ErrWebFetchNotPage},
		"empty text":   {body("text/plain", "  \n ", -1), ports.ErrWebFetchNoText},
		"broken body": {roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(errReader{})}, nil
		}), ports.ErrWebFetchUnavailable},
	}
	for name, c := range cases {
		if _, err := fetch(reader(c.rt), "https://example.org/page"); !errors.Is(err, c.want) {
			t.Errorf("%s: error %v, want %v", name, err, c.want)
		}
	}
}

func TestSniffsAMissingContentType(t *testing.T) {
	page, err := fetch(reader(body("", "just some words", -1)), "https://example.org/")
	if err != nil || page.Text != "just some words" {
		t.Errorf("page %+v, %v", page, err)
	}
}

func body(contentType, text string, length int64) roundTrip {
	return func(r *http.Request) (*http.Response, error) {
		h := http.Header{}
		if contentType != "" {
			h.Set("Content-Type", contentType)
		}
		return &http.Response{StatusCode: 200, Header: h, ContentLength: length, Body: io.NopCloser(strings.NewReader(text)), Request: r}, nil
	}
}

func TestRefusedAddressesSendNothing(t *testing.T) {
	cases := map[string]error{
		"ftp://example.org/file":          ports.ErrWebFetchInvalidURL,
		"file:///etc/passwd":              ports.ErrWebFetchInvalidURL,
		"https://":                        ports.ErrWebFetchInvalidURL,
		"https://user:pass@example.org/":  ports.ErrWebFetchInvalidURL,
		"::bad":                           ports.ErrWebFetchInvalidURL,
		"http://localhost:8080/admin":     ports.ErrWebFetchBlocked,
		"http://api.localhost/":           ports.ErrWebFetchBlocked,
		"http://127.0.0.1/":               ports.ErrWebFetchBlocked,
		"http://[::1]:9000/":              ports.ErrWebFetchBlocked,
		"http://192.168.1.1/":             ports.ErrWebFetchBlocked,
		"http://10.0.0.8/":                ports.ErrWebFetchBlocked,
		"http://169.254.169.254/latest/":  ports.ErrWebFetchBlocked,
		"http://[::ffff:127.0.0.1]/":      ports.ErrWebFetchBlocked,
		"http://0.0.0.0/":                 ports.ErrWebFetchBlocked,
		"http://100.64.1.1/":              ports.ErrWebFetchBlocked,
		"http://[fd00::1]/":               ports.ErrWebFetchBlocked,
		"http://LOCALHOST./":              ports.ErrWebFetchBlocked,
		"https://example.org/\x7f":        ports.ErrWebFetchInvalidURL,
		"https://example.org:badport/x/y": ports.ErrWebFetchInvalidURL,
	}
	for raw, want := range cases {
		if _, err := fetch(reader(noCall(t)), raw); !errors.Is(err, want) {
			t.Errorf("%q: error %v, want %v", raw, err, want)
		}
	}
}

func TestRedirects(t *testing.T) {
	redirect := func(to string) roundTrip {
		return func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "final.example.org" {
				return replay("plain.cassette").RoundTrip(r)
			}
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {to}}, Body: http.NoBody, Request: r}, nil
		}
	}
	page, err := fetch(reader(redirect("https://final.example.org/notes")), "https://start.example.org/")
	if err != nil || page.URL != "https://final.example.org/notes" {
		t.Errorf("page %+v, %v, want the final address", page, err)
	}
	if _, err := fetch(reader(redirect("http://192.168.0.1/router")), "https://start.example.org/"); !errors.Is(err, ports.ErrWebFetchBlocked) {
		t.Errorf("redirect to a private address: %v", err)
	}
	if _, err := fetch(reader(redirect("ftp://final.example.org/")), "https://start.example.org/"); !errors.Is(err, ports.ErrWebFetchInvalidURL) {
		t.Errorf("redirect to ftp: %v", err)
	}
	loop := roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"/again"}}, Body: http.NoBody, Request: r}, nil
	})
	if _, err := fetch(reader(loop), "https://start.example.org/"); !errors.Is(err, ports.ErrWebFetchUnavailable) {
		t.Errorf("redirect loop: %v", err)
	}
}

func TestClientRefusesLocalConnections(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the local server was reached")
		_, _ = io.WriteString(w, "secret")
	}))
	defer srv.Close()
	// A public-looking name that resolves to the loopback address: only the
	// connection-time check can refuse it.
	port := srv.Listener.Addr().(interface{ String() string }).String()
	port = port[strings.LastIndex(port, ":"):]
	client := NewClient(5 * time.Second)
	tr := client.Transport.(*http.Transport)
	if tr.Proxy != nil {
		t.Error("the client uses a proxy")
	}
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1"+port, nil)
	_, err := client.Do(req)
	if !errors.Is(err, ports.ErrWebFetchBlocked) {
		t.Errorf("loopback connection: %v, want blocked", err)
	}
	// Through the reader, a name resolving to loopback is refused too.
	a := New(Config{HTTPClient: client})
	if _, err := fetch(a, "http://localtest.invalid"+port); err == nil {
		t.Error("an unresolvable name was read")
	}
}

func TestDialControl(t *testing.T) {
	if err := dialControl("tcp", "93.184.215.14:443", nil); err != nil {
		t.Errorf("public address refused: %v", err)
	}
	for _, addr := range []string{"127.0.0.1:80", "[::1]:443", "10.1.2.3:80", "nohost", "name.example:80"} {
		if err := dialControl("tcp", addr, nil); !errors.Is(err, ports.ErrWebFetchBlocked) {
			t.Errorf("%s: %v, want blocked", addr, err)
		}
	}
}

func TestBlockedAddr(t *testing.T) {
	public := []string{"93.184.215.14", "2606:2800:220:1:248:1893:25c8:1946", "8.8.8.8"}
	local := []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.1.1", "0.1.2.3",
		"100.100.0.1", "198.18.0.1", "224.0.0.1", "::", "::1", "fe80::1", "fc00::1", "::ffff:10.0.0.1"}
	for _, s := range public {
		if blockedAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s blocked", s)
		}
	}
	for _, s := range local {
		if !blockedAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s not blocked", s)
		}
	}
}

func TestDefaults(t *testing.T) {
	a := New(Config{})
	if a.client.CheckRedirect == nil || a.client.Timeout != 30*time.Second {
		t.Errorf("default client %+v", a.client)
	}
	if _, ok := a.client.Transport.(*http.Transport); !ok {
		t.Errorf("default transport %T", a.client.Transport)
	}
	// The reader's redirect rule replaces the given client's, on a copy.
	given := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return nil }}
	New(Config{HTTPClient: given})
	if given.CheckRedirect(&http.Request{URL: &url.URL{}}, nil) != nil {
		t.Error("the given client was changed")
	}
}

func TestRequestBuildFailure(t *testing.T) {
	//nolint:staticcheck // a nil context makes the request fail to build
	if _, err := reader(noCall(t)).Fetch(nil, "https://example.org/"); !errors.Is(err, ports.ErrWebFetchInvalidURL) {
		t.Errorf("nil context: %v", err)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("reset") }
