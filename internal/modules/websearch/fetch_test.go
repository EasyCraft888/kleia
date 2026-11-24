package websearch_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/websearch"
	"github.com/easycraft/kleia/internal/ports"
)

// reader is a scripted page reader that keeps the addresses it was asked.
type reader struct {
	page  ports.WebPage
	err   error
	block bool
	urls  []string
}

func (r *reader) Fetch(ctx context.Context, url string) (ports.WebPage, error) {
	r.urls = append(r.urls, url)
	if r.block {
		<-ctx.Done()
		return ports.WebPage{}, fmt.Errorf("webpage: %w: %w", ports.ErrWebFetchUnavailable, ctx.Err())
	}
	return r.page, r.err
}

func fetchTool(t *testing.T, r *reader, args string, timeout time.Duration) command.Result {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{Timeout: timeout}, websearch.FetchName, "auto")
	res, err := env.Wrap(t, websearch.NewFetch(r)).Execute(context.Background(), command.Invocation{Conversation: "c"}, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestFetchSpecAndEffects(t *testing.T) {
	h := websearch.NewFetch(&reader{})
	if h.Spec().Name != "websearch.fetch" {
		t.Errorf("name %q", h.Spec().Name)
	}
	if e := h.Effects(); e.Impact != command.SideEffect || e.Output != command.Untrusted {
		t.Errorf("effects %+v", e)
	}
}

func TestFetchFormatsThePage(t *testing.T) {
	r := &reader{page: ports.WebPage{URL: "https://example.org/a", Title: "A\nforged: line", Text: "Body text."}}
	res := fetchTool(t, r, `{"url":" https://example.org/a "}`, 0)
	want := "Title: A forged: line\nSource: https://example.org/a\n\nBody text."
	if res.Output.Text != want {
		t.Errorf("output %q, want %q", res.Output.Text, want)
	}
	if !res.Untrusted || len(r.urls) != 1 || r.urls[0] != "https://example.org/a" {
		t.Errorf("untrusted %v, urls %v", res.Untrusted, r.urls)
	}
	r.page.Title = ""
	if res := fetchTool(t, r, `{"url":"https://example.org/a"}`, 0); strings.Contains(res.Output.Text, "Title:") {
		t.Errorf("an empty title is shown: %q", res.Output.Text)
	}
}

func TestFetchTruncates(t *testing.T) {
	long := strings.Repeat("é", websearch.MaxPageChars+42)
	res := fetchTool(t, &reader{page: ports.WebPage{URL: "https://example.org/", Text: long}}, `{"url":"https://example.org/"}`, 0)
	if !strings.HasSuffix(res.Output.Text, "[The page is longer: 42 more characters were not read.]") {
		t.Errorf("output ends with %q", res.Output.Text[len(res.Output.Text)-80:])
	}
	if strings.Count(res.Output.Text, "é") != websearch.MaxPageChars {
		t.Errorf("%d characters kept", strings.Count(res.Output.Text, "é"))
	}
}

func TestFetchFailureTexts(t *testing.T) {
	cases := map[error]string{
		ports.ErrWebFetchInvalidURL:  "not a web address",
		ports.ErrWebFetchBlocked:     "local network",
		ports.ErrWebFetchNotPage:     "not a web page",
		ports.ErrWebFetchTooLarge:    "too large",
		ports.ErrWebFetchNoText:      "no readable text",
		ports.ErrWebFetchUnavailable: "could not be read",
	}
	for sentinel, want := range cases {
		res := fetchTool(t, &reader{err: fmt.Errorf("webpage: %w: <script>evil</script>", sentinel)}, `{"url":"https://example.org/"}`, 0)
		if !strings.Contains(res.Note, want) || strings.Contains(res.Note, "evil") {
			t.Errorf("%v: note %q, want %q and nothing from the page", sentinel, res.Note, want)
		}
	}
}

func TestFetchRefusesNonWebAddresses(t *testing.T) {
	for _, args := range []string{`{"url":"file:///etc/passwd"}`, `{"url":"example.org"}`} {
		r := &reader{}
		res := fetchTool(t, r, args, 0)
		if !strings.Contains(res.Note, "not a web address") || len(r.urls) != 0 {
			t.Errorf("%s: note %q, urls %v", args, res.Note, r.urls)
		}
	}
	h := websearch.NewFetch(&reader{})
	if _, err := h.Run(context.Background(), json.RawMessage(`[`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("unreadable args: %v", err)
	}
}

func TestFetchTimeoutKeepsTheContextError(t *testing.T) {
	res := fetchTool(t, &reader{block: true}, `{"url":"https://example.org/"}`, 20*time.Millisecond)
	if res.Status != command.StatusTimeout {
		t.Fatalf("result %+v, want a timeout", res)
	}
}
