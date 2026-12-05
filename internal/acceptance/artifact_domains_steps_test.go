package acceptance_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the domains a page reads from (F7-12, ADR 0088, ADR 0079), in
// the world of the brokered request: the viewer's answers are
// ArtifactService.ApproveDomain, its list and revoke Domains and
// RevokeDomain, for the current opening; "don't ask again" is an allow rule
// on artifact.fetch bounded by the domains kind, saved in the user's
// settings, read back from config.yaml; Settings › Permissions is the real
// SettingsService over the same settings.

// artifactHostsVersion is the schema version of kleia.db that created the
// table of the hosts a page remembered (F7-5).
const artifactHostsVersion = 16

// artifactHostsSchema is that table, as version 16 created it.
const artifactHostsSchema = `CREATE TABLE IF NOT EXISTS artifact_hosts (
	hash       TEXT    NOT NULL,
	host       TEXT    NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (hash, host)
)`

// domainsOf are the domains the current opening may read from, by scope
// (wails.DomainByRule or wails.DomainThisTime).
func (world *brokeredWorld) domainsOf(ctx context.Context) (map[string]string, error) {
	domains, err := world.service.Domains(ctx, world.session.ID)
	if err != nil {
		return nil, fmt.Errorf("the domains of the opening: %w", err)
	}
	scopes := map[string]string{}
	for _, domain := range domains {
		scopes[domain.Domain] = domain.Scope
	}
	return scopes, nil
}

// domainErrorCode checks that err carries code, and the param of key when given.
func domainErrorCode(err error, code, key, value string) error {
	coded, ok := errcode.As(err)
	if !ok || string(coded.Code) != code {
		return fmt.Errorf("the error is %w, want the code %q", err, code)
	}
	if key != "" && coded.Params[key] != value {
		return fmt.Errorf("the error %s has the params %v, want %s=%q", code, coded.Params, key, value)
	}
	return nil
}

func initApprovedDomains(sc *godog.ScenarioContext, current func() *artifactWorld, brokered func() *brokeredWorld) {
	// The user's answers in the viewer.
	step(sc, `^the user allows "([^"]+)" and is not to be asked again$`, func(ctx context.Context, host string) {
		world := brokered()
		world.approveErr = world.service.ApproveDomain(ctx, world.session.ID, host, wails.ApprovalAlways)
	})
	step(sc, `^the user said not to ask again about "([^"]+)" from "([^"]+)"$`, func(ctx context.Context, host, name string) error {
		world := brokered()
		if err := world.open(ctx, current(), name); err != nil {
			return err
		}
		return world.service.ApproveDomain(ctx, world.session.ID, host, wails.ApprovalAlways)
	})
	step(sc, `^the user revokes "([^"]+)" in the viewer$`, func(ctx context.Context, domain string) error {
		world := brokered()
		return world.service.RevokeDomain(ctx, world.session.ID, domain)
	})
	step(sc, `^the approval is refused with "([^"]+)"$`, func(code string) error {
		return domainErrorCode(brokered().approveErr, code, "", "")
	})

	// Settings › Permissions.
	savePermission := func(pattern string, level ports.PermissionLevel, domains string, forbiddenOutside bool) error {
		world := brokered()
		settings := wails.NewSettingsService(world.settings(current()), nil, nil, nil)
		constraints := &wails.ConstraintsView{Domains: entries(domains)}
		if forbiddenOutside {
			constraints.Outside = string(ports.LevelForbidden)
		}
		return settings.SavePermissions([]wails.PermissionView{{Pattern: pattern, Level: string(level), Constraints: constraints}})
	}
	step(sc, `^the user saves in Settings › Permissions a rule allowing "([^"]+)" within the domains "([^"]+)"$`, func(pattern, domains string) {
		brokered().saveErr = savePermission(pattern, ports.LevelAuto, domains, false)
	})
	step(sc, `^the user allowed in Settings › Permissions "([^"]+)" within the domains "([^"]+)"(, forbidden outside)?$`,
		func(pattern, domains, outside string) error {
			return savePermission(pattern, ports.LevelAuto, domains, outside != "")
		})
	step(sc, `^the user's rule for "([^"]+)" confirms within the domains "([^"]+)", forbidden outside$`, func(pattern, domains string) error {
		return savePermission(pattern, ports.LevelConfirm, domains, true)
	})
	step(sc, `^the user's permissions still confirm "([^"]+)" within the domains "([^"]+)", forbidden outside$`,
		func(ctx context.Context, pattern, domains string) error {
			rules, err := brokered().settings(current()).saved(ctx)
			if err != nil {
				return err
			}
			want := ports.PermissionRule{Pattern: pattern, Level: ports.LevelConfirm,
				Constraints: &ports.Constraints{Domains: entries(domains), Outside: ports.LevelForbidden}}
			if len(rules) != 1 || rules[0].Pattern != want.Pattern || rules[0].Level != want.Level || rules[0].Constraints == nil ||
				!slices.Equal(rules[0].Constraints.Domains, want.Constraints.Domains) || rules[0].Constraints.Outside != want.Constraints.Outside {
				return fmt.Errorf("the user's permissions are %+v, want only %+v", rules, want)
			}
			return nil
		})
	step(sc, `^the conversation "([^"]+)" has its own rule confirming "([^"]+)"$`, func(id, pattern string) {
		current().permissions.Set(ports.ConversationID(id), ports.PermissionRule{Pattern: pattern, Level: ports.LevelConfirm})
	})
	step(sc, `^the save is refused with "([^"]+)" for the domain "([^"]+)"$`, func(code, domain string) error {
		return domainErrorCode(brokered().saveErr, code, "domain", domain)
	})

	// The user's rules, as config.yaml holds them.
	step(sc, `^the user's permissions allow "([^"]+)" within the domains "([^"]+)"$`, func(ctx context.Context, pattern, domains string) error {
		rules, err := brokered().settings(current()).saved(ctx)
		if err != nil {
			return err
		}
		for _, rule := range rules {
			if rule.Pattern == pattern && rule.Level == ports.LevelAuto && rule.Constraints != nil &&
				slices.Equal(rule.Constraints.Domains, entries(domains)) {
				return nil
			}
		}
		return fmt.Errorf("no rule allows %s within the domains %q: %+v", pattern, domains, rules)
	})
	step(sc, `^the user's permissions hold no rule for "([^"]+)"$`, func(ctx context.Context, pattern string) error {
		rules, err := brokered().settings(current()).saved(ctx)
		if err != nil {
			return err
		}
		for _, rule := range rules {
			if rule.Pattern == pattern {
				return fmt.Errorf("the user's permissions hold %+v", rule)
			}
		}
		return nil
	})

	// The page's requests, seen from the viewer.
	step(sc, `^the page was refused "([^"]+)", the viewer asking the user about "([^"]+)" of the domain "([^"]+)"$`,
		func(ctx context.Context, address, host, domain string) error {
			result := brokered().read(ctx, address)
			if err := fetchRefused(result, "artifact.fetch_refused", host); err != nil {
				return err
			}
			if result.Domain != domain {
				return fmt.Errorf("the viewer asks about the domain %q, want %q", result.Domain, domain)
			}
			return nil
		})
	step(sc, `^the viewer is not offered "don't ask again"$`, func() error {
		if result := brokered().result; result.Always {
			return fmt.Errorf("the viewer is offered \"don't ask again\": %+v", result)
		}
		return nil
	})
	step(sc, `^the viewer is offered no domain to allow for good$`, func() error {
		if result := brokered().result; result.Always || result.Domain != "" {
			return fmt.Errorf("the viewer is offered a domain: %+v", result)
		}
		return nil
	})
	step(sc, `^reading "([^"]+)" is refused with "([^"]+)"$`, func(ctx context.Context, address, code string) error {
		return fetchRefused(brokered().read(ctx, address), code, "")
	})
	step(sc, `^reading "([^"]+)" needs no question$`, func(ctx context.Context, address string) error {
		if err := fetchSucceeded(brokered().read(ctx, address)); err != nil {
			return err
		}
		for _, request := range current().approver.Requests() {
			if request.Tool == artifactFetchTool {
				return fmt.Errorf("the thread asked the user to confirm %s: %+v", request.Tool, request)
			}
		}
		return nil
	})
	step(sc, `^reading "([^"]+)" (?:still )?asks the user about "([^"]+)"$`, func(ctx context.Context, address, host string) error {
		return fetchRefused(brokered().read(ctx, address), "artifact.fetch_refused", host)
	})

	// "This page can read from".
	step(sc, `^this opening of the page can read from "([^"]+)" by a rule$`, func(ctx context.Context, domain string) error {
		scopes, err := brokered().domainsOf(ctx)
		if err != nil {
			return err
		}
		if len(scopes) != 1 || scopes[domain] != wails.DomainByRule {
			return fmt.Errorf("the page can read from %v, want %q by a rule", scopes, domain)
		}
		return nil
	})
	step(sc, `^this opening of the page can read from no domain$`, func(ctx context.Context) error {
		scopes, err := brokered().domainsOf(ctx)
		if err != nil {
			return err
		}
		if len(scopes) > 0 {
			return fmt.Errorf("the page can read from %v", scopes)
		}
		return nil
	})

	// kleia.db as F7-5 left it.
	databasePath := func() string { return filepath.Join(current().root, "kleia.db") }
	step(sc, `^a kleia\.db in which a page remembered the host "([^"]+)", as F7-5 left it$`, func(ctx context.Context, host string) error {
		store, err := sqlite.Open(ctx, databasePath())
		if err != nil {
			return err
		}
		if err := store.Close(); err != nil {
			return err
		}
		database, err := sql.Open("sqlite", "file:"+databasePath())
		if err != nil {
			return err
		}
		defer func() { _ = database.Close() }()
		// The schema as version 16 left it: the table back, holding an
		// approval, without what later migrations added, and none of them
		// recorded.
		for _, statement := range []struct {
			query     string
			arguments []any
		}{
			{query: artifactHostsSchema},
			{query: `ALTER TABLE conversations DROP COLUMN title_by_user`},
			{query: `INSERT INTO artifact_hosts (hash, host, created_at) VALUES ('page-hash', ?, 0)`, arguments: []any{host}},
			{query: `DELETE FROM schema_migrations WHERE version > ?`, arguments: []any{artifactHostsVersion}},
		} {
			if _, err := database.ExecContext(ctx, statement.query, statement.arguments...); err != nil {
				return fmt.Errorf("writing the F7-5 kleia.db: %w", err)
			}
		}
		return nil
	})
	step(sc, `^Kleia opens that kleia\.db$`, func(ctx context.Context) error {
		store, err := sqlite.Open(ctx, databasePath())
		if err != nil {
			return err
		}
		return store.Close()
	})
	step(sc, `^kleia\.db keeps no table of the hosts pages remembered$`, func(ctx context.Context) error {
		database, err := sql.Open("sqlite", "file:"+databasePath())
		if err != nil {
			return err
		}
		defer func() { _ = database.Close() }()
		var count int
		err = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'artifact_hosts'`).Scan(&count)
		if err != nil {
			return errors.Join(errors.New("reading the schema of kleia.db"), err)
		}
		if count != 0 {
			return errors.New("kleia.db still keeps the table artifact_hosts")
		}
		return nil
	})
}
