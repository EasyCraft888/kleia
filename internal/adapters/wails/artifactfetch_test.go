package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/errcode"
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

// pageHosts is an ArtifactHostStore in memory; failing, it refuses all.
type pageHosts struct {
	hosts   map[string][]string
	failing bool
}

func (store *pageHosts) ApproveArtifactHost(_ context.Context, hash, host string, _ time.Time) error {
	if store.failing {
		return errors.New("disk full")
	}
	store.hosts[hash] = append(store.hosts[hash], host)
	return nil
}

func (store *pageHosts) ArtifactHosts(_ context.Context, hash string) ([]string, error) {
	if store.failing {
		return nil, errors.New("disk error")
	}
	return slices.Clone(store.hosts[hash]), nil
}

func (store *pageHosts) RevokeArtifactHost(_ context.Context, hash, host string) error {
	if store.failing {
		return errors.New("disk error")
	}
	store.hosts[hash] = slices.DeleteFunc(store.hosts[hash], func(kept string) bool { return kept == host })
	return nil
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
	hosts   *pageHosts
	fetcher *pageFetcher
	page    string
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
		hosts:   &pageHosts{hosts: map[string][]string{}},
		fetcher: &pageFetcher{},
		page:    page,
	}
	settings := ports.Settings{AllowedFolders: []string{base.allowed}, ArtifactsFolder: base.artifacts}
	fixture.service = wails.NewArtifactService(wails.ArtifactDeps{
		Settings:  func() ports.Settings { return settings },
		Protected: base.app.Protected(),
		Records:   fixture.records,
		Hosts:     fixture.hosts,
		Fetch:     fixture.fetcher,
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

func success(data string) command.Result {
	return command.Result{Status: command.StatusSuccess, Output: command.Output{Data: json.RawMessage(data)}}
}

func TestAPageRequestRunsInItsConversationNeverMarkedContaminated(t *testing.T) {
	ctx := context.Background()
	fixture := newFetchFixture(t, true)
	session := fixture.open(t)
	if session.Name != "page.html" || session.Origin != wails.OriginContaminated {
		t.Fatalf("session %+v", session)
	}
	fixture.fetcher.result = success(`{"status":200,"contentType":"image/png","body":"iVBO","encoding":"base64"}`)
	if err := fixture.service.ApproveHost(ctx, session.ID, " Data.Example.com ", false); err != nil {
		t.Fatal(err)
	}
	got := fixture.service.Fetch(ctx, session.ID, "https://data.example.com/logo.png")
	want := wails.ArtifactFetchResult{OK: true, Status: 200, ContentType: "image/png", Body: "iVBO", Encoding: "base64"}
	if got != want {
		t.Errorf("result %+v", got)
	}
	if len(fixture.fetcher.invocations) != 1 || fixture.fetcher.invocations[0].Conversation != "c1" ||
		fixture.fetcher.invocations[0].Contaminated {
		t.Errorf("invocations %+v", fixture.fetcher.invocations)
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
		if err := fixture.service.ApproveHost(ctx, session.ID, "data.example.com", false); err != nil {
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
	if got := fixture.service.Fetch(ctx, session.ID, "https://DATA.example.com/"); got.Error != string(errcode.ArtifactFetchRefused) || got.Ask != "data.example.com" {
		t.Errorf("not allowed: %+v", got)
	}
	if len(fixture.fetcher.invocations) != 0 {
		t.Error("a refused request ran")
	}
	// Without the Command, an allowed request is unavailable.
	bare := wails.NewArtifactService(wails.ArtifactDeps{
		Settings:  func() ports.Settings { return ports.Settings{ArtifactsFolder: fixture.artifacts} },
		Protected: fixture.app.Protected(),
	})
	opened, err := bare.OpenSession(ctx, fixture.page)
	if err != nil || opened.Origin != wails.OriginUnknown {
		t.Fatalf("session %+v, %v", opened, err)
	}
	if err := bare.ApproveHost(ctx, opened.ID, "data.example.com", true); err != nil {
		t.Fatal(err)
	}
	if got := bare.Fetch(ctx, opened.ID, "https://data.example.com/"); got.Error != string(errcode.ArtifactFetchUnavailable) {
		t.Errorf("no command: %+v", got)
	}
	if hosts, err := bare.Hosts(ctx, fixture.page); err != nil || len(hosts) != 0 {
		t.Errorf("hosts %q, %v", hosts, err)
	}
	if err := bare.RevokeHost(ctx, fixture.page, "data.example.com"); err != nil {
		t.Error(err)
	}
}

func TestApprovalsAreRememberedForACleanPageOnly(t *testing.T) {
	ctx := context.Background()
	clean := newFetchFixture(t, false)
	session := clean.open(t)
	if err := clean.service.ApproveHost(ctx, session.ID, "Data.Example.com", true); err != nil {
		t.Fatal(err)
	}
	if hosts, err := clean.service.Hosts(ctx, clean.page); err != nil || !slices.Equal(hosts, []string{"data.example.com"}) {
		t.Fatalf("hosts %q, %v", hosts, err)
	}
	// Remembered, the host is allowed in a later opening.
	clean.fetcher.result = success(`{"status":200,"contentType":"text/plain","body":"ok"}`)
	if got := clean.service.Fetch(ctx, clean.open(t).ID, "https://data.example.com/"); !got.OK {
		t.Errorf("remembered: %+v", got)
	}
	if err := clean.service.RevokeHost(ctx, clean.page, "DATA.example.com"); err != nil {
		t.Fatal(err)
	}
	if hosts, err := clean.service.Hosts(ctx, clean.page); err != nil || len(hosts) != 0 {
		t.Fatalf("after revoking: %q, %v", hosts, err)
	}

	contaminated := newFetchFixture(t, true)
	if err := contaminated.service.ApproveHost(ctx, contaminated.open(t).ID, "data.example.com", true); err != nil {
		t.Fatal(err)
	}
	if len(contaminated.hosts.hosts) != 0 {
		t.Errorf("a contaminated page's approval was remembered: %v", contaminated.hosts.hosts)
	}
	contaminated.hosts.hosts[contaminated.records.record.Hash] = []string{"data.example.com"}
	if hosts, err := contaminated.service.Hosts(ctx, contaminated.page); err != nil || len(hosts) != 0 {
		t.Errorf("a contaminated page's hosts: %q, %v", hosts, err)
	}
	if got := contaminated.service.Fetch(ctx, contaminated.open(t).ID, "https://data.example.com/"); got.Ask != "data.example.com" {
		t.Errorf("a contaminated page used a stored approval: %+v", got)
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
		if _, err := fixture.service.Hosts(ctx, path); err == nil {
			t.Errorf("%s has hosts", path)
		}
		if err := fixture.service.RevokeHost(ctx, path, "x"); err == nil {
			t.Errorf("%s revoked", path)
		}
	}
}

func TestApproveHostRefusals(t *testing.T) {
	ctx := context.Background()
	fixture := newFetchFixture(t, false)
	if err := fixture.service.ApproveHost(ctx, "unknown", "data.example.com", false); err == nil {
		t.Error("an unknown session was approved")
	}
	session := fixture.open(t)
	if err := fixture.service.ApproveHost(ctx, session.ID, "  ", false); err == nil {
		t.Error("an empty host was approved")
	}
	fixture.hosts.failing = true
	if err := fixture.service.ApproveHost(ctx, session.ID, "data.example.com", true); err == nil {
		t.Error("an unsaved approval succeeded")
	}
	if _, err := fixture.service.Hosts(ctx, fixture.page); err == nil {
		t.Error("unreadable hosts listed")
	}
	if err := fixture.service.RevokeHost(ctx, fixture.page, "data.example.com"); err == nil {
		t.Error("an unsaved revoke succeeded")
	}
	// The store unreadable, a host not allowed this time asks.
	if got := fixture.service.Fetch(ctx, fixture.open(t).ID, "https://other.example.com/"); got.Ask != "other.example.com" {
		t.Errorf("unreadable approvals: %+v", got)
	}
}

func TestAnOpeningMakesFiftyRequestsAndTheOldestOpeningsGo(t *testing.T) {
	ctx := context.Background()
	fixture := newFetchFixture(t, false)
	fixture.fetcher.result = success(`{"status":200,"contentType":"text/plain","body":"ok"}`)
	first := fixture.open(t)
	if err := fixture.service.ApproveHost(ctx, first.ID, "data.example.com", false); err != nil {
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
	if err := fixture.service.ApproveHost(ctx, first.ID, "data.example.com", false); err == nil {
		t.Error("the oldest opening is still kept")
	}
}
