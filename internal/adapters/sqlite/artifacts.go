package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.ArtifactStore = (*Store)(nil)

const artifactColumns = `id, path, kind, conversation_id, hash, contaminated, created_at, updated_at`

// SaveArtifact implements ports.ArtifactStore. The conversation need not be
// saved yet: Delete removes its records with it.
func (store *Store) SaveArtifact(ctx context.Context, artifact ports.Artifact) error {
	_, err := store.database.ExecContext(ctx, `INSERT INTO artifacts (`+artifactColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		artifact.ID, artifact.Path, string(artifact.Kind), string(artifact.Conversation), artifact.Hash, artifact.Contaminated,
		unixNano(artifact.CreatedAt), unixNano(artifact.UpdatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: artifact %s: %w", artifact.Path, err)
	}
	return nil
}

// UpdateArtifact implements ports.ArtifactStore: the record's path, kind,
// conversation and creation stay.
func (store *Store) UpdateArtifact(ctx context.Context, artifact ports.Artifact) error {
	result, err := store.database.ExecContext(ctx, `UPDATE artifacts SET hash = ?, contaminated = ?, updated_at = ? WHERE id = ?`,
		artifact.Hash, artifact.Contaminated, unixNano(artifact.UpdatedAt), artifact.ID)
	if err != nil {
		return fmt.Errorf("sqlite: artifact %s: %w", artifact.ID, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: artifact %s: %w", artifact.ID, err)
	}
	if count == 0 {
		return fmt.Errorf("sqlite: artifact %s: %w", artifact.ID, ports.ErrArtifactNotFound)
	}
	return nil
}

// Artifact implements ports.ArtifactStore.
func (store *Store) Artifact(ctx context.Context, id string) (ports.Artifact, error) {
	return store.artifact(ctx, `SELECT `+artifactColumns+` FROM artifacts WHERE id = ?`, id)
}

// ArtifactByPath implements ports.ArtifactStore: the latest record of the
// path, when a file was made again where a deleted one was.
func (store *Store) ArtifactByPath(ctx context.Context, path string) (ports.Artifact, error) {
	return store.artifact(ctx, `SELECT `+artifactColumns+` FROM artifacts WHERE path = ? ORDER BY updated_at DESC, rowid DESC LIMIT 1`, path)
}

func (store *Store) artifact(ctx context.Context, query, key string) (ports.Artifact, error) {
	var (
		artifact             ports.Artifact
		kind, conversation   string
		createdAt, updatedAt int64
	)
	err := store.database.QueryRowContext(ctx, query, key).Scan(&artifact.ID, &artifact.Path, &kind, &conversation,
		&artifact.Hash, &artifact.Contaminated, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.Artifact{}, fmt.Errorf("sqlite: artifact %s: %w", key, ports.ErrArtifactNotFound)
	}
	if err != nil {
		return ports.Artifact{}, fmt.Errorf("sqlite: artifact %s: %w", key, err)
	}
	artifact.Kind = ports.ArtifactKind(kind)
	artifact.Conversation = ports.ConversationID(conversation)
	artifact.CreatedAt, artifact.UpdatedAt = fromUnixNano(createdAt), fromUnixNano(updatedAt)
	return artifact, nil
}

var _ ports.ArtifactHostStore = (*Store)(nil)

// ApproveArtifactHost implements ports.ArtifactHostStore.
func (store *Store) ApproveArtifactHost(ctx context.Context, hash, host string, at time.Time) error {
	_, err := store.database.ExecContext(ctx, `INSERT INTO artifact_hosts (hash, host, created_at) VALUES (?, ?, ?)
		ON CONFLICT (hash, host) DO NOTHING`, hash, host, unixNano(at))
	if err != nil {
		return fmt.Errorf("sqlite: artifact host %s: %w", host, err)
	}
	return nil
}

// ArtifactHosts implements ports.ArtifactHostStore.
func (store *Store) ArtifactHosts(ctx context.Context, hash string) ([]string, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT host FROM artifact_hosts WHERE hash = ? ORDER BY host`, hash)
	if err != nil {
		return nil, fmt.Errorf("sqlite: artifact hosts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	hosts := []string{}
	for rows.Next() {
		var host string
		if err := rows.Scan(&host); err != nil {
			return nil, fmt.Errorf("sqlite: artifact hosts: %w", err)
		}
		hosts = append(hosts, host)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: artifact hosts: %w", err)
	}
	return hosts, nil
}

// RevokeArtifactHost implements ports.ArtifactHostStore.
func (store *Store) RevokeArtifactHost(ctx context.Context, hash, host string) error {
	if _, err := store.database.ExecContext(ctx, `DELETE FROM artifact_hosts WHERE hash = ? AND host = ?`, hash, host); err != nil {
		return fmt.Errorf("sqlite: artifact host %s: %w", host, err)
	}
	return nil
}
