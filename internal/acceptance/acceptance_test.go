package acceptance_test

import (
	"flag"
	"io"
	"testing"

	"github.com/cucumber/godog"
)

// defaultTags exclut les scénarios en attente d'un ticket non livré (@wip) et
// ceux qui demandent le coffre-fort du système ou le réseau, absents en CI.
const defaultTags = "~@wip && ~@coffre-systeme && ~@reseau"

var opts = godog.Options{
	Paths:   []string{"../../features"},
	Tags:    defaultTags,
	Dialect: "fr",
	Strict:  true,
	Format:  "progress", // -v : pretty, sauf format choisi par -godog.format
}

// Les options se règlent depuis go test. godog.BindCommandLineFlags les
// déclare auprès de pflag, que go test n'analyse pas : elles sont donc
// déclarées ici auprès du package flag standard.
func init() {
	flag.StringVar(&opts.Tags, "godog.tags", opts.Tags,
		`scénarios à jouer, par tag (ex. "@E2-5", "@wip", "@E2-4 && ~@wip")`)
	flag.StringVar(&opts.Format, "godog.format", opts.Format,
		"format du rapport : progress, pretty, cucumber, junit…")
	flag.Int64Var(&opts.Randomize, "godog.random", opts.Randomize,
		"joue les scénarios dans un ordre aléatoire, avec cette graine (-1 : graine tirée au hasard)")
}

// initScenario enregistre les étapes de tous les domaines. Chaque domaine
// réinitialise son état avant chaque scénario.
func initScenario(sc *godog.ScenarioContext) {
	initCore(sc)
	initSecurity(sc)
	initFlow(sc)
	initAgent(sc)
	initProviders(sc)
	initConfig(sc)
	initPersistence(sc)
	initInterface(sc)
	initChat(sc)
	initValidation(sc)
	initNotifications(sc)
	initSettings(sc)
	initForms(sc)
	initAskUser(sc)
	initUsage(sc)
	initCosts(sc)
	initPlugins(sc)
	initEmail(sc)
	google := initGoogle(sc)
	microsoft := initMicrosoft(sc)
	mail := initAppleMail(sc)
	initEmailTools(sc, google, microsoft, mail)
	initAccounts(sc, google, microsoft, mail)
	initWebSearch(sc)
	initWebSearchModule(sc)
	initWebSearchResults(sc)
	initWebSearchHistory(sc)
	initMemory(sc)
	initFiles(sc)
	initTasks(sc)
	initMCP(sc)
	initNotes(sc)
	initAttachments(sc)
	initCapabilities(sc)
	initSend(sc)
	initEmbedder(sc)
	initKnowledgeIndex(sc)
	initRuntime(sc)
	initModel(sc)
	initEmbedders(sc)
	initIndexer(sc)
	initKnowledgeSearch(sc)
	initKnowledgeSettings(sc)
	initTranscription(sc)
	initTranscriptionCleanup(sc)
	initTargets(sc)
	initSkillsStore(sc)
	initIncognito(sc)
	initIncognitoAudit(sc)
	initIncognitoHistory(sc)
	initIncognitoLogs(sc)
	initIncognitoCosts(sc)
}

func TestFeatures(t *testing.T) {
	o := opts
	o.TestingT = t
	t.Cleanup(closeEmbeddedExtractor)
	if o.Format == "progress" && testing.Verbose() {
		o.Format = "pretty"
	}
	suite := godog.TestSuite{Name: "kleia", ScenarioInitializer: initScenario, Options: &o}
	if status := suite.Run(); status != 0 {
		t.Fatalf("scénarios en échec (statut %d)", status)
	}
}

// run lance la suite sur un scénario en mémoire et renvoie son statut, ainsi
// que le nombre de scénarios réellement joués.
func run(t *testing.T, tags, contents string) (status, played int) {
	t.Helper()
	count := func(sc *godog.ScenarioContext) {
		sc.Step(`^une étape définie$`, func() {})
		sc.Before(beforeCounting(&played))
	}
	suite := godog.TestSuite{
		ScenarioInitializer: count,
		Options: &godog.Options{
			Format:          "progress",
			Output:          io.Discard,
			Dialect:         "fr",
			Strict:          true,
			Tags:            tags,
			FeatureContents: []godog.Feature{{Name: "mémoire.feature", Contents: []byte(contents)}},
		},
	}
	return suite.Run(), played
}

// La suite est stricte : une étape sans définition fait échouer les tests,
// au lieu d'être ignorée.
func TestUndefinedStepFails(t *testing.T) {
	status, _ := run(t, "", `# language: fr
Fonctionnalité: suite stricte
  Scénario: étape oubliée
    Étant donné une étape définie
    Alors une étape que personne n'a écrite
`)
	if status == 0 {
		t.Fatal("une étape non définie doit faire échouer la suite")
	}
}

// Les tags filtrent les scénarios : par ticket, et @wip exclu par défaut.
func TestTagsFilterScenarios(t *testing.T) {
	const feature = `# language: fr
Fonctionnalité: filtrage
  @E2-5
  Scénario: contamination
    Étant donné une étape définie

  @E2-4
  Scénario: politique
    Étant donné une étape définie

  @wip
  Scénario: en attente
    Alors une étape que personne n'a écrite
`
	cases := map[string]struct {
		tags string
		want int
	}{
		"par défaut": {defaultTags, 2},
		"un ticket":  {"@E2-5", 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			status, played := run(t, c.tags, feature)
			if status != 0 || played != c.want {
				t.Errorf("statut %d, %d scénarios joués, attendu 0 et %d", status, played, c.want)
			}
		})
	}
}
