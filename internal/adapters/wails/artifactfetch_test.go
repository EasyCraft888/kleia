package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	artifacttool "github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/ports"
)

// pageRecords is an ArtifactStore holding one record, or failing.
type pageRecords struct {
	record  ports.Artifact
	failing bool
}

func (records *pageRecords) SaveArtifact(context.Context, ports.Artifact) error   { return nil }
func (records *pageRecords) UpdateArtifact(context.Context, ports.Artifact) error { return nil }
func (records *pageRecords) Artifact(context.Context, string) (ports.Artifact, error) {
	return records.record, nil
}

func (records *pageRecords) ArtifactByPath(_ context.Context, path string) (ports.Artifact, error) {
	if records.failing {
		return ports.Artifact{}, errors.New("disk error")
	}
	if records.record.Path != path {
		return ports.Artifact{}, ports.ErrArtifactNotFound
	}
	return records.record, nil
}

// ruleStore is a SettingsStore and a SettingsUpdater in memory; failing,
// it saves nothing.
type ruleStore struct {
	mu       sync.Mutex
	settings ports.Settings
	failing  bool
}

func (store *ruleStore) Current() ports.Settings {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.settings.Clone()
}

func (store *ruleStore) Save(settings ports.Settings) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.failing {
		return errors.New("disk full")
	}
	store.settings = settings.Clone()
	return nil
}

func (store *ruleStore) Update(change func(*ports.Settings) error) error {
	settings := store.Current()
	if err := change(&settings); err != nil {
		return err
	}
	return store.Save(settings)
}

// pageFetcher answers every request with result, and keeps the calls.
type pageFetcher struct {
	result      command.Result
	err         error
	invocations []command.Invocation
}

func (fetcher *pageFetcher) Execute(_ context.Context, invocation command.Invocation, _ json.RawMessage) (command.Result, error) {
	fetcher.invocations = append(fetcher.invocations, invocation)
	return fetcher.result, fetcher.err
}

type fetchFixture struct {
	*artifactFixture
	records *pageRecords
	store   *ruleStore
	fetcher *pageFetcher
	page    string
	// conversations are the conversations' own rules, as the core reads
	// them (ports.ConversationPermissions).
	conversations map[ports.ConversationID][]ports.PermissionRule
}

// policyFor is the policy of a conversation as command.Core.PolicyFor
// builds it: the user's rules with artifact.fetch's built-in one, within
// the conversation's own rules.
func (fixture *fetchFixture) policyFor(_ context.Context, conversation ports.ConversationID) (*policy.Policy, error) {
	ceiling, err := policy.WithDefaults(fixture.store.Current().Permissions, artifacttool.Defaults()...)
	if err != nil {
		return nil, err
	}
	own, ok := fixture.conversations[conversation]
	if !ok {
		return ceiling, nil
	}
	return ceiling.Within(own)
}

// newFetchFixture is the viewer's service with page.html recorded as Kleia
// wrote it, in the conversation c1, contaminated or not.
func newFetchFixture(t *testing.T, contaminated bool) *fetchFixture {
	t.Helper()
	base := newArtifactFixture(t)
	page := filepath.Join(base.artifacts, "page.html")
	fixture := &fetchFixture{
		artifactFixture: base,
		records: &pageRecords{record: ports.Artifact{
			ID: "a1", Path: page, Kind: ports.ArtifactPage, Conversation: "c1",
			Hash: artifact.Hash([]byte("<p>one</p>")), Contaminated: contaminated,
		}},
		store:   &ruleStore{settings: ports.Settings{AllowedFolders: []string{base.allowed}, ArtifactsFolder: base.artifacts}},
		fetcher: &pageFetcher{},
		page:    page,
	}
	fixture.service = wails.NewArtifactService(wails.ArtifactDeps{
		Settings:      fixture.store.Current,
		SettingsStore: fixture.store,
		Policy:        fixture.policyFor,
		Protected:     base.app.Protected(),
		Records:       fixture.records,
		Fetch:         fixture.fetcher,
	})
	return fixture
}

func (fixture *fetchFixture) open(t *testing.T) wails.ArtifactSession {
	t.Helper()
	session, err := fixture.service.OpenSession(context.Background(), fixture.page)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

// fetchRule is the user's saved rule on artifact.fetch, if any.
func (fixture *fetchFixture) fetchRule() (ports.PermissionRule, bool) {
	for _, rule := range fixture.store.settings.Permissions {
		if rule.Pattern == "artifact.fetch" {
			return rule, true
		}
	}
	return ports.PermissionRule{}, false
}

func success(data string) command.Result {
	return command.Result{Status: command.StatusSuccess, Output: command.Output{Data: json.RawMessage(data)}}
}

func TestAPageRequestRunsInItsConversationApprovedByTheUserNeverMarkedContaminated(t *testing.T) {
	ctx := context.Background()
	fixture := newFetchFixture(t, true)
	session := fixture.open(t)
	if session.Name != "page.html" || session.Origin != wails.OriginContaminated {
		t.Fatalf("session %+v", session)
	}
	fixture.fetcher.result = success(`{"status":200,"contentType":"image/png","body":"iVBO","encoding":"base64"}`)
	if err := fixture.service.ApproveDomain(ctx, session.ID, " Data.Example.com ", wails.ApprovalOnce); err != nil {
		t.Fatal(err)
	}
	// "This time" holds for the domain: another host of it is read.
	got := fixture.service.Fetch(ctx, session.ID, "https://cdn.example.com/logo.png")
	want := wails.ArtifactFetchResult{OK: true, Status: 200, ContentType: "image/png", Body: "iVBO", Encoding: "base64"}
	if got != want {
		t.Errorf("result %+v", got)
	}
	if len(fixture.fetcher.invocations) != 1 || fixture.fetcher.invocations[0].Conversation != "c1" ||
		fixture.fetcher.invocations[0].Contaminated || !fixture.fetcher.invocations[0].UserApproved {
		t.Errorf("invocations %+v", fixture.fetcher.invocations)
	}
	domains, err := fixture.service.Domains(ctx, session.ID)
	if err != nil || !slices.Equal(domains, []wails.ArtifactDomain{{Domain: "example.com", Scope: wails.DomainThisTime}}) {
		t.Errorf("domains %+v, %v", domains, err)
	}
}

func TestTheCommandsOutcomesAreTheCodesThePageReceives(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		result command.Result
		err    error
		want   errcode.Code
	}{
		{command.Result{Status: command.StatusForbidden}, nil, errcode.ArtifactFetchForbidden},
		{command.Result{Status: command.StatusRejected}, nil, errcode.ArtifactFetchRefused},
		{command.Result{Status: command.StatusTimeout}, nil, errcode.ArtifactFetchTimeout},
		{command.Result{Status: command.StatusFailed, Error: errcode.New(errcode.ArtifactFetchTooLarge)}, nil, errcode.ArtifactFetchTooLarge},
		{command.Result{Status: command.StatusFailed, Error: errcode.New(errcode.FilesNotFound)}, nil, errcode.ArtifactFetchUnavailable},
		{command.Result{Status: command.StatusFailed}, nil, errcode.ArtifactFetchUnavailable},
		{success(`not json`), nil, errcode.ArtifactFetchUnavailable},
		{command.Result{}, errors.New("journal down"), errcode.ArtifactFetchUnavailable},
	}
	for _, testCase := range cases {
		fixture := newFetchFixture(t, false)
		session := fixture.open(t)
		fixture.fetcher.result, fixture.fetcher.err = testCase.result, testCase.err
		if err := fixture.service.ApproveDomain(ctx, session.ID, "data.example.com", wails.ApprovalOnce); err != nil {
			t.Fatal(err)
		}
		if got := fixture.service.Fetch(ctx, session.ID, "https://data.example.com/"); got.OK || got.Error != string(testCase.want) {
			t.Errorf("%+v: %+v, want %s", testCase.result, got, testCase.want)
		}
	}
}

func TestARequestIsRefusedBeforeAnythingRuns(t *testing.T) {
	ctx := context.Background()
	fixture := newFetchFixture(t, false)
	session := fixture.open(t)
	if got := fixture.service.Fetch(ctx, "unknown", "https://data.example.com/"); got.Error != string(errcode.ArtifactFetchUnavailable) {
		t.Errorf("unknown session: %+v", got)
	}
	if got := fixture.service.Fetch(ctx, session.ID, "http://192.168.1.1/"); got.Error != string(errcode.ArtifactFetchBlocked) || got.Ask != "" {
		t.Errorf("private address: %+v", got)
	}
	if got := fixture.service.Fetch(ctx, session.ID, "javascript:alert(1)"); got.Error != string(errcode.ArtifactFetchInvalidURL) {
		t.Errorf("javascript: %+v", got)
	}
	got := fixture.service.Fetch(ctx, session.ID, "https://DATA.example.com/")
	if got.Error != string(errcode.ArtifactFetchRefused) || got.Ask != "data.example.com" || got.Domain != "example.com" {
		t.Errorf("not allowed: %+v", got)
	}
	if len(fixture.fetcher.invocations) != 0 {
		t.Error("a refused request ran")
	}
	// Without the Command nor a settings store, an allowed request is
	// unavailable and nothing is saved.
	bare := wails.NewArtifactService(wails.ArtifactDeps{
		Settings:  func() ports.Settings { return ports.Settings{ArtifactsFolder: fixture.artifacts} },
		Protected: fixture.app.Protected(),
	})
	opened, err := bare.OpenSession(ctx, fixture.page)
	if err != nil || opened.Origin != wails.OriginUnknown {
		t.Fatalf("session %+v, %v", opened, err)
	}
	if err := bare.ApproveDomain(ctx, opened.ID, "data.example.com", wails.ApprovalOnce); err != nil {
		t.Fatal(err)
	}
	if got := bare.Fetch(ctx, opened.ID, "https://data.example.com/"); got.Error != string(errcode.ArtifactFetchUnavailable) {
		t.Errorf("no command: %+v", got)
	}
	if err := bare.RevokeDomain(ctx, opened.ID, "example.com"); err != nil {
		t.Error(err)
	}
}

func TestDontAskAgainSavesARuleForTheDomainThatCleanPagesReadBy(t *testing.T) {
	ctx := context.Background()
	clean := newFetchFixture(t, false)
	clean.store.settings.Permissions = []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelConfirm}}
	session := clean.open(t)
	for _, host := range []string{"Data.Example.com", "api.example.com", "data.example.org"} {
		if err := clean.service.ApproveDomain(ctx, session.ID, host, wails.ApprovalAlways); err != nil {
			t.Fatal(err)
		}
	}
	rule, ok := clean.fetchRule()
	if !ok || rule.Level != ports.LevelAuto || rule.Constraints == nil ||
		!slices.Equal(rule.Constraints.Domains, []string{"example.com", "example.org"}) || rule.Constraints.Outside != ports.LevelConfirm {
		t.Fatalf("rule %+v %+v", rule, rule.Constraints)
	}
	if len(clean.store.settings.Permissions) != 2 {
		t.Errorf("the user's other rules: %+v", clean.store.settings.Permissions)
	}
	// A later opening reads by the rule, a subdomain included.
	clean.fetcher.result = success(`{"status":200,"contentType":"text/plain","body":"ok"}`)
	later := clean.open(t)
	if got := clean.service.Fetch(ctx, later.ID, "https://cdn.example.com/"); !got.OK {
		t.Errorf("by the rule: %+v", got)
	}
	if got := clean.service.Fetch(ctx, later.ID, "https://example.net/"); got.Ask != "example.net" {
		t.Errorf("outside the rule: %+v", got)
	}
	domains, err := clean.service.Domains(ctx, later.ID)
	want := []wails.ArtifactDomain{{Domain: "example.com", Scope: wails.DomainByRule}, {Domain: "example.org", Scope: wails.DomainByRule}}
	if err != nil || !slices.Equal(domains, want) {
		t.Errorf("domains %+v, %v", domains, err)
	}
	// Revoked, the domain leaves the rule; the last one removes it.
	for _, domain := range []string{"example.org", "EXAMPLE.com"} {
		if err := clean.service.RevokeDomain(ctx, later.ID, domain); err != nil {
			t.Fatal(err)
		}
	}
	if rule, ok := clean.fetchRule(); ok {
		t.Errorf("the rule is still there: %+v", rule)
	}
	if err := clean.service.RevokeDomain(ctx, later.ID, "never.example"); err != nil {
		t.Error(err)
	}

	contaminated := newFetchFixture(t, true)
	contaminated.store.settings.Permissions = []ports.PermissionRule{
		{Pattern: "artifact.fetch", Level: ports.LevelAuto, Constraints: &ports.Constraints{Domains: []string{"example.com"}, Outside: ports.LevelConfirm}},
	}
	opened := contaminated.open(t)
	err = contaminated.service.ApproveDomain(ctx, opened.ID, "data.example.org", wails.ApprovalAlways)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ArtifactFetchRefused {
		t.Errorf("a contaminated page saved a rule: %v", err)
	}
	if got := contaminated.service.Fetch(ctx, opened.ID, "https://data.example.com/"); got.Ask != "data.example.com" {
		t.Errorf("a contaminated page read by a rule: %+v", got)
	}
	if domains, err := contaminated.service.Domains(ctx, opened.ID); err != nil || len(domains) != 0 {
		t.Errorf("a contaminated page's domains: %+v, %v", domains, err)
	}
}

func TestARuleThatForbidsRefusesWithoutAsking(t *testing.T) {
	ctx := context.Background()
	fixture := newFetchFixture(t, false)
	fixture.store.settings.Permissions = []ports.PermissionRule{
		{Pattern: "artifact.fetch", Level: ports.LevelAuto, Constraints: &ports.Constraints{Domains: []string{"example.com"}, Outside: ports.LevelForbidden}},
	}
	session := fixture.open(t)
	if err := fixture.service.ApproveDomain(ctx, session.ID, "data.example.org", wails.ApprovalOnce); err != nil {
		t.Fatal(err)
	}
	if got := fixture.service.Fetch(ctx, session.ID, "https://data.example.org/"); got.Error != string(errcode.ArtifactFetchForbidden) || got.Ask != "" {
		t.Errorf("forbidden outside, allowed this time: %+v", got)
	}
	err := fixture.service.ApproveDomain(ctx, session.ID, "data.example.org", wails.ApprovalAlways)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ArtifactFetchForbidden {
		t.Errorf("a forbidden domain was allowed for good: %v", err)
	}
	if len(fixture.fetcher.invocations) != 0 {
		t.Error("a forbidden request ran")
	}
}

func TestApproveDomainRefusals(t *testing.T) {
	ctx := context.Background()
	fixture := newFetchFixture(t, false)
	if err := fixture.service.ApproveDomain(ctx, "unknown", "data.example.com", wails.ApprovalOnce); err == nil {
		t.Error("an unknown session was approved")
	}
	if _, err := fixture.service.Domains(ctx, "unknown"); err == nil {
		t.Error("an unknown session has domains")
	}
	if err := fixture.service.RevokeDomain(ctx, "unknown", "example.com"); err == nil {
		t.Error("an unknown session revoked")
	}
	session := fixture.open(t)
	if err := fixture.service.ApproveDomain(ctx, session.ID, "  ", wails.ApprovalOnce); err == nil {
		t.Error("an empty host was approved")
	}
	if err := fixture.service.ApproveDomain(ctx, session.ID, "data.example.com", "forever"); err == nil {
		t.Error("an unknown answer was approved")
	}
	err := fixture.service.ApproveDomain(ctx, session.ID, "github.io", wails.ApprovalAlways)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.PermissionsDomainPublicSuffix || coded.Params["domain"] != "github.io" {
		t.Errorf("a public suffix: %v", err)
	}
	fixture.store.failing = true
	if err := fixture.service.ApproveDomain(ctx, session.ID, "data.example.com", wails.ApprovalAlways); err == nil {
		t.Error("an unsaved approval succeeded")
	}
	if _, ok := fixture.fetchRule(); ok {
		t.Error("a rule was saved")
	}
	fixture.store.failing = false
	if err := fixture.service.ApproveDomain(ctx, session.ID, "data.example.com", wails.ApprovalAlways); err != nil {
		t.Fatal(err)
	}
	fixture.store.failing = true
	if err := fixture.service.RevokeDomain(ctx, session.ID, "example.com"); err == nil {
		t.Error("an unsaved revoke succeeded")
	}
}

func TestTheOriginOfAPage(t *testing.T) {
	ctx := context.Background()
	edited := newFetchFixture(t, false)
	edited.records.record.Hash = "another"
	if session := edited.open(t); session.Origin != wails.OriginUnknown {
		t.Errorf("edited outside Kleia: %+v", session)
	}
	unreadable := newFetchFixture(t, false)
	unreadable.records.failing = true
	if session := unreadable.open(t); session.Origin != wails.OriginUnknown {
		t.Errorf("unreadable record: %+v", session)
	}
	fixture := newFetchFixture(t, false)
	if session := fixture.open(t); session.Origin != wails.OriginClean {
		t.Errorf("clean: %+v", session)
	}
	for _, path := range []string{filepath.Join(fixture.artifacts, "gone.html"), filepath.Join(fixture.allowed, "budget.xlsx"), filepath.Join(fixture.outside, "leak.html")} {
		if _, err := fixture.service.OpenSession(ctx, path); err == nil {
			t.Errorf("%s was opened", path)
		}
	}
}

func TestAnOpeningMakesFiftyRequestsAndTheOldestOpeningsGo(t *testing.T) {
	ctx := context.Background()
	fixture := newFetchFixture(t, false)
	fixture.fetcher.result = success(`{"status":200,"contentType":"text/plain","body":"ok"}`)
	first := fixture.open(t)
	if err := fixture.service.ApproveDomain(ctx, first.ID, "data.example.com", wails.ApprovalOnce); err != nil {
		t.Fatal(err)
	}
	for range wails.FetchesPerSession {
		if got := fixture.service.Fetch(ctx, first.ID, "https://data.example.com/"); !got.OK {
			t.Fatalf("request: %+v", got)
		}
	}
	if got := fixture.service.Fetch(ctx, first.ID, "https://data.example.com/"); got.Error != string(errcode.ArtifactFetchLimit) {
		t.Errorf("over the cap: %+v", got)
	}
	for range 64 {
		fixture.open(t)
	}
	if err := fixture.service.ApproveDomain(ctx, first.ID, "data.example.com", wails.ApprovalOnce); err == nil {
		t.Error("the oldest opening is still kept")
	}
}

// "Don't ask again" only adds a domain to an automatic rule: a rule that
// confirms, the tool's own or a catch-all, is never loosened, and the
// viewer is told it is not offered.
func TestDontAskAgainNeverLoosensARule(t *testing.T) {
	ctx := context.Background()
	strict := ports.PermissionRule{Pattern: "artifact.fetch", Level: ports.LevelConfirm,
		Constraints: &ports.Constraints{Domains: []string{"a.com"}, Outside: ports.LevelForbidden}}
	cases := map[string][]ports.PermissionRule{
		"a rule at confirm, forbidden outside": {strict},
		"a catch-all at confirm":               {{Pattern: "*", Level: ports.LevelConfirm}},
		"artifact.* at confirm":                {{Pattern: "artifact.*", Level: ports.LevelConfirm}},
	}
	for name, rules := range cases {
		fixture := newFetchFixture(t, false)
		fixture.store.settings.Permissions = ports.ClonePermissions(rules)
		session := fixture.open(t)
		got := fixture.service.Fetch(ctx, session.ID, "https://data.a.com/")
		if got.Error != string(errcode.ArtifactFetchRefused) || got.Ask != "data.a.com" || got.Domain != "a.com" || got.Always {
			t.Errorf("%s: %+v", name, got)
		}
		err := fixture.service.ApproveDomain(ctx, session.ID, "data.a.com", wails.ApprovalAlways)
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ArtifactFetchRefused {
			t.Errorf("%s: approved for good: %v", name, err)
		}
		if saved := fixture.store.Current().Permissions; !slices.EqualFunc(saved, rules, samePermission) {
			t.Errorf("%s: the rules became %+v", name, saved)
		}
	}
	// An automatic rule gets the domain, its Outside kept.
	fixture := newFetchFixture(t, false)
	fixture.store.settings.Permissions = []ports.PermissionRule{{Pattern: "artifact.fetch", Level: ports.LevelAuto,
		Constraints: &ports.Constraints{Domains: []string{"a.com"}, Folders: []string{fixture.allowed}, Outside: ports.LevelForbidden}}}
	session := fixture.open(t)
	if err := fixture.service.ApproveDomain(ctx, session.ID, "a.com", wails.ApprovalAlways); err != nil {
		t.Fatal(err)
	}
	if rule, _ := fixture.fetchRule(); rule.Constraints.Outside != ports.LevelForbidden || !slices.Equal(rule.Constraints.Domains, []string{"a.com"}) {
		t.Errorf("an automatic rule: %+v", rule.Constraints)
	}
	// Under an automatic catch-all, a rule of its own, bounded as the
	// catch-all is, then by the domain.
	wildcard := newFetchFixture(t, false)
	wildcard.store.settings.Permissions = []ports.PermissionRule{{Pattern: "artifact.*", Level: ports.LevelAuto,
		Constraints: &ports.Constraints{Domains: []string{"a.com"}, Outside: ports.LevelForbidden}}}
	opened := wildcard.open(t)
	if got := wildcard.service.Fetch(ctx, opened.ID, "https://b.com/"); got.Error != string(errcode.ArtifactFetchForbidden) {
		t.Errorf("outside the catch-all: %+v", got)
	}
	if err := wildcard.service.ApproveDomain(ctx, opened.ID, "b.com", wails.ApprovalAlways); code(err) != errcode.ArtifactFetchForbidden {
		t.Errorf("outside the catch-all, approved: %v", err)
	}
	everything := newFetchFixture(t, false)
	everything.store.settings.Permissions = []ports.PermissionRule{{Pattern: "*", Level: ports.LevelAuto}}
	opened = everything.open(t)
	if got := everything.service.Fetch(ctx, opened.ID, "https://b.com/"); !got.Always {
		t.Errorf("under an automatic catch-all: %+v", got)
	}
	if err := everything.service.ApproveDomain(ctx, opened.ID, "b.com", wails.ApprovalAlways); err != nil {
		t.Fatal(err)
	}
	if rule, _ := everything.fetchRule(); rule.Level != ports.LevelAuto || rule.Constraints.Outside != ports.LevelConfirm ||
		!slices.Equal(rule.Constraints.Domains, []string{"b.com"}) || len(everything.store.Current().Permissions) != 2 {
		t.Errorf("under an automatic catch-all: %+v", everything.store.Current().Permissions)
	}
}

func samePermission(left, right ports.PermissionRule) bool {
	if left.Pattern != right.Pattern || left.Level != right.Level || (left.Constraints == nil) != (right.Constraints == nil) {
		return false
	}
	return left.Constraints == nil || slices.Equal(left.Constraints.Domains, right.Constraints.Domains) && left.Constraints.Outside == right.Constraints.Outside
}

// The viewer decides on the rules the core resolves the call under: the
// user's within the page's conversation's.
func TestThePageReadsByItsConversationsRules(t *testing.T) {
	ctx := context.Background()
	allowed := []ports.PermissionRule{{Pattern: "artifact.fetch", Level: ports.LevelAuto,
		Constraints: &ports.Constraints{Domains: []string{"example.com"}, Outside: ports.LevelConfirm}}}
	confirming := newFetchFixture(t, false)
	confirming.store.settings.Permissions = allowed
	confirming.conversations = map[ports.ConversationID][]ports.PermissionRule{"c1": {{Pattern: "artifact.fetch", Level: ports.LevelConfirm}}}
	session := confirming.open(t)
	if got := confirming.service.Fetch(ctx, session.ID, "https://data.example.com/"); got.Ask != "data.example.com" || got.Always {
		t.Errorf("a conversation at confirm: %+v", got)
	}
	if domains, err := confirming.service.Domains(ctx, session.ID); err != nil || len(domains) != 0 {
		t.Errorf("a conversation at confirm: %+v, %v", domains, err)
	}
	if err := confirming.service.ApproveDomain(ctx, session.ID, "data.example.com", wails.ApprovalAlways); code(err) != errcode.ArtifactFetchRefused {
		t.Errorf("a conversation at confirm, approved for good: %v", err)
	}
	forbidding := newFetchFixture(t, false)
	forbidding.store.settings.Permissions = allowed
	forbidding.conversations = map[ports.ConversationID][]ports.PermissionRule{"c1": {{Pattern: "artifact.fetch", Level: ports.LevelForbidden}}}
	session = forbidding.open(t)
	if got := forbidding.service.Fetch(ctx, session.ID, "https://data.example.com/"); got.Error != string(errcode.ArtifactFetchForbidden) {
		t.Errorf("a conversation that forbids: %+v", got)
	}
	failing := newFetchFixture(t, false)
	failing.service = wails.NewArtifactService(wails.ArtifactDeps{
		Settings: failing.store.Current, SettingsStore: failing.store, Protected: failing.app.Protected(), Records: failing.records, Fetch: failing.fetcher,
		Policy: func(context.Context, ports.ConversationID) (*policy.Policy, error) {
			return nil, errors.New("disk error")
		},
	})
	session = failing.open(t)
	if got := failing.service.Fetch(ctx, session.ID, "https://data.example.com/"); got.Error != string(errcode.ArtifactFetchUnavailable) {
		t.Errorf("unreadable rules: %+v", got)
	}
	if err := failing.service.ApproveDomain(ctx, session.ID, "data.example.com", wails.ApprovalAlways); err == nil {
		t.Error("unreadable rules, approved for good")
	}
}

// A host with no registrable domain is never offered "don't ask again";
// an internationalised one is asked about, and saved, in punycode.
func TestPublicSuffixAndInternationalisedHosts(t *testing.T) {
	ctx := context.Background()
	fixture := newFetchFixture(t, false)
	session := fixture.open(t)
	if got := fixture.service.Fetch(ctx, session.ID, "https://github.io/"); got.Ask != "github.io" || got.Domain != "" || got.Always {
		t.Errorf("a public suffix: %+v", got)
	}
	got := fixture.service.Fetch(ctx, session.ID, "https://data.evil.公司.cn/")
	if got.Ask != "data.evil.xn--55qx5d.cn" || got.Domain != "evil.xn--55qx5d.cn" || !got.Always {
		t.Errorf("an internationalised host: %+v", got)
	}
	if got := fixture.service.Fetch(ctx, session.ID, "https://аpple.com/"); got.Ask != "xn--pple-43d.com" {
		t.Errorf("a Cyrillic lookalike: %+v", got)
	}
	if got := fixture.service.Fetch(ctx, session.ID, "https://a\u200db.com/"); got.Error != string(errcode.ArtifactFetchInvalidURL) {
		t.Errorf("a host the conversion refuses: %+v", got)
	}
	if err := fixture.service.ApproveDomain(ctx, session.ID, "data.evil.公司.cn", wails.ApprovalAlways); err != nil {
		t.Fatal(err)
	}
	if rule, _ := fixture.fetchRule(); !slices.Equal(rule.Constraints.Domains, []string{"evil.xn--55qx5d.cn"}) {
		t.Errorf("saved %+v", rule.Constraints)
	}
	if err := fixture.service.ApproveDomain(ctx, session.ID, "a\u200db.com", wails.ApprovalOnce); code(err) != errcode.ArtifactFetchInvalidURL {
		t.Errorf("a host the conversion refuses, approved: %v", err)
	}
	if err := fixture.service.RevokeDomain(ctx, session.ID, "evil.公司.cn"); err != nil {
		t.Fatal(err)
	}
	if rule, ok := fixture.fetchRule(); ok {
		t.Errorf("revoked by its Unicode name, the rule is still there: %+v", rule)
	}
}

// settingsUpdater is the viewer's settings as the composition root wires
// them: read from the store, changed through the settings service.
type settingsUpdater struct {
	store   *ruleStore
	service *wails.SettingsService
}

func (updater settingsUpdater) Current() ports.Settings { return updater.store.Current() }

func (updater settingsUpdater) Update(change func(*ports.Settings) error) error {
	return wails.UpdateSettings(updater.service, change)
}

// The viewer's saves and the settings window's are never lost to each
// other.
func TestConcurrentSavesAreNeverLost(t *testing.T) {
	ctx := context.Background()
	fixture := newFetchFixture(t, false)
	settings := wails.NewSettingsService(fixture.store, nil, nil, nil)
	fixture.service = wails.NewArtifactService(wails.ArtifactDeps{
		Settings: fixture.store.Current, SettingsStore: settingsUpdater{store: fixture.store, service: settings},
		Protected: fixture.app.Protected(), Records: fixture.records, Fetch: fixture.fetcher, Policy: fixture.policyFor,
	})
	session := fixture.open(t)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := fixture.service.ApproveDomain(ctx, session.ID, fmt.Sprintf("data.d%d.com", i), wails.ApprovalAlways); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := wails.SaveDefaultGrant(settings, ports.Grant{Tool: fmt.Sprintf("notes.t%d", i)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	rule, _ := fixture.fetchRule()
	if saved := fixture.store.Current(); rule.Constraints == nil || len(rule.Constraints.Domains) != 20 || len(saved.ContaminatedGrants) != 20 {
		t.Fatalf("saved %+v and %d grants", rule.Constraints, len(saved.ContaminatedGrants))
	}
}
