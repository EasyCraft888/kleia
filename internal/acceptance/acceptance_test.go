package acceptance_test

import (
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

func init() {
	godog.BindCommandLineFlags("godog.", &opts)
}

// initScenario enregistre les étapes de tous les domaines. Chaque domaine
// réinitialise son état avant chaque scénario.
func initScenario(sc *godog.ScenarioContext) {
	initCore(sc)
	initSecurity(sc)
	initFlow(sc)
	initAgent(sc)
	initProviders(sc)
}

func TestFeatures(t *testing.T) {
	o := opts
	o.TestingT = t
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
