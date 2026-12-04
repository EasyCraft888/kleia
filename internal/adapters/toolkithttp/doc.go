// Package toolkithttp is the toolkit gateway's one HTTP route (ADR 0097):
// GET /health, which tells without a key whether the gateway and each of
// its upstreams answer, so that anyone can check a toolkit with curl.
//
// It is the only HTTP route the gateway serves, and it stays the only
// one: everything else the gateway does is gRPC (ADR 0084). Any other
// path is 404; add a capability to kleia.toolkit.v1, never a route here.
//
// The route has a port of its own (KLEIA_TOOLKIT_HEALTH_LISTEN, :8766):
// the gRPC port serves gRPC only, and the proxy in front of the gateway
// sends /health, and nothing else, to this one.
package toolkithttp
