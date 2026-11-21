package acceptance_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/ports"
)

// persistWorld est l'état d'un scénario de persistance : une base SQLite
// dans un dossier temporaire.
type persistWorld struct {
	dir      string
	store    *sqlite.Store
	saved    ports.Conversation
	reloaded ports.Conversation
	versions []int
	results  []ports.ConversationSummary
	elapsed  time.Duration

	settings ports.Settings
	tracker  *cost.Tracker
	alerts   []ports.Notification

	journal     *sqlite.Journal
	journalOpts sqlite.JournalOptions
	now         time.Time
}

var persist *persistWorld

func (w *persistWorld) path() string { return filepath.Join(w.dir, "kleia.db") }

func (w *persistWorld) open(ctx context.Context) error {
	if w.store != nil {
		return nil
	}
	s, err := sqlite.Open(ctx, w.path())
	if err != nil {
		return fmt.Errorf("ouverture : %w", err)
	}
	w.store = s
	return nil
}

func (w *persistWorld) restart(ctx context.Context) error {
	if w.store != nil {
		if err := w.store.Close(); err != nil {
			return fmt.Errorf("fermeture : %w", err)
		}
		w.store = nil
	}
	return w.open(ctx)
}

func (w *persistWorld) openJournal(ctx context.Context) error {
	if w.journal != nil {
		return nil
	}
	w.journalOpts.Now = func() time.Time { return w.now }
	j, err := sqlite.OpenJournal(ctx, filepath.Join(w.dir, "journal", "journal.db"), w.journalOpts)
	if err != nil {
		return fmt.Errorf("journal : %w", err)
	}
	w.journal = j
	return nil
}

func (w *persistWorld) record(ctx context.Context, at time.Time, detail string) error {
	if err := w.openJournal(ctx); err != nil {
		return err
	}
	e := ports.JournalEntry{
		At: at, Conversation: "conversation", Tool: "email.send", ArgsDigest: `{"to":"claire@exemple.fr"}`,
		Chain:    []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}},
		Decision: ports.DecisionApproved, Outcome: ports.OutcomeSuccess, Duration: time.Second,
	}
	if detail != "" {
		e.Detail = json.RawMessage(detail)
	}
	if err := w.journal.Record(ctx, e); err != nil {
		return fmt.Errorf("journalisation : %w", err)
	}
	return nil
}

func (w *persistWorld) entries(ctx context.Context) ([]ports.JournalEntry, error) {
	if err := w.openJournal(ctx); err != nil {
		return nil, err
	}
	e, err := w.journal.Entries(ctx, "", 0)
	if err != nil {
		return nil, fmt.Errorf("lecture du journal : %w", err)
	}
	return e, nil
}

// Notify recueille les alertes : persistWorld sert de Notifier.
func (w *persistWorld) Notify(_ context.Context, n ports.Notification) error {
	w.alerts = append(w.alerts, n)
	return nil
}

func (w *persistWorld) costs(ctx context.Context) (*cost.Tracker, error) {
	if w.tracker != nil {
		return w.tracker, nil
	}
	if err := w.open(ctx); err != nil {
		return nil, err
	}
	t, err := cost.NewTracker(w.store, func() ports.Settings { return w.settings },
		cost.WithNotifier(w), cost.WithClock(func() time.Time { return w.now }))
	if err != nil {
		return nil, fmt.Errorf("suivi des coûts : %w", err)
	}
	w.tracker = t
	return t, nil
}

func (w *persistWorld) total(ctx context.Context, group ports.UsageGroup, key string) (ports.UsageTotal, error) {
	t, err := w.costs(ctx)
	if err != nil {
		return ports.UsageTotal{}, err
	}
	totals, err := t.Totals(ctx, ports.UsageQuery{Group: group})
	if err != nil {
		return ports.UsageTotal{}, fmt.Errorf("totaux : %w", err)
	}
	for _, tot := range totals {
		if tot.Key == key {
			return tot, nil
		}
	}
	return ports.UsageTotal{}, fmt.Errorf("aucune consommation pour %q : %+v", key, totals)
}

func euros(v float64) string { return strings.Replace(fmt.Sprintf("%.2f €", v), ".", ",", 1) }

func (w *persistWorld) close() {
	if w.journal != nil {
		_ = w.journal.Close()
	}
	if w.store != nil {
		_ = w.store.Close()
	}
	_ = os.RemoveAll(w.dir)
}

// migrationVersions lit les versions enregistrées directement dans le fichier.
func (w *persistWorld) migrationVersions(ctx context.Context) ([]int, error) {
	db, err := sql.Open("sqlite", "file:"+w.path())
	if err != nil {
		return nil, fmt.Errorf("lecture : %w", err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, fmt.Errorf("migrations : %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []int
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("migrations : %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func conversationWithTool(title, tool string, untrusted bool) ports.Conversation {
	at := time.Date(2026, 11, 21, 10, 40, 0, 0, time.UTC)
	origin := ports.OriginTool
	if untrusted {
		origin = ports.OriginExternal
	}
	return ports.Conversation{
		ID: "conversation", Title: title, Provider: "anthropic", Model: "claude-sonnet-5-5",
		Messages: []ports.Message{
			{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Lis la réponse d'Altis"}}},
			{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.ToolCallPart{ID: "appel", Name: tool, Args: json.RawMessage(`{"id":"42"}`)}}},
			{Role: ports.RoleTool, Origin: origin, Parts: []ports.Part{ports.ToolResultPart{CallID: "appel", Content: "Bonjour", Untrusted: untrusted}}},
			{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Altis a répondu."}}},
		},
		Contaminated: untrusted,
		CreatedAt:    at,
		UpdatedAt:    at,
	}
}

func initPersistence(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		dir, err := os.MkdirTemp("", "kleia-acceptance-")
		if err != nil {
			return ctx, fmt.Errorf("dossier temporaire : %w", err)
		}
		persist = &persistWorld{dir: dir, now: time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		persist.close()
		return ctx, err
	})

	sc.Step(`^une conversation "([^"]+)" avec un appel à l'outil "([^"]+)" et un résumé$`, func(title, tool string) {
		c := conversationWithTool(title, tool, false)
		c.Summary = &ports.Summary{Text: "L'utilisateur relance Altis.", Covers: 2, CreatedAt: c.CreatedAt}
		persist.saved = c
	})
	sc.Step(`^une conversation "([^"]+)" contaminée par un résultat non fiable$`, func(title string) {
		persist.saved = conversationWithTool(title, "email.read", true)
	})
	sc.Step(`^la conversation est enregistrée puis l'application redémarre$`, func(ctx context.Context) error {
		if err := persist.open(ctx); err != nil {
			return err
		}
		if err := persist.store.Save(ctx, persist.saved); err != nil {
			return fmt.Errorf("enregistrement : %w", err)
		}
		if err := persist.restart(ctx); err != nil {
			return err
		}
		c, err := persist.store.Load(ctx, persist.saved.ID)
		if err != nil {
			return fmt.Errorf("rechargement : %w", err)
		}
		persist.reloaded = c
		return nil
	})
	sc.Step(`^la conversation rechargée est identique à celle enregistrée$`, func() error {
		got, want := persist.reloaded, persist.saved
		if got.Summary == nil || want.Summary == nil || got.Summary.Text != want.Summary.Text || got.Summary.Covers != want.Summary.Covers {
			return fmt.Errorf("résumé = %+v, attendu %+v", got.Summary, want.Summary)
		}
		if !got.CreatedAt.Equal(want.CreatedAt) || !got.UpdatedAt.Equal(want.UpdatedAt) {
			return fmt.Errorf("dates = %v, %v", got.CreatedAt, got.UpdatedAt)
		}
		got.Summary, got.CreatedAt, got.UpdatedAt = want.Summary, want.CreatedAt, want.UpdatedAt
		if !reflect.DeepEqual(got, want) {
			return fmt.Errorf("conversation rechargée :\n%+v\nattendu :\n%+v", got, want)
		}
		return nil
	})
	sc.Step(`^la conversation rechargée est contaminée$`, func() error {
		if !persist.reloaded.Contaminated {
			return fmt.Errorf("la conversation rouverte n'est plus contaminée")
		}
		return nil
	})
	sc.Step(`^la base est créée$`, func(ctx context.Context) error {
		if err := persist.open(ctx); err != nil {
			return err
		}
		v, err := persist.migrationVersions(ctx)
		persist.versions = v
		return err
	})
	sc.Step(`^chaque migration du schéma est enregistrée avec son numéro de version$`, func() error {
		if len(persist.versions) == 0 {
			return fmt.Errorf("aucune migration enregistrée")
		}
		for i, v := range persist.versions {
			if v != i+1 {
				return fmt.Errorf("versions = %v, attendu 1, 2, 3…", persist.versions)
			}
		}
		return nil
	})
	sc.Step(`^rouvrir la base ne rejoue aucune migration$`, func(ctx context.Context) error {
		if err := persist.restart(ctx); err != nil {
			return err
		}
		v, err := persist.migrationVersions(ctx)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(v, persist.versions) {
			return fmt.Errorf("versions après réouverture = %v, avant = %v", v, persist.versions)
		}
		return nil
	})

	sc.Step(`^les conversations suivantes :$`, func(ctx context.Context, table *godog.Table) error {
		if err := persist.open(ctx); err != nil {
			return err
		}
		at := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
		for i, row := range table.Rows[1:] {
			c := ports.Conversation{
				ID: ports.ConversationID(strconv.Itoa(i)), Title: row.Cells[0].Value, CreatedAt: at, UpdatedAt: at,
				Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: row.Cells[1].Value}}}},
			}
			if err := persist.store.Save(ctx, c); err != nil {
				return fmt.Errorf("enregistrement : %w", err)
			}
		}
		return nil
	})
	sc.Step(`^un historique de (\d+) messages$`, func(ctx context.Context, n int) error {
		if err := persist.open(ctx); err != nil {
			return err
		}
		words := []string{"comité", "budget", "facture", "Altis", "Claire", "relance", "contrat", "livraison", "planning"}
		const perConv = 50
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for i := 0; i*perConv < n; i++ {
			c := ports.Conversation{ID: ports.ConversationID(fmt.Sprintf("h%d", i)), Title: fmt.Sprintf("Historique %d", i), CreatedAt: at, UpdatedAt: at}
			for j := range perConv {
				text := fmt.Sprintf("Point %d sur %s et %s avant la %s", j, words[(i+j)%len(words)], words[(i*j+3)%len(words)], words[(j+5)%len(words)])
				c.Messages = append(c.Messages, ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: text}}})
			}
			if err := persist.store.Save(ctx, c); err != nil {
				return fmt.Errorf("enregistrement : %w", err)
			}
		}
		return nil
	})
	sc.Step(`^l'utilisateur cherche "([^"]*)"$`, func(ctx context.Context, q string) error {
		start := time.Now()
		r, err := persist.store.Search(ctx, q)
		persist.elapsed = time.Since(start)
		persist.results = r
		if err != nil {
			return fmt.Errorf("recherche : %w", err)
		}
		return nil
	})
	sc.Step(`^les résultats sont, dans l'ordre : (.+)$`, func(list string) error {
		var got []string
		for _, r := range persist.results {
			got = append(got, `"`+r.Title+`"`)
		}
		if strings.Join(got, ", ") != list {
			return fmt.Errorf("résultats : %s, attendu %s", strings.Join(got, ", "), list)
		}
		return nil
	})
	sc.Step(`^les résultats arrivent en moins de (\d+) ms$`, func(ms int) error {
		if len(persist.results) == 0 {
			return fmt.Errorf("aucun résultat")
		}
		if raceEnabled {
			return nil // durée non significative sous le détecteur de concurrence
		}
		if persist.elapsed > time.Duration(ms)*time.Millisecond {
			return fmt.Errorf("recherche en %v, attendu moins de %d ms", persist.elapsed, ms)
		}
		return nil
	})

	sc.Step(`^un journal (hors mode|en mode) débogage$`, func(mode string) {
		persist.journalOpts.Debug = mode == "en mode"
	})
	sc.Step(`^un journal conservé (\d+) jours$`, func(days int) {
		persist.journalOpts.Retention = time.Duration(days) * 24 * time.Hour
	})
	sc.Step(`^l'envoi d'un email à "([^"]+)" est journalisé avec son contenu complet$`, func(ctx context.Context, to string) error {
		return persist.record(ctx, persist.now, fmt.Sprintf(`{"to":%q,"body":"Bonjour Claire"}`, to))
	})
	sc.Step(`^une action journalisée il y a (\d+) jours$`, func(ctx context.Context, days int) error {
		return persist.record(ctx, persist.now.Add(-time.Duration(days)*24*time.Hour), "")
	})
	sc.Step(`^une nouvelle action est journalisée$`, func(ctx context.Context) error {
		// Une heure plus tard : la purge périodique est due.
		persist.now = persist.now.Add(time.Hour)
		return persist.record(ctx, persist.now, "")
	})
	sc.Step(`^le journal contient l'outil, la décision, l'issue et la chaîne d'appel$`, func(ctx context.Context) error {
		e, err := persist.entries(ctx)
		if err != nil {
			return err
		}
		if len(e) != 1 || e[0].Tool != "email.send" || e[0].Decision != ports.DecisionApproved ||
			e[0].Outcome != ports.OutcomeSuccess || len(e[0].Chain) != 1 || e[0].ArgsDigest == "" {
			return fmt.Errorf("entrées : %+v", e)
		}
		return nil
	})
	sc.Step(`^le journal (ne contient pas|contient) le contenu complet$`, func(ctx context.Context, has string) error {
		e, err := persist.entries(ctx)
		if err != nil {
			return err
		}
		want := has == "contient"
		if len(e) != 1 || (len(e[0].Detail) > 0) != want {
			return fmt.Errorf("contenu complet présent = %v, attendu %v", len(e) == 1 && len(e[0].Detail) > 0, want)
		}
		return nil
	})
	sc.Step(`^le journal contient (\d+) entrées$`, func(ctx context.Context, n int) error {
		e, err := persist.entries(ctx)
		if err != nil {
			return err
		}
		if len(e) != n {
			return fmt.Errorf("%d entrées, attendu %d", len(e), n)
		}
		return nil
	})

	sc.Step(`^la grille de prix suivante, en euros par million de tokens :$`, func(table *godog.Table) error {
		for _, row := range table.Rows[1:] {
			in, err1 := strconv.ParseFloat(row.Cells[2].Value, 64)
			out, err2 := strconv.ParseFloat(row.Cells[3].Value, 64)
			if err1 != nil || err2 != nil {
				return fmt.Errorf("prix illisibles : %v", row.Cells)
			}
			p := row.Cells[0].Value
			persist.settings.Providers = append(persist.settings.Providers, ports.ProviderConfig{ID: p, Kind: p})
			persist.settings.Pricing = append(persist.settings.Pricing, ports.PriceRule{Provider: p, Model: row.Cells[1].Value, InputPerM: in, OutputPerM: out})
		}
		return nil
	})
	sc.Step(`^un fournisseur local "([^"]+)" à l'adresse "([^"]+)"$`, func(id, url string) {
		persist.settings.Providers = append(persist.settings.Providers, ports.ProviderConfig{ID: id, Kind: "openai", BaseURL: url})
	})
	sc.Step(`^un budget mensuel de (\d+) €$`, func(limit int) {
		persist.settings.Budget = &ports.BudgetConfig{MonthlyLimit: float64(limit), Currency: "EUR"}
	})
	sc.Step(`^la conversation "([^"]+)" consomme (\d+) tokens en entrée et (\d+) en sortie avec "([^"]+)" "([^"]+)"$`,
		func(ctx context.Context, conv string, in, out int, provider, model string) error {
			t, err := persist.costs(ctx)
			if err != nil {
				return err
			}
			if err := t.Record(ctx, ports.ConversationID(conv), provider, model, ports.Usage{InputTokens: in, OutputTokens: out}); err != nil {
				return fmt.Errorf("enregistrement : %w", err)
			}
			return nil
		})
	sc.Step(`^la consommation de "([^"]+)" est de (\d+) tokens en entrée et (\d+) en sortie$`, func(ctx context.Context, provider string, in, out int) error {
		tot, err := persist.total(ctx, ports.GroupProvider, provider)
		if err != nil {
			return err
		}
		if tot.InputTokens != in || tot.OutputTokens != out {
			return fmt.Errorf("%d tokens en entrée et %d en sortie", tot.InputTokens, tot.OutputTokens)
		}
		return nil
	})
	sc.Step(`^la consommation du modèle "([^"]+)" coûte (.+)$`, func(ctx context.Context, model, want string) error {
		tot, err := persist.total(ctx, ports.GroupModel, model)
		if err != nil {
			return err
		}
		if got := euros(tot.Cost); got != want || tot.Unpriced != 0 {
			return fmt.Errorf("coût %s (%d échanges sans prix), attendu %s", got, tot.Unpriced, want)
		}
		return nil
	})
	sc.Step(`^aucune alerte de budget n'est envoyée$`, func() error {
		if len(persist.alerts) != 0 {
			return fmt.Errorf("alertes : %+v", persist.alerts)
		}
		return nil
	})
	sc.Step(`^une seule alerte de budget est envoyée$`, func() error {
		if len(persist.alerts) != 1 || persist.alerts[0].Source != "budget" {
			return fmt.Errorf("alertes : %+v", persist.alerts)
		}
		return nil
	})
	sc.Step(`^l'alerte ne mentionne que les montants$`, func() error {
		a := persist.alerts[0]
		for key, value := range a.Params {
			if key != "spent" && key != "limit" && key != "currency" || strings.Contains(value, "Relances") || strings.Contains(value, "claude") {
				return fmt.Errorf("alerte : %+v", a.Params)
			}
		}
		if a.Params["currency"] != "EUR" {
			return fmt.Errorf("alerte : %+v", a.Params)
		}
		return nil
	})
}
