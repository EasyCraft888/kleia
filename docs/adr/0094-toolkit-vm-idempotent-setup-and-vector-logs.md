# 0094 – The toolkit VM: an idempotent setup that asks, and logs forwarded by Vector

- Status: accepted
- Date: 2026-12-04
- Cites: [0084](0084-toolkit-gateway-over-grpc.md), [0093](0093-toolkit-on-a-standalone-vm.md)
- Amends: "running it again updates the toolkit" in [0093](0093-toolkit-on-a-standalone-vm.md)

## Context

`deploy/toolkit/setup.sh` (ADR 0093) sets up a toolkit VM. It is run again
to change a setting or add a feature, by hand, after an interrupted run,
or by the unit that resumes after the NVIDIA driver's reboot. As first
written, a second run was not free: it restarted Docker (and every
container), pulled the gateway's `:latest` (recreating it whenever a newer
image existed), upgraded packages, forgot `--no-gpu` and `--no-firewall`,
and rewrote `.env` and the stack's files.

The VM's logs stayed in `docker compose logs`, on the VM. The operator
wants them in the log service they already use.

## Decision

**The script is idempotent, whenever it runs.** A run with the same
settings changes nothing: no container recreated or restarted, no file
rewritten, Docker and ufw untouched. A changed setting changes only what
it governs.

- **Writes.** Every file it writes (`.env`, the compose files, the apt
  sources, the resume unit, Vector's files) is written atomically and only
  when its content differs. `.env` keys are replaced in place.
- **Pulls.** `docker compose up` pulls only missing images
  (`--pull missing`). `--update` pulls newer ones (`--pull always`); it is
  the only way to update.
- **Packages.** Packages are installed only when absent, never upgraded.
- **Docker.** Docker restarts only if `nvidia-ctk` changed
  `/etc/docker/daemon.json`.
- **Firewall.** ufw is enabled only if it is not already active.
- **Concurrency.** A lock (`flock`) keeps two runs from overlapping.

**Every setting is asked once.** Each setting is resolved in this order:
1. its option;
2. else its environment variable;
3. else its value in `/opt/kleia-toolkit/.env`;
4. else a question in a terminal, with the default in brackets.

The value kept is saved into `.env`, so the next run asks nothing. Without
a terminal (cloud-init, the resume unit), or with `--non-interactive`, a
setting takes its default, and a missing required one (the domain) stops
the run. All questions come first, before anything is installed or the VM
reboots.

**Logs: an optional Vector container** (`compose.vector.yaml`, image
pinned).

- **What it collects.** Vector reads the logs of every container of the
  compose project, its own excluded, through Docker's socket mounted
  read-only. It adds `service`, `container` and `host` (the domain), and
  decodes a JSON message under `.log`.
- **Destinations.** It sends them to one of: an HTTP endpoint (JSON
  lines, optional bearer token), Grafana Loki (optional basic auth), or
  Datadog.
- **How it is set up.** The script asks for it ("Forward the toolkit's
  logs elsewhere with Vector?") or takes `--logs`. It writes the
  destination's sink, and `deploy/toolkit/vector/source.yaml` with the
  project and the domain filled in, into `/opt/kleia-toolkit/vector`.
  The values, secrets included, are written into those files, readable
  by root only like `.env`. Vector 0.63 no longer interpolates
  environment variables in its configuration unless a flag named
  "dangerously" turns it back on.
- **When Vector is recreated.** The files' digest
  (`KLEIA_TOOLKIT_LOGS_REVISION`) is in Vector's environment, so a changed
  file recreates Vector, and nothing else.
- **No answer yet.** When the run has no terminal and the choice was
  never made, nothing is saved. The next run in a terminal offers it.

## Consequences

- Running the script is always safe: a re-run is how a setting changes or
  Vector is added. Updating is an explicit `--update`.
- **The socket is root-equivalent.** Read-only does not limit Docker's
  API: Vector could drive Docker. It is accepted because the image is
  Vector's official one, pinned, with no port published and no API
  enabled.
- **What leaves the VM.** The forwarded logs are those of the whole
  stack. Docling's and speaches' may hold the names of users' files, and
  the user guide says so.
- **Exited one-shot containers run again.** On every run, compose starts
  `speaches-model` and `embedding-model` again (same containers). Both
  find their model in place and exit; this is not a change of state.
