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

// ErrTooRecent signale une base créée par une version plus récente de
// l'application : ses migrations sont inconnues, elle n'est pas modifiée.
var ErrTooRecent = errors.New("sqlite : base créée par une version plus récente de l'application")

// migration fait passer le schéma à la version suivante. Une migration
// publiée n'est jamais modifiée : un changement de schéma en ajoute une.
type migration struct {
	name string
	sql  string
}

// open ouvre (ou crée) une base et applique ses migrations.
func open(ctx context.Context, path string, migrations []migration) (*sql.DB, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("sqlite : %w", err)
		}
	}
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("sqlite : ouverture de %s : %w", path, err)
	}
	if path == ":memory:" {
		// Chaque connexion aurait sa propre base en mémoire.
		db.SetMaxOpenConns(1)
	}
	if err := migrate(ctx, db, migrations); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// migrate applique les migrations manquantes, chacune dans sa transaction.
func migrate(ctx context.Context, db *sql.DB, migrations []migration) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT    NOT NULL,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("sqlite : table des migrations : %w", err)
	}
	current, err := schemaVersion(ctx, db)
	if err != nil {
		return err
	}
	if current > len(migrations) {
		return fmt.Errorf("%w (schéma %d, connu jusqu'à %d)", ErrTooRecent, current, len(migrations))
	}
	for i := current; i < len(migrations); i++ {
		m := migrations[i]
		if err := apply(ctx, db, i+1, m); err != nil {
			return fmt.Errorf("sqlite : migration %d (%s) : %w", i+1, m.name, err)
		}
	}
	return nil
}

func apply(ctx context.Context, db *sql.DB, version int, m migration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("transaction : %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, m.sql); err != nil {
		return fmt.Errorf("schéma : %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
		version, m.name, time.Now().UnixNano()); err != nil {
		return fmt.Errorf("version : %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("validation : %w", err)
	}
	return nil
}

func schemaVersion(ctx context.Context, db *sql.DB) (int, error) {
	var v sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&v); err != nil {
		return 0, fmt.Errorf("sqlite : version du schéma : %w", err)
	}
	return int(v.Int64), nil
}

func nanos(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

func fromNanos(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}
