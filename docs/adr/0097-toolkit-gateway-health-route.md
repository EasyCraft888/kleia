# 0097 – One HTTP route on the toolkit gateway: GET /health, on its own port

- Status: accepted
- Date: 2026-12-04
- Cites: [0084](0084-toolkit-gateway-over-grpc.md), [0093](0093-toolkit-on-a-standalone-vm.md)
- Extends: [0084](0084-toolkit-gateway-over-grpc.md)

## Context

[ADR 0084](0084-toolkit-gateway-over-grpc.md) made the gateway gRPC only:
its former `GET /health` became `grpc.health.v1`. Two things are missing
since.

- **Nobody can check a toolkit without a gRPC client.** Setting up a
  server, one wants to know from any machine whether the toolkit answers:
  `curl` cannot ask `grpc.health.v1`.
- **The gateway's health says nothing of its upstreams.** It is `SERVING`
  as soon as the gateway listens. A docling or a speaches that is down is
  found only when a job fails; Docker's own healthchecks are visible on
  the server alone (`docker compose ps`).

## Decision

- **The gateway serves one HTTP route, `GET /health`** (and `HEAD`),
  without a key. It answers `200` when the gateway and every configured
  upstream answer, `503` when one does not, with the same JSON body
  either way:

  ```json
  { "status": "down", "upstreams": { "docling": "ok", "speaches": "down", "redis": "ok" } }
  ```

- **It is the only HTTP route of the gateway, and it stays the only
  one.** Every capability, and everything a client of Kleia needs, is a
  gRPC method of `kleia.toolkit.v1`. Any other path is `404`, any other
  method `405`; a test holds it
  (`TestHealthIsTheOnlyRoute`). Adding a second route is a new decision
  that supersedes this one, not a change to make in passing.
- **It has a port of its own**, `KLEIA_TOOLKIT_HEALTH_LISTEN` (`:8766`).
  The gRPC port (`:8765`) keeps serving gRPC only, on grpc-go's own
  transport. The proxy in front of the gateway sends the path `/health`,
  and nothing else, to that port: the route is reached at the toolkit's
  public address (`https://<domain>/health`); on this computer it is
  `http://127.0.0.1:8766/health`.
- **The HTTP side is one isolated inbound adapter**,
  `internal/adapters/toolkithttp`. It reaches the core through one method,
  `Gateway.Health`, and the core knows nothing of HTTP.
- **The core probes the upstreams through `gateway.HealthProbe`**, a name
  and a check, built by `cmd/toolkit-gateway` for each configured
  upstream: the upstream's own health route for llama-server, docling,
  pandoc and speaches (the ones of `compose.yaml`'s healthchecks), a
  `PING` for Redis, a connection for Qdrant. The probes run at once,
  within 3 seconds.
- **The answer names the upstreams and nothing else**: no address, no
  version, no reason. Why a probe failed goes to the gateway's log.
- **The upstreams are probed once per 5 seconds at most**, however often
  the route is asked: it is open to anyone, and must not be a way to load
  the upstreams.
- `grpc.health.v1` is unchanged: `SERVING` once the gateway listens. It
  is what Kleia asks, and tells that the gateway is there.

## Consequences

- `curl https://<domain>/health` tells from anywhere whether a toolkit is
  up, and which upstream is not.
- The gateway listens on two ports. `compose.yaml` publishes the second
  on loopback; `compose.vm.yaml` (Caddy) and `compose.dokploy.yaml`
  (Traefik) route `/health` to it. A deployment behind another proxy adds
  the same rule, or the route is not reachable from outside.
- The names of the upstreams of a toolkit, and whether each is up, are
  public to whoever knows its address. Nothing else is.
- Kleia does not read the route: its settings still tell only whether the
  gateway answers. Showing which capability is down in Kleia would go
  through gRPC, not through this route.
- Rejected: serving the route on the gRPC port. It needs either grpc-go
  behind `net/http` (another HTTP/2 transport for every call) or a
  listener that sorts the connections by their first bytes; a second port
  leaves the gRPC side untouched.
- Rejected: hardware usage (CPU, memory, GPU memory) in the answer. The
  gateway's container sees neither the GPU nor, on some hosts, the
  server's own counters; it would need a companion with access to the
  GPU, and is not health.
