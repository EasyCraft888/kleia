package sqlite

import (
	"context"
	"testing"
)

// countVectors is the number of vectors in the knowledge index (tests).
func countVectors(t *testing.T, knowledge *Knowledge) int {
	t.Helper()
	var count int
	if err := knowledge.database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM chunks_vec`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// CountVectors exposes countVectors to the external tests.
var CountVectors = countVectors
