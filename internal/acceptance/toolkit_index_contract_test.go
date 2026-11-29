package acceptance_test

import (
	"context"
	"os"
	"testing"
)

// toolkitIndexStore is the toolkit's index of one installation, through
// the real gateway on an in-memory listener, over the fake Qdrant gRPC
// server of E44-1: the store of the contract run through the toolkit
// (E45-5). Every value of the contract crosses the wire both ways.
func toolkitIndexStore(_ context.Context, w *knowledgeIndexWorld) error {
	fake := newQdrantFake("")
	w.closers = append(w.closers, fake.close)
	g, err := startGateway(nil)
	if err != nil {
		return err
	}
	g.index = fake
	if err := g.moveTo(g.addr); err != nil {
		return err
	}
	w.closers = append(w.closers, func() error { g.Close(); return nil })
	client := indexClient("6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b", nil)
	w.closers = append(w.closers, client.Close)
	w.index = client.Index(toolkitAt(g))
	return nil
}

// TestKnowledgeIndexContractThroughTheToolkit runs the E16-2 contract of
// the knowledge index on the toolkit's index: the same scenarios as on the
// SQLite and Qdrant indexes (E45-5).
func TestKnowledgeIndexContractThroughTheToolkit(t *testing.T) {
	if status := runKnowledgeContract(t, toolkitIndexStore, os.Stdout); status != 0 {
		t.Fatalf("the knowledge index contract fails through the toolkit (status %d)", status)
	}
}
