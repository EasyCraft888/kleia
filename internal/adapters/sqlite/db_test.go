package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

var branchMigrations = []migration{
	{name: "notes", sql: `CREATE TABLE notes (id TEXT PRIMARY KEY)`},
	{name: "artifacts", sql: `CREATE TABLE artifacts (id TEXT PRIMARY KEY)`},
	{name: "tags", sql: `CREATE TABLE tags (id TEXT PRIMARY KEY)`},
}

func openMigrated(t *testing.T, path string, migrations []migration) *sql.DB {
	t.Helper()
	database, err := open(context.Background(), path, migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func appliedMigrations(t *testing.T, database *sql.DB) []string {
	t.Helper()
	rows, err := database.QueryContext(context.Background(), `SELECT name FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return names
}

func tableNames(t *testing.T, database *sql.DB) []string {
	t.Helper()
	rows, err := database.QueryContext(context.Background(), `SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return names
}

func TestMatchingMigrationsApplyTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "matching.db")
	database := openMigrated(t, path, branchMigrations[:1])
	_ = database.Close()

	reopened := openMigrated(t, path, branchMigrations)
	if got, want := appliedMigrations(t, reopened), []string{"notes", "artifacts", "tags"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("applied = %v, want %v", got, want)
	}
	if got, want := tableNames(t, reopened), []string{"artifacts", "notes", "schema_migrations", "tags"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("tables = %v, want %v", got, want)
	}
}

func TestDivergedDatabaseIsRefusedUntouched(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "diverged.db")
	diverged := []migration{
		branchMigrations[0],
		{name: "no conversation summary", sql: `CREATE TABLE summaries (id TEXT PRIMARY KEY)`},
	}
	database := openMigrated(t, path, diverged)
	wantApplied := appliedMigrations(t, database)
	wantTables := tableNames(t, database)
	_ = database.Close()

	if _, err := open(ctx, path, branchMigrations); !errors.Is(err, ErrSchemaDiverged) {
		t.Fatalf("error = %v, want ErrSchemaDiverged", err)
	}
	reopened := openMigrated(t, path, diverged)
	if got := appliedMigrations(t, reopened); !reflect.DeepEqual(got, wantApplied) {
		t.Fatalf("applied = %v, want %v", got, wantApplied)
	}
	if got := tableNames(t, reopened); !reflect.DeepEqual(got, wantTables) {
		t.Fatalf("tables = %v, want %v", got, wantTables)
	}
}

func TestNewerDatabaseIsStillTooRecent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "newer.db")
	database := openMigrated(t, path, branchMigrations)
	_ = database.Close()

	if _, err := open(context.Background(), path, branchMigrations[:2]); !errors.Is(err, ErrTooRecent) {
		t.Fatalf("error = %v, want ErrTooRecent", err)
	}
}
