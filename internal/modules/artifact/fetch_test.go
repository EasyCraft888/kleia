package artifact_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/netguard"
	"github.com/easycraft/kleia/internal/ports"
)

// roundTrip adapts a function to http.RoundTripper: the site of a test,
// with no network.
type roundTrip func(*http.Request) (*http.Response, error)

func (function roundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

// site answers every request with status, contentType and body, and keeps
// the last request.
func site(status int, contentType, body string, last **http.Request) *http.Client {
	return &http.Client{Transport: roundTrip(func(request *http.Request) (*http.Response, error) {
		*last = request
		header := http.Header{}
		if contentType != "" {
			header.Set("Content-Type", contentType)
		}
		return &http.Response{
			StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body)),
			ContentLength: int64(len(body)), Request: request,
		}, nil
	})}
}

func runFetch(t *testing.T, handler command.Handler, address string) (artifact.FetchResponse, command.Output, error) {
	t.Helper()
	args, err := json.Marshal(map[string]string{"url": address})
	if err != nil {
		t.Fatal(err)
	}
	output, err := handler.Run(context.Background(), args)
	var response artifact.FetchResponse
	if err == nil {
		if err := json.Unmarshal(output.Data, &response); err != nil {
			t.Fatalf("data %s: %v", output.Data, err)
		}
	}
	return response, output, err
}

func fetchCode(err error) errcode.Code {
	if coded, ok := errcode.As(err); ok {
		return coded.Code
	}
	return ""
}

func TestFetchSendsAGetWithAcceptAndUserAgentOnly(t *testing.T) {
	var last *http.Request
	handler := artifact.NewFetch(artifact.FetchDeps{Client: site(http.StatusOK, "application/json", `{"eur": 1.08}`, &last)})
	response, output, err := runFetch(t, handler, "https://Data.Example.com/prices.json#top")
	if err != nil {
		t.Fatal(err)
	}
	if last.Method != http.MethodGet || last.Body != nil || last.URL.String() != "https://data.example.com/prices.json" {
		t.Errorf("request %s %s", last.Method, last.URL)
	}
	for name := range last.Header {
		if name != "Accept" && name != "User-Agent" {
			t.Errorf("header %s sent", name)
		}
	}
	if response != (artifact.FetchResponse{Status: 200, ContentType: "application/json", Body: `{"eur": 1.08}`}) {
		t.Errorf("response %+v", response)
	}
	want := map[string]string{"host": "data.example.com", "status": "200", "size": "13"}
	for key, value := range want {
		if output.Journal[key] != value {
			t.Errorf("journal %v", output.Journal)
		}
	}
	if strings.Contains(output.Text, "1.08") {
		t.Errorf("the text holds the body: %q", output.Text)
	}
}

func TestFetchAnswersTextAsTextAndAnythingElseAsBase64(t *testing.T) {
	cases := []struct {
		contentType, body string
		text              bool
	}{
		{"text/csv; charset=utf-8", "a,b\n1,2", true},
		{"application/json", `{"a":1}`, true},
		{"application/ld+json", `{"a":1}`, true},
		{"application/atom+xml", "<feed/>", true},
		{"application/javascript", "var a", true},
		{"text/plain", "\xff\xfe", false},
		{"image/png", "\x89PNG", false},
		{"", "raw", false},
		{"not a type;;", "raw", false},
	}
	for _, testCase := range cases {
		var last *http.Request
		handler := artifact.NewFetch(artifact.FetchDeps{Client: site(http.StatusOK, testCase.contentType, testCase.body, &last)})
		response, _, err := runFetch(t, handler, "https://data.example.com/")
		if err != nil {
			t.Fatal(err)
		}
		if testCase.text && (response.Body != testCase.body || response.Encoding != "") {
			t.Errorf("%s: %+v, want text", testCase.contentType, response)
		}
		if !testCase.text && (response.Body != base64.StdEncoding.EncodeToString([]byte(testCase.body)) || response.Encoding != "base64") {
			t.Errorf("%s: %+v, want base64", testCase.contentType, response)
		}
	}
}

func TestFetchPassesAStatusThatIsNotASuccess(t *testing.T) {
	var last *http.Request
	handler := artifact.NewFetch(artifact.FetchDeps{Client: site(http.StatusNotFound, "text/plain", "missing", &last)})
	response, _, err := runFetch(t, handler, "http://data.example.com/none")
	if err != nil || response.Status != http.StatusNotFound || response.Body != "missing" {
		t.Errorf("response %+v, %v", response, err)
	}
}

func TestFetchRefusals(t *testing.T) {
	noCall := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		t.Error("a request was sent")
		return nil, errors.New("unexpected")
	})}
	handler := artifact.NewFetch(artifact.FetchDeps{Client: noCall})
	cases := map[string]errcode.Code{
		"ftp://data.example.com/prices.json": errcode.ArtifactFetchInvalidURL,
		"file:///etc/passwd":                 errcode.ArtifactFetchInvalidURL,
		"data:text/plain,hello":              errcode.ArtifactFetchInvalidURL,
		"https://user:secret@example.com/":   errcode.ArtifactFetchInvalidURL,
		"::bad":                              errcode.ArtifactFetchInvalidURL,
		"http://127.0.0.1/admin":             errcode.ArtifactFetchBlocked,
		"http://localhost/":                  errcode.ArtifactFetchBlocked,
	}
	for address, want := range cases {
		if _, _, err := runFetch(t, handler, address); fetchCode(err) != want {
			t.Errorf("%s: %v, want %s", address, err, want)
		}
	}
	if _, err := handler.Run(context.Background(), json.RawMessage(`[]`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("broken arguments: %v", err)
	}
}

func TestFetchFailures(t *testing.T) {
	failing := func(err error) *http.Client {
		return &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return nil, err })}
	}
	cases := map[errcode.Code]*http.Client{
		errcode.ArtifactFetchBlocked:     failing(netguard.ErrBlocked),
		errcode.ArtifactFetchInvalidURL:  failing(netguard.ErrInvalidURL),
		errcode.ArtifactFetchUnavailable: failing(errors.New("connection reset")),
		errcode.ArtifactFetchTimeout:     failing(context.DeadlineExceeded),
	}
	for want, client := range cases {
		if _, _, err := runFetch(t, artifact.NewFetch(artifact.FetchDeps{Client: client}), "https://data.example.com/"); fetchCode(err) != want {
			t.Errorf("%v, want %s", err, want)
		}
	}
}

func TestFetchCapsTheResponse(t *testing.T) {
	var last *http.Request
	large := strings.Repeat("a", artifact.FetchMaxBytes+1)
	announced := artifact.NewFetch(artifact.FetchDeps{Client: site(http.StatusOK, "text/csv", large, &last)})
	if _, _, err := runFetch(t, announced, "https://data.example.com/large.csv"); fetchCode(err) != errcode.ArtifactFetchTooLarge {
		t.Errorf("announced: %v", err)
	}
	// A response that does not announce its length is cut at the cap.
	unannounced := &http.Client{Transport: roundTrip(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(large)),
			ContentLength: -1, Request: request}, nil
	})}
	if _, _, err := runFetch(t, artifact.NewFetch(artifact.FetchDeps{Client: unannounced}), "https://data.example.com/"); fetchCode(err) != errcode.ArtifactFetchTooLarge {
		t.Errorf("unannounced: %v", err)
	}
}

// slowBody never ends before its context does.
type slowBody struct{ ctx context.Context }

func (body slowBody) Read([]byte) (int, error) {
	<-body.ctx.Done()
	return 0, body.ctx.Err()
}

func (slowBody) Close() error { return nil }

func TestFetchBoundsTheRequestAndItsReading(t *testing.T) {
	slow := &http.Client{Transport: roundTrip(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: slowBody{request.Context()},
			ContentLength: -1, Request: request}, nil
	})}
	handler := artifact.NewFetch(artifact.FetchDeps{Client: slow, Timeout: 20 * time.Millisecond})
	if _, _, err := runFetch(t, handler, "https://data.example.com/slow"); fetchCode(err) != errcode.ArtifactFetchTimeout {
		t.Errorf("slow body: %v", err)
	}
	if handler.Spec().Timeout <= 20*time.Millisecond {
		t.Errorf("the core's delay %s does not outlast the request's", handler.Spec().Timeout)
	}
}

func TestFetchSpec(t *testing.T) {
	handler := artifact.NewFetch(artifact.FetchDeps{})
	effects := handler.Effects()
	if handler.Spec().Name != artifact.FetchName || effects.Impact != command.SideEffect || effects.Output != command.Untrusted ||
		effects.Source != ports.SourceWebPage {
		t.Errorf("spec %+v, effects %+v", handler.Spec(), effects)
	}
	if artifact.FetchMaxBytes != 5<<20 || artifact.FetchTimeout != 20*time.Second {
		t.Errorf("caps %d bytes, %s", artifact.FetchMaxBytes, artifact.FetchTimeout)
	}
	// Never offered to the model.
	for _, tool := range artifact.Handlers(artifact.Deps{}) {
		if tool.Spec().Name == artifact.FetchName {
			t.Error("artifact.fetch is among the model's tools")
		}
	}
}

func TestCreateTeachesTheBrokeredRequest(t *testing.T) {
	description := artifact.Handlers(artifact.Deps{})[0].Spec().Description
	for _, part := range []string{"kleia: 'fetch'", "'fetch-result'", "window.parent.postMessage", "GET only", "only inside Kleia's viewer"} {
		if !strings.Contains(description, part) {
			t.Errorf("artifact.create's description lacks %q", part)
		}
	}
}

func TestTheDescriptionsTeachTheSpreadsheetFlow(t *testing.T) {
	handlers := artifact.Handlers(artifact.Deps{})
	for index, parts := range [][]string{
		{"openpyxl", "formulas as formulas", "column widths", "no preview"},
		{"openpyxl", "/in/<name>", "charts, images and pivot tables"},
	} {
		spec := handlers[index].Spec()
		for _, part := range parts {
			if !strings.Contains(spec.Description, part) {
				t.Errorf("%s's description lacks %q", spec.Name, part)
			}
		}
	}
}

func TestAFetchIsBoundedByTheHostItReads(t *testing.T) {
	fetch, ok := artifact.NewFetch(artifact.FetchDeps{}).(command.Targeter)
	if !ok {
		t.Fatal("artifact.fetch declares no targets")
	}
	if kinds := fetch.TargetKinds(); len(kinds) != 1 || kinds[0] != command.TargetDomains {
		t.Errorf("kinds %v", kinds)
	}
	targets, err := fetch.Targets(context.Background(), json.RawMessage(`{"url":"https://Data.Example.com:8443/prices.json"}`))
	if err != nil || len(targets.Domains) != 1 || targets.Domains[0] != "data.example.com" || targets.Folders != nil {
		t.Errorf("targets %+v, %v", targets, err)
	}
	if _, err := fetch.Targets(context.Background(), json.RawMessage(`{"url":"file:///etc/passwd"}`)); err == nil {
		t.Error("a file address has targets")
	}
	if _, err := fetch.Targets(context.Background(), json.RawMessage(`[]`)); err == nil {
		t.Error("invalid arguments have targets")
	}
}

func TestAnInternationalisedHostIsInPunycode(t *testing.T) {
	fetch, ok := artifact.NewFetch(artifact.FetchDeps{}).(command.Targeter)
	if !ok {
		t.Fatal("artifact.fetch declares no targets")
	}
	cases := map[string]string{
		"https://evil.\u516c\u53f8.cn/a.json":                          "evil.xn--55qx5d.cn",
		"https://\uff45\uff58\uff41\uff4d\uff50\uff4c\uff45.com:8443/": "example.com",
	}
	for address, want := range cases {
		args, err := json.Marshal(map[string]string{"url": address})
		if err != nil {
			t.Fatal(err)
		}
		targets, err := fetch.Targets(context.Background(), args)
		if err != nil || len(targets.Domains) != 1 || targets.Domains[0] != want {
			t.Errorf("%s: targets %+v, %v; want %s", address, targets, err, want)
		}
	}
	parsed, err := artifact.ParseFetchURL("https://\uff45\uff58\uff41\uff4d\uff50\uff4c\uff45.com:8443/a")
	if err != nil || parsed.Host != "example.com:8443" {
		t.Errorf("parsed %v, %v", parsed, err)
	}
	// A fullwidth local name is the local name, and blocked as such.
	if _, err := artifact.ParseFetchURL("http://\uff4c\uff4f\uff43\uff41\uff4c\uff48\uff4f\uff53\uff54/"); fetchCode(err) != errcode.ArtifactFetchBlocked {
		t.Errorf("fullwidth localhost: %v", err)
	}
	if _, err := artifact.ParseFetchURL("https://a\u200db.com/"); fetchCode(err) != errcode.ArtifactFetchInvalidURL {
		t.Errorf("a host the conversion refuses: %v", err)
	}
}
