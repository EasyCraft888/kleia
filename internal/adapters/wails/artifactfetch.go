package wails

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	artifacttool "github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/ports"
)

// The brokered request of a page (ADR 0088, "A page reads data through a
// brokered request"): the viewer relays a page's request to Fetch for one
// opening of the page (a session), asks the user about a domain the first
// time, and posts the answer back to the page. The page itself cannot call
// a binding: its policy forbids every request. What holds beyond an
// opening is a permission rule of the user on artifact.fetch, bounded by
// the domains kind (ADR 0079, F7-12).

// The origins of a page the viewer opens.
const (
	// OriginClean: Kleia wrote the page in a clean conversation, and the
	// file is as it wrote it. Only such a page reads by the user's rules,
	// and may save one.
	OriginClean = "clean"
	// OriginContaminated: Kleia wrote the page in a conversation that read
	// external content.
	OriginContaminated = "contaminated"
	// OriginUnknown: no record (incognito, a file Kleia did not make), or
	// a file changed outside Kleia since.
	OriginUnknown = "unknown"
)

// The user's answers to the viewer's question about a domain.
const (
	// ApprovalOnce: "Allow this time", for this opening of the page.
	ApprovalOnce = "once"
	// ApprovalAlways: "Allow <domain>, don't ask again", an allow rule of
	// the user on artifact.fetch bounded by the domain.
	ApprovalAlways = "always"
)

// Where a domain an opening may read from comes from (ArtifactDomain.Scope).
const (
	// DomainByRule: a rule of the user allows it.
	DomainByRule = "rule"
	// DomainThisTime: the user allowed it for this opening.
	DomainThisTime = ApprovalOnce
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
// about, with artifact.fetch_refused, when the user has not answered yet,
// and Domain the domain an answer approves.
type ArtifactFetchResult struct {
	OK          bool   `json:"ok"`
	Status      int    `json:"status,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Body        string `json:"body,omitempty"`
	Encoding    string `json:"encoding,omitempty"`
	Error       string `json:"error,omitempty"`
	Ask         string `json:"ask,omitempty"`
	Domain      string `json:"domain,omitempty"`
}

// ArtifactDomain is a domain an opening of a page may read from, and where
// that comes from: DomainByRule or DomainThisTime.
type ArtifactDomain struct {
	Domain string `json:"domain"`
	Scope  string `json:"scope"`
}

// pageSession is an opening of a page: what it was when opened, and what
// the user allowed it this time.
type pageSession struct {
	name         string
	origin       string
	conversation ports.ConversationID
	// once are the domains allowed for this opening.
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
	session := &pageSession{name: baseName(page.path), origin: page.origin, conversation: page.conversation, once: map[string]bool{}}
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
// within FetchesPerSession requests. The user's rules on artifact.fetch
// are read first: one that forbids the host refuses it with
// artifact.fetch_forbidden, without asking. A host is then read when this
// opening allowed its domain, or, for a page of clean origin, when a rule
// bounded by domains allows it; otherwise it is artifact.fetch_refused,
// naming the host and the domain to ask the user about, and nothing is
// sent.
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
	domain := domainOf(host)
	rules := service.fetchRules()
	match := rules.LevelOf(artifacttool.FetchName, &ports.Targets{Domains: []string{host}})
	if match.Level == ports.LevelForbidden {
		return fetchError(errcode.ArtifactFetchForbidden)
	}
	service.mu.Lock()
	allowed := session.once[domain]
	service.mu.Unlock()
	if !allowed && (session.origin != OriginClean || !allowedByRule(rules, match)) {
		result := fetchError(errcode.ArtifactFetchRefused)
		result.Ask, result.Domain = host, domain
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
	// The user's consent to the request is the viewer's question, a direct
	// action in Kleia's own window, or the rule they saved from it: the
	// core must never ask a second time in the thread, away from the page.
	// So the call is never marked contaminated, even for a page of a
	// contaminated conversation (marked, a side effect would ask), and is
	// UserApproved: outside the domains of a rule whose Outside is confirm
	// (a domain the user allowed this time), it gets artifact.fetch's
	// built-in level, auto, rather than confirm. Only this call is so: the
	// policy of every other tool, and of a call the model makes, is
	// unchanged. A rule that forbids, inside or outside its domains, still
	// refuses; a rule at confirm still asks.
	invocation := command.Invocation{Conversation: session.conversation, UserApproved: true}
	result, err := service.deps.Fetch.Execute(ctx, invocation, args)
	if err != nil {
		return fetchError(errcode.ArtifactFetchUnavailable)
	}
	return fetchAnswer(result)
}

// ApproveDomain is the user's answer about host, for a page's opening:
// ApprovalOnce allows its domain for this opening; ApprovalAlways saves an
// allow rule of the user on artifact.fetch bounded by the domain, in the
// user's settings (the defaults Settings › Permissions shows). Only a page
// of clean origin may save one: for any other it is
// artifact.fetch_refused, and nothing is allowed; a host the user's rules
// forbid is artifact.fetch_forbidden. A domain that is a public suffix is
// permissions.domain_public_suffix.
func (service *ArtifactService) ApproveDomain(_ context.Context, sessionID, host, scope string) error {
	session, ok := service.session(sessionID)
	if !ok {
		return fail(errcode.New(errcode.ArtifactNotFound))
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return fail(errcode.New(errcode.ArtifactFetchInvalidURL))
	}
	domain := domainOf(host)
	switch scope {
	case ApprovalOnce:
		service.mu.Lock()
		session.once[domain] = true
		service.mu.Unlock()
		return nil
	case ApprovalAlways:
		if session.origin != OriginClean {
			return fail(errcode.New(errcode.ArtifactFetchRefused))
		}
		// A rule that forbids the host is never turned into one that
		// allows it: the viewer does not ask about it.
		if service.fetchRules().LevelOf(artifacttool.FetchName, &ports.Targets{Domains: []string{host}}).Level == ports.LevelForbidden {
			return fail(errcode.New(errcode.ArtifactFetchForbidden))
		}
		return service.changeRule(func(rule *ports.PermissionRule) {
			allowDomain(rule, domain)
		})
	default:
		return fail(fmt.Errorf("artifacts: unknown approval %q", scope))
	}
}

// Domains are the domains a page's opening may read from: those the user's
// rules on artifact.fetch allow, for a page of clean origin, then those
// allowed this time, each once, in alphabetical order within each.
func (service *ArtifactService) Domains(_ context.Context, sessionID string) ([]ArtifactDomain, error) {
	session, ok := service.session(sessionID)
	if !ok {
		return nil, fail(errcode.New(errcode.ArtifactNotFound))
	}
	domains := []ArtifactDomain{}
	var byRule []string
	if session.origin == OriginClean {
		byRule = ruleDomains(service.fetchRules())
		for _, domain := range byRule {
			domains = append(domains, ArtifactDomain{Domain: domain, Scope: DomainByRule})
		}
	}
	service.mu.Lock()
	once := make([]string, 0, len(session.once))
	for domain := range session.once {
		if !slices.Contains(byRule, domain) {
			once = append(once, domain)
		}
	}
	service.mu.Unlock()
	slices.Sort(once)
	for _, domain := range once {
		domains = append(domains, ArtifactDomain{Domain: domain, Scope: DomainThisTime})
	}
	return domains, nil
}

// RevokeDomain forgets domain for a page's opening: this opening's
// approval, and the domain in the user's rule on artifact.fetch, the same
// as removing it in Settings › Permissions (a rule left with no domain is
// removed). The next request to it asks again.
func (service *ArtifactService) RevokeDomain(_ context.Context, sessionID, domain string) error {
	session, ok := service.session(sessionID)
	if !ok {
		return fail(errcode.New(errcode.ArtifactNotFound))
	}
	domain = strings.ToLower(strings.TrimSpace(domain))
	service.mu.Lock()
	delete(session.once, domain)
	service.mu.Unlock()
	rules := service.currentRules()
	index := slices.IndexFunc(rules, func(rule ports.PermissionRule) bool { return rule.Pattern == artifacttool.FetchName })
	if index < 0 || rules[index].Constraints == nil || !slices.Contains(rules[index].Constraints.Domains, domain) {
		return nil
	}
	return service.changeRule(func(rule *ports.PermissionRule) {
		rule.Constraints.Domains = slices.DeleteFunc(rule.Constraints.Domains, func(kept string) bool { return kept == domain })
	})
}

// changeRule changes the user's rule on artifact.fetch (an allow rule
// with no constraint when there is none) and saves the user's settings: a
// rule left bounding nothing is removed. The rules are checked as
// Settings › Permissions checks them.
func (service *ArtifactService) changeRule(change func(*ports.PermissionRule)) error {
	if service.deps.SettingsStore == nil {
		return fail(errors.New("artifacts: no settings store"))
	}
	service.rulesMu.Lock()
	defer service.rulesMu.Unlock()
	settings := service.deps.SettingsStore.Current()
	rules := ports.ClonePermissions(settings.Permissions)
	index := slices.IndexFunc(rules, func(rule ports.PermissionRule) bool { return rule.Pattern == artifacttool.FetchName })
	if index < 0 {
		rules = append(rules, ports.PermissionRule{Pattern: artifacttool.FetchName, Level: ports.LevelAuto})
		index = len(rules) - 1
	}
	change(&rules[index])
	if rules[index].Constraints.Empty() {
		rules = slices.Delete(rules, index, index+1)
	}
	if _, err := policy.New(rules); err != nil {
		return fail(policy.RuleError(err, artifacttool.FetchName))
	}
	settings.Permissions = rules
	if err := service.deps.SettingsStore.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	return nil
}

// allowDomain makes rule allow domain: at level auto, bounded by its
// domains with domain among them. A rule that bounded no domain is a
// different rule from then on: its other kinds do not apply to
// artifact.fetch, which declares domains only.
func allowDomain(rule *ports.PermissionRule, domain string) {
	if rule.Level != ports.LevelAuto || rule.Constraints == nil || len(rule.Constraints.Domains) == 0 {
		rule.Level = ports.LevelAuto
		rule.Constraints = &ports.Constraints{Outside: ports.LevelConfirm}
	}
	if !slices.Contains(rule.Constraints.Domains, domain) {
		rule.Constraints.Domains = append(rule.Constraints.Domains, domain)
	}
}

// fetchRules are the user's rules as the core reads artifact.fetch's
// level: theirs, with the module's built-in ones. Unreadable, none: every
// domain asks.
func (service *ArtifactService) fetchRules() *policy.Policy {
	rules, err := policy.WithDefaults(service.currentRules(), artifacttool.Defaults()...)
	if err != nil {
		return nil
	}
	return rules
}

// currentRules are the user's permission rules.
func (service *ArtifactService) currentRules() []ports.PermissionRule {
	switch {
	case service.deps.SettingsStore != nil:
		return service.deps.SettingsStore.Current().Permissions
	case service.deps.Settings != nil:
		return service.deps.Settings().Permissions
	}
	return nil
}

// allowedByRule tells whether match, the level of a request, comes from a
// rule of the user that allows it within its domains: artifact.fetch's
// built-in level, or a rule that bounds nothing, never counts.
func allowedByRule(rules *policy.Policy, match policy.Match) bool {
	if match.Level != ports.LevelAuto || match.Outside || !rules.Constrained(artifacttool.FetchName) {
		return false
	}
	bounds, ok := rules.GrantBounds(artifacttool.FetchName)
	return ok && bounds != nil && len(bounds.Domains) > 0
}

// ruleDomains are the domains the user's rule on artifact.fetch allows,
// sorted: none unless it is an allow rule bounded by domains.
func ruleDomains(rules *policy.Policy) []string {
	if rules.Level(artifacttool.FetchName).Level != ports.LevelAuto {
		return nil
	}
	bounds, ok := rules.GrantBounds(artifacttool.FetchName)
	if !ok || bounds == nil {
		return nil
	}
	domains := slices.Clone(bounds.Domains)
	slices.Sort(domains)
	return slices.Compact(domains)
}

// domainOf is the domain an answer about host approves: its registrable
// domain, or the host itself when it has none (a public suffix, which no
// rule may then name).
func domainOf(host string) string {
	domain, err := policy.RegistrableDomain(host)
	if err != nil {
		return host
	}
	return domain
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
