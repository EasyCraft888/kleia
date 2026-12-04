package artifact

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/netguard"
	"github.com/easycraft/kleia/internal/ports"
)

// FetchName is the tool of a page's brokered request (ADR 0088, "A page
// reads data through a brokered request"): one GET a page in Kleia's
// viewer asks for. It runs through the security core, in the page's
// conversation, but is never offered to the model: Handlers leaves it
// out, and the viewer's service holds the wrapped Command.
const FetchName = "artifact.fetch"

// Caps of a request (ADR 0088). The requests of one opening are capped by
// the viewer's service.
const (
	// FetchMaxBytes is the largest response a page receives.
	FetchMaxBytes = 5 << 20
	// FetchTimeout is the longest a request may take, response read.
	FetchTimeout = 20 * time.Second
)

// fetchAccept is the Accept header: whatever the site answers.
const fetchAccept = "*/*"

// fetchUserAgent names a generic client, never the user.
const fetchUserAgent = "Mozilla/5.0 (compatible; Kleia page)"

// FetchDeps are the dependencies of artifact.fetch.
type FetchDeps struct {
	// Client sends the request: netguard's, which connects only to public
	// addresses and keeps no cookie; nil: netguard.NewClient's default.
	Client *http.Client
	// Timeout bounds a request; zero: FetchTimeout.
	Timeout time.Duration
}

// NewFetch returns the artifact.fetch tool.
func NewFetch(deps FetchDeps) command.Handler {
	client := deps.Client
	if client == nil {
		client = netguard.NewClient(netguard.Config{})
	}
	timeout := deps.Timeout
	if timeout <= 0 {
		timeout = FetchTimeout
	}
	return &Fetch{client: client, timeout: timeout}
}

// Fetch is the artifact.fetch tool.
type Fetch struct {
	client  *http.Client
	timeout time.Duration
}

const fetchSchema = `{
  "type": "object",
  "required": ["url"],
  "properties": {
    "url": {"type": "string", "minLength": 1, "maxLength": 4096}
  },
  "additionalProperties": false
}`

// FetchResponse is the structured result of artifact.fetch (Output.Data):
// what the page receives. Body is the response as text when it is text,
// otherwise base64 with Encoding "base64".
type FetchResponse struct {
	Status      int    `json:"status"`
	ContentType string `json:"contentType"`
	Body        string `json:"body"`
	Encoding    string `json:"encoding,omitempty"`
}

// Spec implements command.Handler.
func (fetch *Fetch) Spec() command.Spec {
	return command.Spec{
		Name: FetchName,
		Description: "A GET over http or https that a page in Kleia's viewer asks for, answered to the page. " +
			"Never offered to the model.",
		InputSchema: json.RawMessage(fetchSchema),
		// The core's delay outlasts the request's own: the page receives
		// artifact.fetch_timeout from the tool.
		Timeout: fetch.timeout + 5*time.Second,
	}
}

// Effects implements command.Handler: a request leaves the machine, and
// brings a site's content (to the page, never to the model).
func (fetch *Fetch) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Untrusted, Source: ports.SourceWebPage}
}

// TargetKinds implements command.Targeter: a request is bounded by the
// domains it reads from (ADR 0079, F7-12).
func (fetch *Fetch) TargetKinds() []command.TargetKind {
	return []command.TargetKind{command.TargetDomains}
}

// Targets implements command.Targeter: the host of the address, lowercase,
// in punycode for an internationalised name (ParseFetchURL).
// An address that is not one artifact.fetch reads is refused here, before
// any level is final.
func (fetch *Fetch) Targets(_ context.Context, args json.RawMessage) (ports.Targets, error) {
	var input struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", FetchName, command.ErrInvalidArgs)
	}
	address, err := ParseFetchURL(input.URL)
	if err != nil {
		return ports.Targets{}, err
	}
	return ports.Targets{Domains: []string{strings.ToLower(address.Hostname())}}, nil
}

// Run implements command.Handler: one GET, with no header but Accept and
// User-Agent and no body, the response capped at FetchMaxBytes and the
// request at the timeout. The journal keeps the host, the status and the
// size, never the body.
func (fetch *Fetch) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var input struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", FetchName, command.ErrInvalidArgs)
	}
	address, err := ParseFetchURL(input.URL)
	if err != nil {
		return command.Output{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, fetch.timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return command.Output{}, fetchFailure(errcode.ArtifactFetchInvalidURL, err)
	}
	request.Header.Set("Accept", fetchAccept)
	request.Header.Set("User-Agent", fetchUserAgent)
	response, err := fetch.client.Do(request)
	if err != nil {
		return command.Output{}, sendFailure(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.ContentLength > FetchMaxBytes {
		return command.Output{}, fetchFailure(errcode.ArtifactFetchTooLarge, nil)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, FetchMaxBytes+1))
	if err != nil {
		return command.Output{}, sendFailure(ctx, err)
	}
	if len(body) > FetchMaxBytes {
		return command.Output{}, fetchFailure(errcode.ArtifactFetchTooLarge, nil)
	}
	return fetchOutput(address.Hostname(), response, body)
}

// ParseFetchURL is the address of a page's request: http or https, with a
// host and no credentials, its fragment dropped, its host in ASCII
// (policy.ASCIIHost: an internationalised name in punycode, as the rules
// hold it); artifact.fetch_invalid_url otherwise, a host the conversion
// refuses included, artifact.fetch_blocked for a literal local host,
// checked on the converted host.
func ParseFetchURL(raw string) (*url.URL, error) {
	address, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fetchFailure(errcode.ArtifactFetchInvalidURL, err)
	}
	if host := address.Hostname(); host != "" && !strings.HasPrefix(address.Host, "[") {
		ascii, err := policy.ASCIIHost(host)
		if err != nil {
			return nil, fetchFailure(errcode.ArtifactFetchInvalidURL, err)
		}
		if port := address.Port(); port != "" {
			ascii += ":" + port
		}
		address.Host = ascii
	}
	if err := netguard.CheckURL(address); err != nil {
		if errors.Is(err, netguard.ErrBlocked) {
			return nil, fetchFailure(errcode.ArtifactFetchBlocked, err)
		}
		return nil, fetchFailure(errcode.ArtifactFetchInvalidURL, err)
	}
	address.Fragment, address.RawFragment = "", ""
	return address, nil
}

// fetchOutput is what the page receives, and what the journal keeps.
func fetchOutput(host string, response *http.Response, body []byte) (command.Output, error) {
	contentType := response.Header.Get("Content-Type")
	result := FetchResponse{Status: response.StatusCode, ContentType: contentType}
	if isText(contentType) && utf8.Valid(body) {
		result.Body = string(body)
	} else {
		result.Body, result.Encoding = base64.StdEncoding.EncodeToString(body), "base64"
	}
	data, err := json.Marshal(result)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", FetchName, err)
	}
	status, size := strconv.Itoa(response.StatusCode), strconv.Itoa(len(body))
	return command.Output{
		Text:    fmt.Sprintf("HTTP %s, %s bytes, sent to the page", status, size),
		Data:    data,
		Journal: map[string]string{"host": strings.ToLower(host), "status": status, "size": size},
	}, nil
}

// isText tells whether a response of contentType is text the page reads as
// a string: text/*, JSON, XML, JavaScript.
func isText(contentType string) bool {
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch {
	case strings.HasPrefix(media, "text/"), strings.HasSuffix(media, "+json"), strings.HasSuffix(media, "+xml"):
		return true
	default:
		switch media {
		case "application/json", "application/xml", "application/javascript", "application/ecmascript":
			return true
		}
		return false
	}
}

// sendFailure is the code of a request that got no whole response: a
// refused address, a timeout, or a site that could not be reached.
func sendFailure(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, netguard.ErrBlocked):
		return fetchFailure(errcode.ArtifactFetchBlocked, err)
	case errors.Is(err, netguard.ErrInvalidURL):
		return fetchFailure(errcode.ArtifactFetchInvalidURL, err)
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fetchFailure(errcode.ArtifactFetchTimeout, err)
	default:
		return fetchFailure(errcode.ArtifactFetchUnavailable, err)
	}
}

func fetchFailure(code errcode.Code, cause error) error {
	if cause == nil {
		return fmt.Errorf("%s: %w", FetchName, errcode.New(code))
	}
	return fmt.Errorf("%s: %w", FetchName, errcode.Wrap(code, cause))
}
