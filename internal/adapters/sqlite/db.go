package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // pilote database/sql « sqlite »
)

// ErrTooRecent reports a database created by a newer version of
// the application: its migrations are unknown, it is left unmodified.
var ErrTooRecent = errors.New("sqlite: database created by a newer version of the application")

// migration moves the schema to the next version. A published migration
// is never modified: a schema change adds a new one.
type migration struct {
	name string
	sql  string
}

// open opens (or creates) a database and applies its migrations.
func open(ctx context.Context, path string, migrations []migration) (*sql.DB, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("sqlite: %w", err)
		}
	}
	values := url.Values{}
	values.Add("_pragma", "foreign_keys(1)")
	values.Add("_pragma", "busy_timeout(5000)")
	values.Add("_pragma", "journal_mode(WAL)")
	values.Add("_pragma", "synchronous(NORMAL)")
	database, err := sql.Open("sqlite", "file:"+path+"?"+values.Encode())
	if err != nil {
		return nil, fmt.Errorf("sqlite: ouverture de %s: %w", path, err)
	}
	if path == ":memory:" {
		// Each connection would have its own in-memory database.
		database.SetMaxOpenConns(1)
	}
	if err := migrate(ctx, database, migrations); err != nil {
		_ = database.Close()
		return nil, err
	}
	return database, nil
}

// migrate applies the missing migrations, each in its own transaction.
func migrate(ctx context.Context, database *sql.DB, migrations []migration) error {
	if _, err := database.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT    NOT NULL,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("sqlite: migrations table: %w", err)
	}
	current, err := schemaVersion(ctx, database)
	if err != nil {
		return err
	}
	if current > len(migrations) {
		return fmt.Errorf("%w (schema %d, known up to %d)", ErrTooRecent, current, len(migrations))
	}
	for i := current; i < len(migrations); i++ {
		migration := migrations[i]
		if err := apply(ctx, database, i+1, migration); err != nil {
			return fmt.Errorf("sqlite: migration %d (%s): %w", i+1, migration.name, err)
		}
	}
	return nil
}

func apply(ctx context.Context, database *sql.DB, version int, migration migration) error {
	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	if _, err := transaction.ExecContext(ctx, migration.sql); err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	if _, err := transaction.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
		version, migration.name, time.Now().UnixNano()); err != nil {
		return fmt.Errorf("version: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("validation: %w", err)
	}
	return nil
}

func schemaVersion(ctx context.Context, database *sql.DB) (int, error) {
	var version sql.NullInt64
	if err := database.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		return 0, fmt.Errorf("sqlite: schema version: %w", err)
	}
	return int(version.Int64), nil
}

func unixNano(moment time.Time) int64 {
	if moment.IsZero() {
		return 0
	}
	return moment.UnixNano()
}

func fromUnixNano(nanoseconds int64) time.Time {
	if nanoseconds == 0 {
		return time.Time{}
	}
	return time.Unix(0, nanoseconds)
}
