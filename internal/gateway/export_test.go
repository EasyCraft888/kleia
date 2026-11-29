package gateway

// Exported for the tests.
var CollectionFor = collectionFor

// Watched is how many jobs g's watches hold (0 without jobs).
func Watched(g *Gateway) int {
	if g.jobs == nil {
		return 0
	}
	return g.jobs.watched()
}
