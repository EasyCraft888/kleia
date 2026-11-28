package toolkitgrpc

// Exported for the tests.
var (
	Batches    = batches
	DialTarget = dialTarget
)

const MaxBatchBytes = maxBatchBytes

// Exported for the tests of the index (E45-5).
var ChunkBatches = chunkBatches

const MaxUpsertBatch = maxUpsertBatch

// Conn is a connection of the client to t's gateway, for the tests that
// call a method no client RPC calls yet (a stream).
var Conn = (*Client).unkeyed
