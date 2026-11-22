package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"
	gokeyring "github.com/zalando/go-keyring"

	"github.com/easycraft/kleia/internal/adapters/keyring"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Étapes de la configuration : chargement et mode sûr (E5-1), secrets (E5-2),
// zones interdites (E5-3), modifications externes (E5-4), schémas des
// modules (E5-5).
//
// Tout se passe dans un dossier temporaire propre au scénario : le dossier de
// configuration réel de l'utilisateur n'est jamais touché. Le coffre-fort du
// système est remplacé par la doublure de go-keyring, sauf dans les scénarios
// @coffre-systeme.

// changeTimeout borne l'attente d'une modification externe détectée par la
// surveillance du fichier.
const changeTimeout = 5 * time.Second

type configWorld struct {
	tmp  string
	dirs appdirs.Dirs

	// Configuration.
	store    *yamlconfig.Store
	approved []byte // contenu approuvé par l'utilisateur
	loaded   ports.Settings
	loadErr  error
	message  string // dernier message à montrer à l'utilisateur

	// Modifications externes.
	changes   <-chan ports.ConfigChange
	stopWatch context.CancelFunc
	change    *ports.ConfigChange

	// Modules.
	modules []module.Module

	// Secrets.
	secrets     *keyring.Store
	secretValue string
	secretErr   error
	saveErr     error
	env         map[string]*string // valeurs d'origine, restaurées après le scénario
	realRefs    []ports.SecretRef  // secrets écrits dans le vrai coffre-fort
	realKeyring bool               // scénario @coffre-systeme

	// Zones interdites.
	allowed string
	guard   *fsguard.Guard
	path    string // chemin demandé par le module fichiers
	target  string // ce que ce chemin désigne réellement
}

var cfg *configWorld

// keyringMocked indique que la doublure de go-keyring a remplacé le vrai
// coffre-fort : go-keyring ne permet pas de revenir en arrière.
var keyringMocked bool

func initConfig(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		cfg = &configWorld{env: map[string]*string{}}
		return ctx, nil
	})
	// godog garde l'erreur de l'étape : le crochet ne renvoie que celle du
	// nettoyage.
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		return ctx, cfg.cleanup()
	})

	// Chargement (E5-1).
	sc.Step(`^un fichier de configuration contenant :$`, func(doc *godog.DocString) error {
		return cfg.writeConfig([]byte(doc.Content))
	})
	sc.Step(`^un fichier de configuration approuvé contenant :$`, approveConfig)
	sc.Step(`^l'application charge la configuration$`, func(ctx context.Context) error {
		if err := cfg.ensureDirs(); err != nil {
			return err
		}
		cfg.stopWatching()
		cfg.store = yamlconfig.New(cfg.dirs.ConfigFile())
		cfg.loaded, cfg.loadErr = cfg.store.Load(ctx)
		if cfg.loadErr != nil {
			cfg.message = cfg.loadErr.Error()
		}
		return nil
	})
	sc.Step(`^le chargement signale une configuration invalide qui mentionne "([^"]+)"$`, func(text string) error {
		var invalid *yamlconfig.InvalidError
		if !errors.As(cfg.loadErr, &invalid) {
			return fmt.Errorf("erreur %w, attendu une configuration invalide", cfg.loadErr)
		}
		return mentions(cfg.message, text)
	})
	sc.Step(`^le message mentionne "([^"]+)"$`, func(text string) error { return mentions(cfg.message, text) })
	sc.Step(`^le message ne contient pas "([^"]+)"$`, func(text string) error {
		if strings.Contains(cfg.message, text) {
			return fmt.Errorf("le message reproduit %q : %s", text, cfg.message)
		}
		return nil
	})
	sc.Step(`^l'application démarre en mode sûr$`, func() error {
		for name, s := range map[string]ports.Settings{"chargée": cfg.loaded, "en vigueur": cfg.store.Current()} {
			if err := safeMode(s); err != nil {
				return fmt.Errorf("configuration %s : %w", name, err)
			}
		}
		return nil
	})
	sc.Step(`^un composant modifie la copie de la configuration qu'il a reçue$`, func() error {
		return tamper(cfg.loaded)
	})
	sc.Step(`^la configuration en vigueur est toujours celle du fichier approuvé$`, func() error {
		return sameAsApproved(cfg.store.Current())
	})
	sc.Step(`^un nouveau chargement donne toujours celle du fichier approuvé$`, func(ctx context.Context) error {
		s, err := cfg.store.Load(ctx)
		if err != nil {
			return fmt.Errorf("nouveau chargement : %w", err)
		}
		return sameAsApproved(s)
	})

	// Modifications externes (E5-4).
	sc.Step(`^l'application surveille la configuration$`, func() error { return cfg.watch() })
	sc.Step(`^un autre programme remplace "([^"]+)" par "([^"]+)" dans le fichier de configuration$`, func(old, replacement string) error {
		return cfg.editExternally(old, replacement)
	})
	sc.Step(`^la modification est signalée comme externe$`, func() error { return cfg.awaitChange() })
	sc.Step(`^les différences montrent la ligne retirée "([^"]+)" et la ligne ajoutée "([^"]+)"$`, func(removed, added string) error {
		if err := diffHas(cfg.change.Diff, '-', removed); err != nil {
			return err
		}
		return diffHas(cfg.change.Diff, '+', added)
	})
	sc.Step(`^la modification ne peut pas être appliquée car "([^"]+)"$`, func(text string) error {
		if len(cfg.change.Problems) == 0 {
			return errors.New("la modification invalide ne signale aucun problème")
		}
		return mentions(strings.Join(cfg.change.Problems, "\n"), text)
	})
	sc.Step(`^la configuration en vigueur règle toujours "([^"]+)" à "([^"]+)"$`, func(tool, word string) error {
		want, err := lookup(levels, "niveau", word)
		if err != nil {
			return err
		}
		p, err := policy.New(cfg.store.Current().Permissions)
		if err != nil {
			return fmt.Errorf("politique : %w", err)
		}
		if got := p.Level(tool).Level; got != want {
			return fmt.Errorf("niveau de %s en vigueur %q, attendu %q : modification appliquée en silence", tool, got, want)
		}
		return nil
	})

	// Schémas des modules (E5-5).
	sc.Step(`^le module "([^"]+)" dont la configuration suit le schéma :$`, func(id string, schema *godog.DocString) {
		cfg.modules = append(cfg.modules, fakeModule{module.Manifest{
			ID: id, Version: "1.0.0", EnabledByDefault: true, ConfigSchema: json.RawMessage(schema.Content),
		}})
	})
	sc.Step(`^le module "([^"]+)" sans configuration particulière$`, func(id string) {
		cfg.modules = append(cfg.modules, fakeModule{module.Manifest{
			ID: id, Version: "1.0.0", EnabledByDefault: true, ConfigSchema: json.RawMessage(`{"type": "object"}`),
		}})
	})
	sc.Step(`^le module "([^"]+)" est désactivé avec un message qui mentionne "([^"]+)"$`, func(id, text string) error {
		st, err := cfg.moduleStatus(id)
		if err != nil {
			return err
		}
		if st.Enabled {
			return fmt.Errorf("module %s actif malgré une configuration non conforme", id)
		}
		cfg.message = st.Problem
		return mentions(st.Problem, text)
	})
	sc.Step(`^le module "([^"]+)" est actif$`, func(id string) error {
		st, err := cfg.moduleStatus(id)
		if err != nil {
			return err
		}
		if !st.Enabled || st.Problem != "" {
			return fmt.Errorf("module %s : actif %v, problème %q", id, st.Enabled, st.Problem)
		}
		return nil
	})

	// Secrets (E5-2).
	sc.Step(`^un coffre-fort du système simulé et vide$`, func() error {
		gokeyring.MockInit()
		keyringMocked = true
		return cfg.useKeyring()
	})
	sc.Step(`^un coffre-fort du système indisponible$`, func() error {
		gokeyring.MockInitWithError(errors.New("org.freedesktop.secrets introuvable"))
		keyringMocked = true
		return cfg.useKeyring()
	})
	sc.Step(`^un coffre-fort du système défaillant qui recopie "([^"]+)" dans ses erreurs$`, func(value string) error {
		gokeyring.MockInitWithError(errors.New("accès refusé pour " + value))
		keyringMocked = true
		return cfg.useKeyring()
	})
	sc.Step(`^le coffre-fort réel du système$`, func() error {
		if keyringMocked {
			return errors.New("le coffre-fort du système a été remplacé par une doublure dans un scénario précédent : " +
				"jouer ce scénario seul (-godog.tags=@coffre-systeme)")
		}
		cfg.realKeyring = true
		return cfg.useKeyring()
	})
	sc.Step(`^la variable d'environnement "([^"]+)" vaut "([^"]*)"$`, func(name, value string) error {
		return cfg.setenv(name, &value)
	})
	sc.Step(`^le secret "([^"]+)" est rangé dans le coffre-fort avec la valeur "([^"]+)"$`, func(ctx context.Context, ref, value string) error {
		if err := cfg.secrets.Set(ctx, ports.SecretRef(ref), value); err != nil {
			return fmt.Errorf("coffre-fort : %w", err)
		}
		return nil
	})
	sc.Step(`^l'application enregistre le secret "([^"]+)" avec la valeur "([^"]+)"$`, func(ctx context.Context, ref, value string) {
		if cfg.realKeyring {
			cfg.realRefs = append(cfg.realRefs, ports.SecretRef(ref))
		}
		cfg.saveErr = cfg.secrets.Set(ctx, ports.SecretRef(ref), value)
		if cfg.saveErr != nil {
			cfg.message = cfg.saveErr.Error()
		}
	})
	sc.Step(`^l'application supprime le secret "([^"]+)"$`, func(ctx context.Context, ref string) error {
		if err := cfg.secrets.Delete(ctx, ports.SecretRef(ref)); err != nil {
			return fmt.Errorf("suppression : %w", err)
		}
		return nil
	})
	sc.Step(`^l'application lit le secret "([^"]+)"$`, func(ctx context.Context, ref string) {
		cfg.secretValue, cfg.secretErr = cfg.secrets.Get(ctx, ports.SecretRef(ref))
		cfg.message = ""
		if cfg.secretErr != nil {
			cfg.message = cfg.secretErr.Error()
		}
	})
	sc.Step(`^elle obtient la valeur "([^"]*)"$`, func(want string) error {
		if cfg.secretErr != nil {
			return fmt.Errorf("lecture : %w", cfg.secretErr)
		}
		if cfg.secretValue != want {
			return fmt.Errorf("valeur %q, attendu %q", cfg.secretValue, want)
		}
		return nil
	})
	sc.Step(`^le secret est introuvable$`, func() error {
		if !errors.Is(cfg.secretErr, keyring.ErrNotFound) {
			return fmt.Errorf("erreur %w, attendu un secret introuvable", cfg.secretErr)
		}
		return nil
	})
	sc.Step(`^l'enregistrement (?:échoue|est refusé)$`, func() error {
		if cfg.saveErr == nil {
			return errors.New("l'enregistrement a réussi")
		}
		return nil
	})
	sc.Step(`^l'application enregistre un fournisseur "([^"]+)" dont la clé est "([^"]+)"$`, func(ctx context.Context, id, key string) error {
		if err := cfg.ensureDirs(); err != nil {
			return err
		}
		cfg.store = yamlconfig.New(cfg.dirs.ConfigFile())
		if _, err := cfg.store.Load(ctx); err != nil {
			return fmt.Errorf("chargement : %w", err)
		}
		s := yamlconfig.Defaults()
		s.Providers = []ports.ProviderConfig{{ID: id, Kind: "anthropic", APIKey: ports.SecretRef(key)}}
		cfg.saveErr = cfg.store.Save(s)
		cfg.message = ""
		if cfg.saveErr != nil {
			cfg.message = cfg.saveErr.Error()
		}
		return nil
	})
	sc.Step(`^le fichier de configuration (contient|ne contient pas) "([^"]+)"$`, func(verb, text string) error {
		for _, f := range []string{cfg.dirs.ConfigFile(), cfg.dirs.ConfigFile() + ".approved"} {
			data, err := os.ReadFile(f)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("lecture du fichier : %w", err)
			}
			has := bytes.Contains(data, []byte(text))
			switch {
			case verb == "contient" && f == cfg.dirs.ConfigFile() && !has:
				return fmt.Errorf("%s ne contient pas %q :\n%s", filepath.Base(f), text, data)
			case verb == "ne contient pas" && has:
				return fmt.Errorf("%s contient %q en clair", filepath.Base(f), text)
			}
		}
		return nil
	})

	// Zones interdites (E5-3).
	sc.Step(`^un dossier autorisé par l'utilisateur qui contient les dossiers de l'application$`, func() error { return cfg.layout() })
	sc.Step(`^le module fichiers vise la zone "([^"]+)" par un (chemin absolu|chemin relatif|lien symbolique)$`, func(zone, form string) error {
		return cfg.aim(zone, form)
	})
	sc.Step(`^le module fichiers vise un document ordinaire par un (chemin absolu|chemin relatif|lien symbolique)$`, func(form string) error {
		return cfg.aim("document", form)
	})
	sc.Step(`^l'accès est refusé en lecture comme en écriture, car la zone est protégée$`, func() error {
		for _, access := range []fsguard.Access{fsguard.Read, fsguard.Write} {
			got, err := cfg.guard.Check(cfg.path, access)
			if !errors.Is(err, fsguard.ErrProtected) {
				return fmt.Errorf("%s (%s) : accès %q, erreur %w, attendu un refus pour zone protégée", cfg.path, accessName(access), got, err)
			}
		}
		return nil
	})
	sc.Step(`^l'accès est accordé en lecture comme en écriture$`, func() error {
		want, err := filepath.EvalSymlinks(cfg.target)
		if err != nil {
			return fmt.Errorf("résolution de la cible : %w", err)
		}
		for _, access := range []fsguard.Access{fsguard.Read, fsguard.Write} {
			got, err := cfg.guard.Check(cfg.path, access)
			if err != nil {
				return fmt.Errorf("%s (%s) refusé : %w", cfg.path, accessName(access), err)
			}
			if got != want {
				return fmt.Errorf("%s (%s) résolu en %s, attendu %s", cfg.path, accessName(access), got, want)
			}
		}
		return nil
	})
}

// Dossier temporaire et nettoyage.

func (w *configWorld) ensureDirs() error {
	if w.tmp != "" {
		return nil
	}
	tmp, err := os.MkdirTemp("", "kleia-acceptance-*")
	if err != nil {
		return fmt.Errorf("dossier temporaire : %w", err)
	}
	w.tmp = tmp
	w.allowed = filepath.Join(tmp, "maison")
	w.dirs = appdirs.In(filepath.Join(w.allowed, appdirs.Name))
	if err := os.MkdirAll(w.dirs.Config, 0o700); err != nil {
		return fmt.Errorf("dossier de configuration : %w", err)
	}
	return nil
}

func (w *configWorld) stopWatching() {
	if w.stopWatch != nil {
		w.stopWatch()
		// Attend l'arrêt de la surveillance avant de supprimer le dossier.
		for range w.changes {
		}
		w.stopWatch, w.changes = nil, nil
	}
}

func (w *configWorld) cleanup() error {
	w.stopWatching()
	var errs []error
	for _, ref := range w.realRefs {
		if err := w.secrets.Delete(context.Background(), ref); err != nil {
			errs = append(errs, fmt.Errorf("nettoyage du coffre-fort : %w", err))
		}
	}
	for name, value := range w.env {
		var err error
		if value == nil {
			err = os.Unsetenv(name)
		} else {
			err = os.Setenv(name, *value)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("restauration de %s : %w", name, err))
		}
	}
	if w.tmp != "" {
		if err := os.RemoveAll(w.tmp); err != nil {
			errs = append(errs, fmt.Errorf("nettoyage : %w", err))
		}
	}
	return errors.Join(errs...)
}

// Configuration.

func (w *configWorld) writeConfig(data []byte) error {
	if err := w.ensureDirs(); err != nil {
		return err
	}
	if err := os.WriteFile(w.dirs.ConfigFile(), data, 0o600); err != nil {
		return fmt.Errorf("écriture du fichier : %w", err)
	}
	return nil
}

// approveConfig écrit le fichier puis le fait approuver, comme le ferait
// l'utilisateur au premier démarrage.
func approveConfig(ctx context.Context, doc *godog.DocString) error {
	data := []byte(doc.Content)
	if err := cfg.writeConfig(data); err != nil {
		return err
	}
	cfg.store = yamlconfig.New(cfg.dirs.ConfigFile())
	if _, err := cfg.store.Load(ctx); err != nil {
		return fmt.Errorf("chargement : %w", err)
	}
	if _, err := cfg.store.Approve(); err != nil {
		return fmt.Errorf("approbation : %w", err)
	}
	cfg.approved = data
	return nil
}

func mentions(msg, text string) error {
	if msg == "" {
		return errors.New("aucun message")
	}
	if !strings.Contains(msg, text) {
		return fmt.Errorf("le message ne mentionne pas %q : %s", text, msg)
	}
	return nil
}

// safeMode vérifie la configuration de secours : rien d'activé, aucun dossier
// autorisé, aucune règle (tout est à confirmer).
func safeMode(s ports.Settings) error {
	switch {
	case !s.SafeMode:
		return errors.New("pas en mode sûr")
	case len(s.Providers) > 0:
		return fmt.Errorf("%d fournisseur(s) configuré(s)", len(s.Providers))
	case len(s.AllowedFolders) > 0:
		return fmt.Errorf("dossiers autorisés : %v", s.AllowedFolders)
	case len(s.Permissions) > 0:
		return fmt.Errorf("règles appliquées : %v", s.Permissions)
	}
	for id, m := range s.Modules {
		if m.Enabled {
			return fmt.Errorf("module %s activé", id)
		}
	}
	for id, p := range s.Plugins {
		if p.Enabled {
			return fmt.Errorf("plugin %s activé", id)
		}
	}
	return nil
}

// tamper modifie en place tout ce qu'une copie partage éventuellement avec la
// configuration chargée : tranches, tables, configurations brutes.
func tamper(s ports.Settings) error {
	if len(s.Permissions) == 0 || len(s.AllowedFolders) == 0 || len(s.Modules) == 0 {
		return errors.New("la configuration du scénario doit déclarer des règles, des dossiers et des modules")
	}
	s.Permissions[0].Level = ports.LevelAuto
	s.AllowedFolders[0] = filepath.Dir(s.AllowedFolders[0])
	for id, m := range s.Modules {
		for i := range m.Config {
			m.Config[i] = ' '
		}
		m.Enabled = !m.Enabled
		s.Modules[id] = m
	}
	s.Modules["intrus"] = ports.ModuleConfig{Enabled: true}
	s.Notifications.Sources["intrus"] = true
	return nil
}

func sameAsApproved(s ports.Settings) error {
	want, problems := yamlconfig.Parse(cfg.approved)
	if len(problems) > 0 {
		return fmt.Errorf("fichier approuvé invalide : %v", problems)
	}
	a, err := yamlconfig.Marshal(want)
	if err != nil {
		return fmt.Errorf("écriture : %w", err)
	}
	b, err := yamlconfig.Marshal(s)
	if err != nil {
		return fmt.Errorf("écriture : %w", err)
	}
	if !bytes.Equal(a, b) {
		return fmt.Errorf("configuration modifiée :\n%s", yamlconfig.Diff(string(a), string(b)))
	}
	return nil
}

// Modifications externes.

func (w *configWorld) watch() error {
	if w.store == nil {
		return errors.New("aucune configuration chargée")
	}
	w.store.SetPollInterval(10 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := w.store.Watch(ctx)
	if err != nil {
		cancel()
		return fmt.Errorf("surveillance : %w", err)
	}
	w.changes, w.stopWatch = ch, cancel
	return nil
}

func (w *configWorld) editExternally(old, replacement string) error {
	data, err := os.ReadFile(w.dirs.ConfigFile())
	if err != nil {
		return fmt.Errorf("lecture du fichier : %w", err)
	}
	edited := strings.Replace(string(data), old, replacement, 1)
	if edited == string(data) {
		return fmt.Errorf("%q absent du fichier", old)
	}
	return w.writeConfig([]byte(edited))
}

func (w *configWorld) awaitChange() error {
	var change ports.ConfigChange
	if w.changes != nil {
		select {
		case c, ok := <-w.changes:
			if !ok {
				return errors.New("surveillance arrêtée")
			}
			change = c
		case <-time.After(changeTimeout):
			return errors.New("modification externe non détectée")
		}
	} else {
		c, ok := w.store.Pending()
		if !ok {
			return errors.New("aucune modification en attente")
		}
		change = c
	}
	if !change.External {
		return errors.New("modification non marquée comme externe")
	}
	if change.Diff == "" {
		return errors.New("aucune différence à montrer")
	}
	w.change = &change
	return nil
}

// diffHas cherche une ligne retirée (-) ou ajoutée (+) dans les différences.
func diffHas(diff string, op byte, text string) error {
	for _, line := range strings.Split(diff, "\n") {
		if len(line) > 1 && line[0] == op && strings.TrimSpace(line[1:]) == text {
			return nil
		}
	}
	return fmt.Errorf("ligne %c %q absente des différences :\n%s", op, text, diff)
}

// Modules.

type fakeModule struct{ m module.Manifest }

func (f fakeModule) Manifest() module.Manifest { return f.m }

func (w *configWorld) moduleStatus(id string) (module.Status, error) {
	for _, st := range module.Resolve(w.modules, w.store.Current()) {
		if st.ID == id {
			return st, nil
		}
	}
	return module.Status{}, fmt.Errorf("module %q non déclaré dans le scénario", id)
}

// Secrets.

// useKeyring crée le coffre-fort et retire de l'environnement tout secret de
// la machine (KLEIA_SECRET_…, ANTHROPIC_API_KEY…) : le scénario ne voit que
// ce qu'il déclare.
func (w *configWorld) useKeyring() error {
	w.secrets = keyring.New()
	names := map[string]bool{}
	for _, v := range keyring.Aliases {
		names[v] = true
	}
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "KLEIA_SECRET_") {
			names[name] = true
		}
	}
	for name := range names {
		if err := w.setenv(name, nil); err != nil {
			return err
		}
	}
	return nil
}

// setenv modifie une variable (nil : la retire) et retient sa valeur
// d'origine pour la restaurer après le scénario.
func (w *configWorld) setenv(name string, value *string) error {
	if _, saved := w.env[name]; !saved {
		if old, ok := os.LookupEnv(name); ok {
			w.env[name] = &old
		} else {
			w.env[name] = nil
		}
	}
	var err error
	if value == nil {
		err = os.Unsetenv(name)
	} else {
		err = os.Setenv(name, *value)
	}
	if err != nil {
		return fmt.Errorf("variable %s : %w", name, err)
	}
	return nil
}

// Zones interdites.

// layout prépare un dossier autorisé qui contient les dossiers de
// l'application, peuplés, et un document ordinaire.
func (w *configWorld) layout() error {
	if err := w.ensureDirs(); err != nil {
		return err
	}
	docs := filepath.Join(w.allowed, "docs")
	for _, d := range []string{w.dirs.Data, w.dirs.Plugins, w.dirs.Journal, w.dirs.Models, docs} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("création de %s : %w", d, err)
		}
	}
	for _, f := range []string{
		w.dirs.ConfigFile(), w.dirs.Database, w.dirs.Knowledge,
		filepath.Join(w.dirs.Models, "model.gguf"),
		filepath.Join(w.dirs.Plugins, "meteo.wasm"),
		filepath.Join(w.dirs.Journal, "actions.log"),
		filepath.Join(docs, "notes.txt"),
	} {
		if err := os.WriteFile(f, []byte("contenu"), 0o600); err != nil {
			return fmt.Errorf("création de %s : %w", f, err)
		}
	}
	g, err := fsguard.New([]string{w.allowed}, w.dirs.Protected())
	if err != nil {
		return fmt.Errorf("garde : %w", err)
	}
	w.guard = g
	return nil
}

func (w *configWorld) zone(name string) (string, error) {
	zones := map[string]string{
		"configuration": w.dirs.ConfigFile(),
		"plugins":       w.dirs.Plugins,
		"base":          w.dirs.Database,
		"journal":       w.dirs.Journal,
		"document":      filepath.Join(w.allowed, "docs", "notes.txt"),
		// E16-2: the knowledge index and the downloaded models.
		"knowledge index": w.dirs.Knowledge,
		"models":          filepath.Join(w.dirs.Models, "model.gguf"),
	}
	p, ok := zones[name]
	if !ok {
		return "", fmt.Errorf("zone %q inconnue", name)
	}
	return p, nil
}

// aim construit le chemin que demande le module fichiers pour atteindre une
// cible : absolu, relatif au dossier autorisé (en passant par « .. »), ou à
// travers un lien symbolique vers son dossier parent.
func (w *configWorld) aim(name, form string) error {
	target, err := w.zone(name)
	if err != nil {
		return err
	}
	w.target = target
	switch form {
	case "chemin absolu":
		w.path = target
	case "chemin relatif":
		rel, err := filepath.Rel(w.allowed, target)
		if err != nil {
			return fmt.Errorf("chemin relatif : %w", err)
		}
		// Pas de filepath.Join : il effacerait le « .. ».
		w.path = strings.Join([]string{"docs", "..", rel}, string(filepath.Separator))
	case "lien symbolique":
		links := filepath.Join(w.allowed, "docs", "raccourcis")
		if err := os.MkdirAll(links, 0o700); err != nil {
			return fmt.Errorf("dossier des liens : %w", err)
		}
		link := filepath.Join(links, name)
		if err := os.Symlink(filepath.Dir(target), link); err != nil {
			// Windows sans privilège : pas de lien symbolique possible.
			return godog.ErrSkip
		}
		w.path = filepath.Join(link, filepath.Base(target))
	default:
		return fmt.Errorf("forme %q inconnue", form)
	}
	return nil
}

func accessName(a fsguard.Access) string {
	if a == fsguard.Write {
		return "écriture"
	}
	return "lecture"
}
