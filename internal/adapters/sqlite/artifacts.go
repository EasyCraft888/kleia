package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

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
