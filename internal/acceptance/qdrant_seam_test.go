package acceptance_test

import (
	"time"

	"google.golang.org/grpc"

	"github.com/easycraft/kleia/internal/adapters/qdrant"
	"github.com/easycraft/kleia/internal/ports"
)

// E38-11 seam: the only place the steps reach what E38-11 creates, the
// Qdrant knowledge index (internal/adapters/qdrant), which the toolkit
// gateway keeps its indexes on. Nothing else in the steps names the
// package.

// qdrantRig is what Kleia is given to reach a Qdrant server.
type qdrantRig struct {
	url string // the server's gRPC address, e.g. http://127.0.0.1:6334
	// apiKey is the keychain reference of the server's key; empty for a
	// server without a key.
	apiKey  ports.SecretRef
	secrets ports.Secrets
	// collection is the collection's name; empty for the default, "kleia".
	collection string
	// dial reaches the fake server's in-memory listener; nil for a real
	// server.
	dial []grpc.DialOption
	now  func() time.Time
}

// openQdrantIndex opens the Qdrant knowledge index on rig.
func openQdrantIndex(rig qdrantRig) (ports.KnowledgeIndex, error) {
	return qdrant.New(qdrant.Options{URL: rig.url, APIKey: rig.apiKey,
		Secrets: rig.secrets, Collection: rig.collection, DialOptions: rig.dial,
		Now: rig.now})
}
