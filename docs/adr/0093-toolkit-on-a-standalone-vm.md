# 0093 – The toolkit on a standalone VM: Compose and Caddy, no orchestrator

- Status: accepted
- Date: 2026-12-04
- Cites: [0065](0065-self-hosted-toolkit.md), [0084](0084-toolkit-gateway-over-grpc.md)
- Extends: § Deployment of [0084](0084-toolkit-gateway-over-grpc.md)

## Context

The toolkit's only server deployment is Dokploy (ADR 0084 § Deployment):
`compose.dokploy.yaml` joins Dokploy's external `dokploy-network` and
relies on its Traefik for TLS. Document conversion, transcription and
embeddings are much faster on a GPU (`compose.gpu.yaml` swaps them for
their CUDA builds), and GPU VMs are rented from whichever cloud has them:
we want to start one, run one script, and have a toolkit on a domain,
without installing Dokploy on each VM.

Docling is the bottleneck under load and may need several containers.
That raised the question of an orchestrator: Docker Swarm (what Dokploy
uses for its applications) or Kubernetes (minikube, k3s).

## Decision

- **Docker Compose stays the runtime.** Dokploy already deploys the
  toolkit with `docker compose`, not Swarm, so a VM without it loses no
  setting. A third delta, `compose.vm.yaml`, sits next to
  `compose.dokploy.yaml`: the same gateway delta (published image,
  required key, Qdrant always on), plus a **Caddy** service that holds
  the domain's Let's Encrypt certificate and forwards gRPC to the gateway
  over h2c. Only Caddy publishes ports (80, 443).
- **Docling scales on the VM** with `deploy.replicas`
  (`KLEIA_TOOLKIT_DOCLING_REPLICAS`). The gateway reaches docling through
  Caddy (`http://caddy:5001`, never published), which resolves every
  replica (`dynamic a docling 5001`) and sends each conversion to the one
  with the fewest in flight (`least_conn`): the gateway's HTTP client
  reuses its connections, so Docker's DNS round robin alone would not
  spread them. `KLEIA_TOOLKIT_DOCLING_WORKERS` follows the replicas by
  default, so the gateway sends as many conversions at once.
- **One idempotent script**, `deploy/toolkit/setup.sh`, prepares an
  Ubuntu VM on any cloud: Docker, the NVIDIA driver (550 or later) and
  Container Toolkit when the VM has an NVIDIA GPU (rebooting and resuming
  by itself if the driver needs it), the compose files in
  `/opt/kleia-toolkit`, a `.env` with generated secrets and
  `COMPOSE_FILE`, ufw, and `docker compose up`. Running it again updates
  the toolkit and keeps the secrets. It runs by hand or from cloud-init.
  Images and models are downloaded at first boot, not baked into a VM
  image.

## Consequences

- A GPU VM is any Ubuntu VM with an NVIDIA GPU and a DNS record; nothing
  is tied to a provider. A pre-built image (Packer) can come later by
  running the same script.
- Replicas live on one VM and share its GPU: each docling container loads
  its own models into VRAM, so the replica count is bounded by the GPU's
  memory.
- **Rejected: Docker Swarm.** It ignores
  `deploy.resources.reservations.devices`, which `compose.gpu.yaml` uses
  to give containers the GPU (Swarm needs node generic resources
  instead), and adds nothing on one machine.
- **Rejected: Kubernetes (minikube, k3s).** Minikube is a development
  tool with awkward GPU passthrough; k3s would need the NVIDIA device
  plugin and the stack rewritten as manifests, so every pinned image would
  live in two places. Its scaling buys nothing for the gateway, which
  runs as a single instance (its queues and upload budget live in
  memory).
- Spreading docling or speaches over several VMs (a gateway VM plus
  worker VMs) is out of scope: it would need a new decision.
