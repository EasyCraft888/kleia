package toolkitgrpc

// Exported for the tests.
var (
	Batches    = batches
	DialTarget = dialTarget
)

const MaxBatchBytes = maxBatchBytes

// Exported for the tests of the index (E45-5).
var (
	CanonicalUUID = canonicalUUID
	ChunkBatches  = chunkBatches
)

const MaxUpsertBatch = maxUpsertBatch
