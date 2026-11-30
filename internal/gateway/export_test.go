package gateway

// Exported for the tests.
var CollectionFor = collectionFor

// Watched is how many jobs gateway's watches hold (0 without jobs).
func Watched(gateway *Gateway) int {
	if gateway.engine == nil {
		return 0
	}
	return gateway.engine.watched()
}
