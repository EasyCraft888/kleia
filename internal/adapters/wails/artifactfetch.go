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
// in ASCII (punycode for an internationalised name); Domain is its
// registrable domain, absent for a host that has none (a public suffix
// such as github.io); Always: "don't ask again" is offered for Domain.
type ArtifactFetchResult struct {
	OK          bool   `json:"ok"`
	Status      int    `json:"status,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Body        string `json:"body,omitempty"`
	Encoding    string `json:"encoding,omitempty"`
	Error       string `json:"error,omitempty"`
	Ask         string `json:"ask,omitempty"`
	Domain      string `json:"domain,omitempty"`
	Always      bool   `json:"always,omitempty"`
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
// within FetchesPerSession requests. The rules artifact.fetch resolves
// under in the page's conversation (ArtifactDeps.Policy) are read first:
// one that forbids the host refuses it with artifact.fetch_forbidden,
// without asking. A host is then read when this opening allowed its
// domain, or, for a page of clean origin, when a rule bounded by domains
// allows it; otherwise it is artifact.fetch_refused, naming the host and
// its domain to ask the user about, and whether "don't ask again" is
// offered, and nothing is sent.
func (service *ArtifactService) Fetch(ctx context.Context, sessionID, address string) ArtifactFetchResult {
	session, ok := service.session(sessionID)
	if !ok {
		return fetchError(errcode.ArtifactFetchUnavailable)
	}
	parsed, err := artifacttool.ParseFetchURL(address)
	if err != nil {
		return fetchError(fetchCode(err))
	}
	host := parsed.Hostname() // ASCII, punycode for an internationalised name
	rules, err := service.rules(ctx, session)
	if err != nil {
		return fetchError(errcode.ArtifactFetchUnavailable)
	}
	match := rules.LevelOf(artifacttool.FetchName, &ports.Targets{Domains: []string{host}})
	if match.Level == ports.LevelForbidden {
		return fetchError(errcode.ArtifactFetchForbidden)
	}
	domain, registrable := domainOf(host)
	service.mu.Lock()
	allowed := session.once[domain]
	service.mu.Unlock()
	if !allowed && (session.origin != OriginClean || !allowedByRule(rules, match)) {
		result := fetchError(errcode.ArtifactFetchRefused)
		result.Ask = host
		if registrable {
			result.Domain = domain
			result.Always = session.origin == OriginClean && alwaysOffered(rules)
		}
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
	// UserApproved: where the rules would confirm it, from whatever rule,
	// inside or outside its domains, it runs. Only this call is so: the
	// policy of every other tool, and of a call the model makes, is
	// unchanged. A rule that forbids, inside or outside its domains, still
	// refuses.
	invocation := command.Invocation{Conversation: session.conversation, UserApproved: true}
	result, err := service.deps.Fetch.Execute(ctx, invocation, args)
	if err != nil {
		return fetchError(errcode.ArtifactFetchUnavailable)
	}
	return fetchAnswer(result)
}

// ApproveDomain is the user's answer about host, for a page's opening:
// ApprovalOnce allows its domain for this opening; ApprovalAlways adds the
// domain to the user's allow rule on artifact.fetch, or saves one, in the
// user's settings (the defaults Settings › Permissions shows). "Always" is
// refused with artifact.fetch_refused for a page that is not of clean
// origin, and when the rule artifact.fetch resolves under in the page's
// conversation is not automatic (confirm or forbidden, a catch-all
// included): it never loosens a rule. A host the rules forbid is
// artifact.fetch_forbidden; a host with no registrable domain is
// permissions.domain_public_suffix, one that is no host name
// artifact.fetch_invalid_url.
func (service *ArtifactService) ApproveDomain(ctx context.Context, sessionID, host, scope string) error {
	session, ok := service.session(sessionID)
	if !ok {
		return fail(errcode.New(errcode.ArtifactNotFound))
	}
	host, err := policy.ASCIIHost(host)
	if err != nil || host == "" {
		return fail(errcode.Wrap(errcode.ArtifactFetchInvalidURL, err))
	}
	switch scope {
	case ApprovalOnce:
		domain, _ := domainOf(host)
		service.mu.Lock()
		session.once[domain] = true
		service.mu.Unlock()
		return nil
	case ApprovalAlways:
		return service.approveAlways(ctx, session, host)
	default:
		return fail(fmt.Errorf("artifacts: unknown approval %q", scope))
	}
}

// approveAlways is "don't ask again" about host: the checks ApproveDomain
// lists, then the domain added to the user's rule.
func (service *ArtifactService) approveAlways(ctx context.Context, session *pageSession, host string) error {
	if session.origin != OriginClean {
		return fail(errcode.New(errcode.ArtifactFetchRefused))
	}
	domain, err := policy.RegistrableDomain(host)
	if err != nil {
		return fail(err)
	}
	rules, err := service.rules(ctx, session)
	if err != nil {
		return fail(err)
	}
	// A rule that forbids the host is never turned into one that allows
	// it: the viewer does not ask about it.
	if rules.LevelOf(artifacttool.FetchName, &ports.Targets{Domains: []string{host}}).Level == ports.LevelForbidden {
		return fail(errcode.New(errcode.ArtifactFetchForbidden))
	}
	if !alwaysOffered(rules) {
		return fail(errcode.New(errcode.ArtifactFetchRefused))
	}
	return service.updateRules(func(rules []ports.PermissionRule) ([]ports.PermissionRule, error) {
		return allowDomain(rules, domain)
	})
}

// Domains are the domains a page's opening may read from: those the rules
// artifact.fetch resolves under in the page's conversation allow, for a
// page of clean origin, then those allowed this time, each once, in
// alphabetical order within each.
func (service *ArtifactService) Domains(ctx context.Context, sessionID string) ([]ArtifactDomain, error) {
	session, ok := service.session(sessionID)
	if !ok {
		return nil, fail(errcode.New(errcode.ArtifactNotFound))
	}
	domains := []ArtifactDomain{}
	var byRule []string
	if session.origin == OriginClean {
		if rules, err := service.rules(ctx, session); err == nil {
			byRule = ruleDomains(rules)
		}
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
	if ascii, err := policy.ASCIIHost(domain); err == nil {
		domain = ascii
	}
	service.mu.Lock()
	delete(session.once, domain)
	service.mu.Unlock()
	if service.deps.SettingsStore == nil {
		return nil
	}
	return service.updateRules(func(rules []ports.PermissionRule) ([]ports.PermissionRule, error) {
		index := slices.IndexFunc(rules, func(rule ports.PermissionRule) bool { return rule.Pattern == artifacttool.FetchName })
		if index < 0 || rules[index].Constraints == nil || !slices.Contains(rules[index].Constraints.Domains, domain) {
			return nil, errNoChange
		}
		constraints := rules[index].Constraints
		constraints.Domains = slices.DeleteFunc(constraints.Domains, func(kept string) bool { return kept == domain })
		if constraints.Empty() {
			rules = slices.Delete(rules, index, index+1)
		}
		return rules, nil
	})
}

// updateRules changes the user's permission rules by change and saves the
// user's settings, read and written under the lock of every save
// (SettingsUpdater). The rules are checked as Settings › Permissions
// checks them.
func (service *ArtifactService) updateRules(change func([]ports.PermissionRule) ([]ports.PermissionRule, error)) error {
	if service.deps.SettingsStore == nil {
		return fail(errors.New("artifacts: no settings store"))
	}
	err := service.deps.SettingsStore.Update(func(settings *ports.Settings) error {
		// The change reads the rules as saved under the lock: never a copy
		// read before it.
		rules, err := change(ports.ClonePermissions(settings.Permissions))
		if err != nil {
			return err
		}
		if _, err := policy.New(rules); err != nil {
			return policy.RuleError(err, artifacttool.FetchName)
		}
		settings.Permissions = rules
		return nil
	})
	if err != nil && !errors.Is(err, errNoChange) {
		return fail(err)
	}
	return nil
}

// errNoChange tells updateRules a change found nothing to change: nothing
// is saved, and that is no failure.
var errNoChange = errors.New("artifacts: nothing to change")

// allowDomain adds domain to the user's allow rule on artifact.fetch: the
// domains of its own rule, which must be automatic, its Outside kept; with
// none, a new automatic rule bounded by the domain, whose Outside is that
// of the user's catch-all rule it then takes over from (a wildcard such
// as artifact.* or *, which must be automatic too), confirm otherwise. A
// rule of the user that is not automatic is never changed into one that
// is: artifact.fetch_refused.
func allowDomain(rules []ports.PermissionRule, domain string) ([]ports.PermissionRule, error) {
	refused := fmt.Errorf("artifacts: %w", errcode.New(errcode.ArtifactFetchRefused))
	index := slices.IndexFunc(rules, func(rule ports.PermissionRule) bool { return rule.Pattern == artifacttool.FetchName })
	if index < 0 {
		user, err := policy.New(rules)
		if err != nil {
			return nil, fmt.Errorf("artifacts: %w", policy.RuleError(err, artifacttool.FetchName))
		}
		created := ports.PermissionRule{Pattern: artifacttool.FetchName, Level: ports.LevelAuto, Constraints: &ports.Constraints{Outside: ports.LevelConfirm}}
		pattern := user.Level(artifacttool.FetchName).Pattern
		if index := slices.IndexFunc(rules, func(rule ports.PermissionRule) bool { return rule.Pattern == pattern }); pattern != "" {
			if index < 0 {
				return nil, refused
			}
			wildcard := rules[index]
			if wildcard.Level != ports.LevelAuto {
				return nil, refused
			}
			if bounds := wildcard.Constraints; bounds != nil {
				created.Constraints = &ports.Constraints{Domains: slices.Clone(bounds.Domains), Outside: bounds.Outside}
			}
		}
		rules = append(rules, created)
		index = len(rules) - 1
	}
	rule := &rules[index]
	if rule.Level != ports.LevelAuto {
		return nil, refused
	}
	if rule.Constraints == nil {
		rule.Constraints = &ports.Constraints{Outside: ports.LevelConfirm}
	}
	if slices.Contains(rule.Constraints.Domains, domain) {
		return nil, errNoChange
	}
	rule.Constraints.Domains = append(rule.Constraints.Domains, domain)
	return rules, nil
}

// rules are the rules artifact.fetch resolves under in the page's
// conversation, the core's own (ArtifactDeps.Policy): the user's within the
// conversation's. Without Policy, none: every domain asks.
func (service *ArtifactService) rules(ctx context.Context, session *pageSession) (*policy.Policy, error) {
	if service.deps.Policy == nil {
		return nil, nil
	}
	rules, err := service.deps.Policy(ctx, session.conversation)
	if err != nil {
		return nil, fmt.Errorf("artifacts: %w", err)
	}
	return rules, nil
}

// alwaysOffered tells whether "don't ask again" may be offered under
// rules: the rule artifact.fetch resolves under is automatic. One that
// confirms or forbids, the conversation's or a catch-all included, is
// never loosened from the viewer.
func alwaysOffered(rules *policy.Policy) bool {
	return rules != nil && rules.Level(artifacttool.FetchName).Level == ports.LevelAuto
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

// ruleDomains are the domains the rules on artifact.fetch allow, sorted:
// none unless it is an allow rule bounded by domains.
func ruleDomains(rules *policy.Policy) []string {
	if rules == nil || rules.Level(artifacttool.FetchName).Level != ports.LevelAuto {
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

// domainOf is the domain an answer about host, in ASCII, approves: its
// registrable domain, or the host itself when it has none (a public
// suffix, which no rule may name: registrable is then false).
func domainOf(host string) (domain string, registrable bool) {
	domain, err := policy.RegistrableDomain(host)
	if err != nil {
		return host, false
	}
	return domain, true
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
