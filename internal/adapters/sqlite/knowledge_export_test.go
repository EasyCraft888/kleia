package sqlite

import (
	"context"
	"testing"
)

// countVectors is the number of vectors in the knowledge index (tests).
func countVectors(t *testing.T, k *Knowledge) int {
	t.Helper()
	var n int
	if err := k.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM chunks_vec`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// CountVectors exposes countVectors to the external tests.
var CountVectors = countVectors
