package acceptance_test

import (
	"flag"
	"io"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

// defaultTags excludes the scenarios waiting for a ticket not delivered (@wip)
// and those that need the system keychain or the network, missing in CI.
const defaultTags = "~@wip && ~@system-keychain && ~@network"

// excludedTags are the tags of defaultTags: withExclusions keeps them out of
// any expression that does not name them.
var excludedTags = []string{"@wip", "@system-keychain", "@network"}

// withExclusions is expr with each of excludedTags it does not name
// excluded from every clause: "@E45-1" plays that ticket's offline
// scenarios only, "@E45-1 && @network" its network ones. godog's
// expressions are clauses joined by "," (or), each of tags joined by "&&".
func withExclusions(expr string) string {
	var missing []string
	for _, tag := range excludedTags {
		if !namesTag(expr, tag) {
			missing = append(missing, "~"+tag)
		}
	}
	if len(missing) == 0 {
		return expr
	}
	if strings.TrimSpace(expr) == "" {
		return strings.Join(missing, " && ")
	}
	clauses := strings.Split(expr, ",")
	for i, c := range clauses {
		clauses[i] = strings.Join(append([]string{strings.TrimSpace(c)}, missing...), " && ")
	}
	return strings.Join(clauses, ",")
}

// namesTag tells whether expr names tag, included or excluded.
func namesTag(expr, tag string) bool {
	for _, clause := range strings.Split(expr, ",") {
		for _, t := range strings.Split(clause, "&&") {
			if strings.TrimPrefix(strings.TrimSpace(t), "~") == tag {
				return true
			}
		}
	}
	return false
}

var opts = godog.Options{
	Paths:   []string{"../../features"},
	Tags:    defaultTags,
	Dialect: "en",
	Strict:  true,
	Format:  "progress", // -v: pretty, unless a format is chosen with -godog.format
}

// The options are set from go test. godog.BindCommandLineFlags declares them
// to pflag, which go test does not parse: so they are declared here to the
// standard flag package.
func init() {
	flag.StringVar(&opts.Tags, "godog.tags", opts.Tags,
		`scenarios to run, by tag (e.g. "@E2-5", "@wip", "@E2-4 && @network"); `+
			`@wip, @system-keychain and @network stay excluded unless named`)
	flag.StringVar(&opts.Format, "godog.format", opts.Format,
		"report format: progress, pretty, cucumber, junit…")
	flag.Int64Var(&opts.Randomize, "godog.random", opts.Randomize,
		"runs the scenarios in a random order, with this seed (-1: random seed)")
	flag.Func("godog.paths", "feature files or folders to play, comma-separated (default: all of features/)", func(v string) error {
		opts.Paths = strings.Split(v, ",")
		return nil
	})
}

// initScenario registers the steps of every domain. Each domain resets its
// state before each scenario.
func initScenario(sc *godog.ScenarioContext) {
	initCore(sc)
	initSecurity(sc)
	initFlow(sc)
	initContamination(sc)
	initAgent(sc)
	initDelegation(sc)
	initAgentCatalog(sc)
	initProviders(sc)
	initProviderErrors(sc)
	initProviderTimeouts(sc)
	initProviderModels(sc)
	initConfig(sc)
	initPersistence(sc)
	initInterface(sc)
	initBoundErrors(sc)
	initChat(sc)
	initRecovery(sc)
	initToolActivity(sc)
	initEdit(sc)
	initValidation(sc)
	initNotifications(sc)
	initSettings(sc)
	initForms(sc)
	initAskUser(sc)
	initCodeRun(sc)
	initArtifacts(sc)
	initUsage(sc)
	initPricing(sc)
	initCosts(sc)
	initEmail(sc)
	google := initGoogle(sc)
	microsoft := initMicrosoft(sc)
	mail := initAppleMail(sc)
	initEmailTools(sc, google, microsoft, mail)
	initAccounts(sc, google, microsoft, mail)
	initCalendar(sc)
	initCalendarTools(sc)
	initContactsTools(sc)
	initContactsScope(sc)
	initCalendarApps(sc)
	initContactsApps(sc)
	initWebSearch(sc)
	initWebSearchModule(sc)
	initWebSearchBrave(sc)
	initWebFetch(sc)
	initWebSearchResults(sc)
	initWebSearchHistory(sc)
	initMemory(sc)
	initFiles(sc)
	initTasks(sc)
	initMCP(sc)
	initNotes(sc)
	initScratchpad(sc)
	initConversationSettings(sc)
	initConversationPermissions(sc)
	initConstraints(sc)
	initConversationScope(sc)
	initConversationInstructions(sc)
	initHelp(sc)
	initAttachments(sc)
	initCapabilities(sc)
	initSend(sc)
	initConversationExport(sc)
	initEmbedder(sc)
	initKnowledgeIndex(sc)
	initKnowledgeMigration(sc)
	initQdrantIndex(sc)
	initEmbedders(sc)
	initIndexer(sc)
	initKnowledgeScopes(sc)
	initKnowledgeSearch(sc)
	initKnowledgeSettings(sc)
	initNotesSource(sc)
	initConversationsSource(sc)
	initMemorySource(sc)
	initEmailIndex(sc)
	initEmailIndexChanges(sc)
	initEmailResults(sc)
	initEmailIndexProviders(sc)
	initEmailAttachments(sc)
	initRemoteTranscription(sc)
	initTranscriptionChoice(sc)
	initToolkitTranscription(sc)
	initSkillsStore(sc)
	initIncognito(sc)
	initIncognitoAudit(sc)
	initPermissionJournal(sc)
	initIncognitoHistory(sc)
	initConversationDelete(sc)
	initIncognitoLogs(sc)
	initIncognitoCosts(sc)
	initDocumentAnalysis(sc)
	initDocumentsSettings(sc)
	initToolkitStack(sc)
	initToolkitSettings(sc)
	initToolkitKey(sc)
	initToolkitOutdated(sc)
	initSetup(sc)
	initLightModel(sc)
	initCommandSummary(sc)
	initToolkitLightModel(sc)
	initTitles(sc)
	initSuggestions(sc)
}

func TestFeatures(t *testing.T) {
	o := opts
	o.Tags = withExclusions(o.Tags)
	if k, n, ok := currentShard(); ok {
		paths, err := shardPaths(o.Paths, k, n)
		if err != nil {
			t.Fatal(err)
		}
		if len(paths) == 0 {
			return
		}
		t.Logf("shard %d/%d plays %s", k+1, n, strings.Join(paths, " "))
		o.Paths = paths
	} else if n := shardCount(); n > 1 {
		runShards(t, n)
		return
	}
	o.TestingT = t
	t.Cleanup(removeScratch)
	if o.Format == "progress" && testing.Verbose() {
		o.Format = "pretty"
	}
	suite := godog.TestSuite{Name: "kleia", ScenarioInitializer: initScenario, Options: &o}
	if status := suite.Run(); status != 0 {
		t.Fatalf("failing scenarios (status %d)", status)
	}
}

// run runs the suite on an in-memory scenario and returns its status, along
// with the number of scenarios actually played.
func run(t *testing.T, tags, contents string) (status, played int) {
	t.Helper()
	count := func(sc *godog.ScenarioContext) {
		step(sc, `^a defined step$`, func() {})
		sc.Before(beforeCounting(&played))
	}
	suite := godog.TestSuite{
		ScenarioInitializer: count,
		Options: &godog.Options{
			Format:          "progress",
			Output:          io.Discard,
			Dialect:         "en",
			Strict:          true,
			Tags:            tags,
			FeatureContents: []godog.Feature{{Name: "memory.feature", Contents: []byte(contents)}},
		},
	}
	return suite.Run(), played
}

// The suite is strict: a step without a definition fails the tests, instead
// of being ignored.
func TestUndefinedStepFails(t *testing.T) {
	status, _ := run(t, "", `# language: en
Feature: strict suite
  Scenario: forgotten step
    Given a defined step
    Then a step nobody wrote
`)
	if status == 0 {
		t.Fatal("an undefined step must fail the suite")
	}
}

// Tags filter the scenarios: by ticket, and @wip, @system-keychain and
// @network excluded unless named.
func TestTagsFilterScenarios(t *testing.T) {
	const feature = `# language: en
Feature: filtering
  @E2-5
  Scenario: taint
    Given a defined step

  @E2-4
  Scenario: policy
    Given a defined step

  @wip
  Scenario: pending
    Then a step nobody wrote

  @E2-4 @network
  Scenario: against a server
    Given a defined step
`
	cases := map[string]struct {
		tags string
		want int
	}{
		"by default": {defaultTags, 2},
		"one ticket": {"@E2-5", 1},
		// A ticket's network scenario stays out unless @network is named.
		"one ticket, offline":  {"@E2-4", 1},
		"one ticket, network":  {"@E2-4 && @network", 1},
		"two tickets, offline": {"@E2-4,@E2-5", 2},
		"an empty expression":  {"", 2},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			status, played := run(t, withExclusions(c.tags), feature)
			if status != 0 || played != c.want {
				t.Errorf("status %d, %d scenarios played, expected 0 and %d", status, played, c.want)
			}
		})
	}
}

// An expression keeps the exclusions it does not name, in every clause.
func TestWithExclusions(t *testing.T) {
	for expr, want := range map[string]string{
		defaultTags:           defaultTags,
		"@wip":                "@wip && ~@system-keychain && ~@network",
		"@E45-1 && ~@wip":     "@E45-1 && ~@wip && ~@system-keychain && ~@network",
		"@E1,@E2 && @network": "@E1 && ~@wip && ~@system-keychain,@E2 && @network && ~@wip && ~@system-keychain",
		"":                    defaultTags,
	} {
		if got := withExclusions(expr); got != want {
			t.Errorf("%q: %q, want %q", expr, got, want)
		}
	}
}
