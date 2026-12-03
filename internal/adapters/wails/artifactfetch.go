package wails

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/errcode"
	artifacttool "github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/ports"
)

// The brokered request of a page (ADR 0088, "A page reads data through a
// brokered request"): the viewer relays a page's request to Fetch for one
// opening of the page (a session), asks the user about a host the first
// time, and posts the answer back to the page. The page itself cannot call
// a binding: its policy forbids every request.

// The origins of a page the viewer opens.
const (
	// OriginClean: Kleia wrote the page in a clean conversation, and the
	// file is as it wrote it. Only such a page has its hosts remembered.
	OriginClean = "clean"
	// OriginContaminated: Kleia wrote the page in a conversation that read
	// external content.
	OriginContaminated = "contaminated"
	// OriginUnknown: no record (incognito, a file Kleia did not make), or
	// a file changed outside Kleia since.
	OriginUnknown = "unknown"
)

// Caps of an opening.
const (
	// FetchesPerSession is the number of requests one opening may make.
	FetchesPerSession = 50
	// maxSessions bounds the openings kept: the oldest goes first.
	maxSessions = 64
)

// ArtifactFetcher runs a page's request: the artifact.fetch Command
// (*command.Command), wrapped by the security core.
type ArtifactFetcher interface {
	Execute(ctx context.Context, invocation command.Invocation, args json.RawMessage) (command.Result, error)
}

// ArtifactSession is an opening of a page in the viewer: the id its
// requests go with, the page's file name and its origin (OriginClean,
// OriginContaminated, OriginUnknown).
type ArtifactSession struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Origin string `json:"origin"`
}

// ArtifactFetchResult is the answer to a page's request: the response, or
// an error code (artifact.fetch_*). Ask names the host to ask the user
// about, with artifact.fetch_refused, when the user has not answered yet.
type ArtifactFetchResult struct {
	OK          bool   `json:"ok"`
	Status      int    `json:"status,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Body        string `json:"body,omitempty"`
	Encoding    string `json:"encoding,omitempty"`
	Error       string `json:"error,omitempty"`
	Ask         string `json:"ask,omitempty"`
}

// pageSession is an opening of a page: what it was when opened, and what
// the user allowed it this time.
type pageSession struct {
	name         string
	hash         string
	origin       string
	conversation ports.ConversationID
	// once are the hosts allowed for this opening.
	once     map[string]bool
	requests int
}

// pageFacts are a page's file as it is now, and its origin.
type pageFacts struct {
	path, hash, origin string
	conversation       ports.ConversationID
}

// OpenSession opens the page of path in the viewer for its requests: its
// content's hash and its origin are read now, for the whole opening.
func (service *ArtifactService) OpenSession(ctx context.Context, path string) (ArtifactSession, error) {
	page, err := service.page(ctx, path)
	if err != nil {
		return ArtifactSession{}, fail(err)
	}
	id, err := randomToken()
	if err != nil {
		return ArtifactSession{}, fail(err)
	}
	session := &pageSession{
		name: baseName(page.path), hash: page.hash, origin: page.origin, conversation: page.conversation,
		once: map[string]bool{},
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	service.sessions[id] = session
	service.opened = append(service.opened, id)
	if len(service.opened) > maxSessions {
		delete(service.sessions, service.opened[0])
		service.opened = service.opened[1:]
	}
	return ArtifactSession{ID: id, Name: session.name, Origin: session.origin}, nil
}

// Fetch runs a page's request for its opening: an http or https address,
// whose host the user allowed for the page or for this opening, within
// FetchesPerSession requests. A host not allowed yet is
// artifact.fetch_refused, naming the host to ask the user about; nothing
// is sent.
func (service *ArtifactService) Fetch(ctx context.Context, sessionID, address string) ArtifactFetchResult {
	session, ok := service.session(sessionID)
	if !ok {
		return fetchError(errcode.ArtifactFetchUnavailable)
	}
	parsed, err := artifacttool.ParseFetchURL(address)
	if err != nil {
		return fetchError(fetchCode(err))
	}
	host := strings.ToLower(parsed.Hostname())
	if !service.allowed(ctx, session, host) {
		result := fetchError(errcode.ArtifactFetchRefused)
		result.Ask = host
		return result
	}
	if !service.take(session) {
		return fetchError(errcode.ArtifactFetchLimit)
	}
	if service.deps.Fetch == nil {
		return fetchError(errcode.ArtifactFetchUnavailable)
	}
	args, err := json.Marshal(map[string]string{"url": parsed.String()})
	if err != nil {
		return fetchError(errcode.ArtifactFetchUnavailable)
	}
	// The call is never marked contaminated, even for a page of a
	// contaminated conversation: the user's consent to the request is the
	// viewer's host prompt, a direct action in Kleia's own window, which
	// for such a page is never remembered. Marked, the core would also ask
	// in the thread (a side effect from a contaminated conversation), a
	// second prompt, away from the page, about the same request. The user's
	// rules still apply: "forbidden" refuses it, "confirm" asks.
	result, err := service.deps.Fetch.Execute(ctx, command.Invocation{Conversation: session.conversation}, args)
	if err != nil {
		return fetchError(errcode.ArtifactFetchUnavailable)
	}
	return fetchAnswer(result)
}

// ApproveHost allows a page's opening to read from host. remember keeps
// the approval for the page's content, for a page of clean origin only:
// for any other, the approval holds for this opening alone.
func (service *ArtifactService) ApproveHost(ctx context.Context, sessionID, host string, remember bool) error {
	session, ok := service.session(sessionID)
	if !ok {
		return fail(errcode.New(errcode.ArtifactNotFound))
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return fail(errcode.New(errcode.ArtifactFetchInvalidURL))
	}
	service.mu.Lock()
	session.once[host] = true
	service.mu.Unlock()
	if !remember || session.origin != OriginClean || service.deps.Hosts == nil {
		return nil
	}
	if err := service.deps.Hosts.ApproveArtifactHost(ctx, session.hash, host, time.Now()); err != nil {
		return fail(fmt.Errorf("artifacts: %w", err))
	}
	return nil
}

// Hosts are the hosts the page of path may read from without asking: those
// remembered for its content as it is now, for a page of clean origin.
func (service *ArtifactService) Hosts(ctx context.Context, path string) ([]string, error) {
	page, err := service.page(ctx, path)
	if err != nil {
		return nil, fail(err)
	}
	if page.origin != OriginClean || service.deps.Hosts == nil {
		return []string{}, nil
	}
	hosts, err := service.deps.Hosts.ArtifactHosts(ctx, page.hash)
	if err != nil {
		return nil, fail(fmt.Errorf("artifacts: %w", err))
	}
	return hosts, nil
}

// RevokeHost forgets that the page of path may read from host: the next
// request to it asks again.
func (service *ArtifactService) RevokeHost(ctx context.Context, path, host string) error {
	page, err := service.page(ctx, path)
	if err != nil {
		return fail(err)
	}
	if service.deps.Hosts == nil {
		return nil
	}
	if err := service.deps.Hosts.RevokeArtifactHost(ctx, page.hash, strings.ToLower(strings.TrimSpace(host))); err != nil {
		return fail(fmt.Errorf("artifacts: %w", err))
	}
	return nil
}

// page reads the page of path: a page inside the allowed folders, its
// hash and its origin.
func (service *ArtifactService) page(ctx context.Context, path string) (pageFacts, error) {
	resolved, err := service.file(path)
	if err != nil {
		return pageFacts{}, err
	}
	if kind, _ := artifact.KindOf(resolved); kind != ports.ArtifactPage {
		return pageFacts{}, fmt.Errorf("artifacts: %w", errcode.New(errcode.ArtifactUnsupportedKind, "name", baseName(resolved)))
	}
	data, err := os.ReadFile(resolved) // #nosec G304 -- path checked by fsguard
	if err != nil {
		return pageFacts{}, previewError(fmt.Errorf("artifacts: %w", err))
	}
	page := pageFacts{path: resolved, hash: artifact.Hash(data), origin: OriginUnknown}
	if service.deps.Records == nil {
		return page, nil
	}
	// No record, an unreadable one, or a file changed outside Kleia: the
	// page opens, of unknown origin. An unreadable record is never a
	// failure to open.
	record, err := service.deps.Records.ArtifactByPath(ctx, resolved)
	switch artifact.OriginOf(record, err, page.hash) {
	case artifact.OriginContaminated:
		page.origin = OriginContaminated
	case artifact.OriginClean:
		page.origin = OriginClean
	case artifact.OriginNotArtifact, artifact.OriginUnknown:
		return page, nil
	}
	page.conversation = record.Conversation
	return page, nil
}

func (service *ArtifactService) session(id string) (*pageSession, bool) {
	service.mu.Lock()
	defer service.mu.Unlock()
	session, ok := service.sessions[id]
	return session, ok
}

// allowed tells whether the opening may read from host: allowed this time,
// or remembered for a page of clean origin. An unreadable store asks.
func (service *ArtifactService) allowed(ctx context.Context, session *pageSession, host string) bool {
	service.mu.Lock()
	once := session.once[host]
	service.mu.Unlock()
	if once {
		return true
	}
	if session.origin != OriginClean || service.deps.Hosts == nil {
		return false
	}
	hosts, err := service.deps.Hosts.ArtifactHosts(ctx, session.hash)
	if err != nil {
		return false
	}
	for _, remembered := range hosts {
		if remembered == host {
			return true
		}
	}
	return false
}

// take counts a request of the opening: false beyond FetchesPerSession.
func (service *ArtifactService) take(session *pageSession) bool {
	service.mu.Lock()
	defer service.mu.Unlock()
	if session.requests >= FetchesPerSession {
		return false
	}
	session.requests++
	return true
}

// fetchAnswer is what the page receives of the Command's result.
func fetchAnswer(result command.Result) ArtifactFetchResult {
	switch result.Status {
	case command.StatusSuccess:
		var response artifacttool.FetchResponse
		if err := json.Unmarshal(result.Output.Data, &response); err != nil {
			return fetchError(errcode.ArtifactFetchUnavailable)
		}
		return ArtifactFetchResult{
			OK: true, Status: response.Status, ContentType: response.ContentType, Body: response.Body, Encoding: response.Encoding,
		}
	case command.StatusForbidden:
		return fetchError(errcode.ArtifactFetchForbidden)
	case command.StatusRejected:
		return fetchError(errcode.ArtifactFetchRefused)
	case command.StatusTimeout:
		return fetchError(errcode.ArtifactFetchTimeout)
	default:
		if result.Error != nil {
			return fetchError(fetchCode(result.Error))
		}
		return fetchError(errcode.ArtifactFetchUnavailable)
	}
}

// fetchCode is the artifact.fetch_* code of err; unavailable for any other.
func fetchCode(err error) errcode.Code {
	var coded *errcode.Error
	if errors.As(err, &coded) && strings.HasPrefix(string(coded.Code), "artifact.fetch_") {
		return coded.Code
	}
	return errcode.ArtifactFetchUnavailable
}

func fetchError(code errcode.Code) ArtifactFetchResult {
	return ArtifactFetchResult{Error: string(code)}
}
