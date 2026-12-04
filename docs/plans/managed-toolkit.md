# Plan: the managed toolkit on dedicated GPU servers

A product and infrastructure plan, not yet a set of tickets. It records the
decisions of 2026-12-04: the server that replaces the Hostinger VM, how to
set it up, and how Kleia hosts the toolkit for its customers. Each decision
here still needs its ADR before code depends on it.

## Decisions

- **Kleia hosts the toolkit for its customers**, on its own provider
  accounts. This is the monetisation strategy.
- **The customer picks a plan**, and Kleia provisions to match it, on a
  shared or a dedicated machine.
- **Provisioning sits behind ports, provider-agnostic.** Hetzner is the
  first adapter, not a dependency: no lock-in to one provider.
- **The code stays readable, but the toolkit is not usable commercially
  without Kleia's agreement.** See [Licensing](#licensing): this differs
  from the [licensing plan](./licensing-plan.md).
- **Hetzner GEX45 is the recommended and default toolkit setup.**
- **Nothing is in production**: the move from Hostinger starts from scratch,
  with no data migration.

## The machine: Hetzner GEX45

Ordered on 2026-12-04 to replace the Hostinger VM: a container with an RTX
4090, but only 2 CPU cores, behind a NAT with mapped ports.

| | |
|---|---|
| CPU | Intel i5-13500: 14 cores (6 performance + 8 efficiency), 20 threads |
| GPU | NVIDIA RTX PRO 4000 Blackwell SFF, 24 GB GDDR7 ECC |
| RAM | 64 GB DDR4 |
| Disk | 2 × 512 GB NVMe, ~512 GB usable in RAID 1 |
| Network | 1 Gbit/s, unlimited traffic, dedicated IPv4 + IPv6 /64, public IP (no NAT) |
| Location | Helsinki (HEL1) only |
| Price | €214/month max excl. VAT (~€250 incl. VAT), €209 one-off setup |
| Contract | no minimum term, cancellable immediately |

Why this one: on the Hostinger VM the 2 cores, not the GPU, were the
bottleneck. docling renders PDF pages, splits them and runs part of its OCR
on the CPU. The GEX45 has 7 times the cores and the same VRAM, for less. Its
GPU generates text about half as fast as a 4090, which does not matter for
this load. The other Hetzner GPU servers (GEX63 at €999, GEX131 from €1,499)
are far beyond the need. The CPU-only lines (AX42, EX63, AX102) would run
docling and transcription on the CPU.

## Setting up the GEX45

1. **System.** In Hetzner Robot, add the SSH key and boot the rescue system,
   then run `installimage` with Ubuntu 24.04 (its default software RAID 1
   is fine).
2. **DNS.** Lower the A record's TTL the day before, then point it at the
   GEX45's IPv4.
3. **NVIDIA driver, before the script.** The GPU is a Blackwell, which needs
   driver 570 or later, open kernel modules only. Install it by hand and
   reboot: `apt install nvidia-driver-580-server-open` (or the newest from
   `ubuntu-drivers list --gpgpu`). `nvidia-smi` must then list the card. See
   [Known issues](#known-issues-in-setup-sh).
4. **Toolkit.** `sudo deploy/toolkit/setup.sh` with public port 443 (the
   default) and **no DNS provider**: with a public IP, Caddy gets its
   certificate over ports 80 and 443. MTU `auto` should measure 1500.
   Firewall and GPU on. Start with 1 docling replica, then try 2.
   Do not copy the Hostinger `.env`: it holds port 20001, the hostinger DNS
   provider and a reduced MTU.
5. **Kleia.** Settings › Kleia toolkit: `https://<domain>` without a port,
   and the API key the script prints.
6. **Checks.**
   - `nvidia-smi`, `docker run --rm --gpus all ubuntu:24.04 nvidia-smi -L`,
     and `docker info | grep "Storage Driver"`, which must show `overlay2`.
   - **Transcription first.** speaches is a CUDA 12.6.3 build. CUDA 12.6
     predates Blackwell, which is supported from 12.8, so it may fail with
     "no kernel image is available".
   - A large docling conversion, while watching `docker stats` and
     `nvidia-smi`.
   - A load test: about ten conversions and transcriptions in parallel.
     Note seconds per page, seconds per audio minute and the VRAM peak
     (target: under 21–22 GB).
7. **Cancel Hostinger** once these pass.

### Known issues in `setup.sh`

- **Reboot loop.** If the installed driver does not load, `install_nvidia`
  reboots and the resume unit runs the script again. The script then fails
  the same way and reboots again, with no end. This affects any GPU whose
  driver does not load, and is likely with Blackwell. Fix: reboot once, then
  fail with a clear message.
- **The minimum driver is 550** (`minimum_driver`). Blackwell needs 570 or
  later, open kernel modules only. Fix: require them when the GPU is a
  Blackwell.
- **speaches CUDA 12.6 build.** Fix: move to a CUDA 12.8 build if one
  exists.
- **User guide.** `docs/user/toolkit.md` (en + fr) should cover a bare-metal
  server and present the GEX45 as the default.

## Capacity (estimates, to replace with measurements)

Assumed per active user and per day: 150 converted pages, 30 minutes of
audio, about 100 micro-calls (summaries, classifications).

| Service | Estimated throughput | Users, with headroom for peaks |
|---|---|---|
| docling, 1 replica | ~1 page/s | ~50 |
| docling, 2–3 replicas | ~2–3 pages/s | ~100–150 |
| Transcription (large-v3-turbo) | ~30–50× real time | ~150–200 |
| Small LLM, 4 slots | ~0.3 s per call | several hundred |
| Classifier, embeddings | a few ms per call | several hundred |

The limits, in order: docling, then sharing the GPU, then the disk. The
estimate assumes about 30% average use, with peaks 2 to 3 times the
average.

## Micro-feature models

Estimated VRAM with everything loaded: ~13–16 GB of 24.

- **Small LLM** for summarising bash commands and similar one-shot calls:
  Qwen3 4B Q4_K_M (~3 GB) in llama-server. Try a 1.7B if quality holds.

  ```sh
  llama-server -m qwen3-4b-Q4_K_M.gguf -ngl 99 -c 8192 --parallel 4 \
    --flash-attn --cache-type-k q8_0 --cache-type-v q8_0
  ```

  Turn off Qwen3's thinking mode (`/no_think` or `enable_thinking: false`),
  cap `max_tokens` at about 100, and keep the model loaded at all times.
- **Classification, Jev-style:** TypeSafe AI's Jev is a proprietary API.
  Laya is an open-weight alternative: a ModernBERT encoder whose 322M
  multilingual checkpoint covers French. It is Apache 2.0, under 1 GB of
  VRAM and a few ms per call. Its confidence scores run high: check them
  against our own examples before setting thresholds. Bespoke Nimble
  (Qwen3.5-9B) is English-only and needs ~6 GB: not needed. Verify the
  licence and languages on the model cards first.
- **Security:** a summary or a classification is advice, never a gate. Text
  given to these models can carry instructions that steer them. Always
  show the raw command, and leave decisions to the policy
  ([ADR 0005](../adr/0005-command-model.md)).

## The managed toolkit

### Plans

A plan sets:
- the **minimum hardware**: VRAM, cores, RAM, disk;
- the **tenancy**: shared or dedicated;
- the **usage limits**: users, converted pages a month, audio minutes a
  month.

The control plane picks the provider and offer that meet the plan at the
lowest cost. A plan can then move to another provider without touching its
customers. Reference point: a dedicated GEX45 costs ~€250 a month plus €209
setup, a high floor for a dedicated plan.

### Provisioning ports

**The rule: a port states a need, never a product.** The core asks for "an
Ubuntu 24.04 machine with at least 24 GB of VRAM, 12 cores, 64 GB of RAM,
and this SSH key", never for "a GEX45". Each adapter maps that need to its
provider's catalogue.

| Port | Role | First adapter |
|---|---|---|
| `MachineProvider` | Order, track, reboot and cancel a machine | Hetzner Robot |
| `Bootstrapper` | Install the toolkit on a ready machine | SSH + `setup.sh --non-interactive` |
| `DnsProvider` | Create the customer's subdomain record | Hetzner DNS or Cloudflare |
| `Billing` (later) | Charge the plan to the customer | e.g. Stripe |

`MachineProvider` must from the start:
- **be asynchronous.** A dedicated server takes hours to days to deliver,
  a cloud VM a minute. It returns an order whose state goes ordered →
  delivered → ready, or failed, or cancelled, and the core polls it.
- **state each offer's terms:** setup fee, commitment, delivery time,
  hourly or monthly billing.
- **return the same thing whatever the provider: an IP and SSH access.**
  How the OS gets installed (installimage at Hetzner, cloud-init
  elsewhere) stays inside the adapter.

`Bootstrapper` is almost there: `setup.sh` runs on any Ubuntu and asks
nothing with `--non-interactive`.

### The Hetzner adapter (Robot API)

- The Robot API manages dedicated servers, GPU servers included. It is
  separate from the Hetzner Cloud API, which, as far as we know, has no GPUs
  (to recheck).
- It can order a server (the server market included), switch on the rescue
  system, reset, install an OS with installimage, and manage SSH keys, the
  firewall, reverse DNS and vSwitch. The unofficial Rust client `hrobot`
  claims full coverage.
- There is no cloud-init: the control plane runs the setup over SSH.
- **Robot credentials grant the whole account.** They stay in the control
  plane, never on a customer's machine.
- **GPU servers are not delivered instantly**: delivery time, account
  checks for new customers, a setup fee per server. Keep machines in stock
  if dedicated plans need short lead times.

### The control plane

A new service, separate from the desktop and the gateway. It manages
customers, plans, machines, and which machine each customer is on. It would
be a third composition root (`cmd/...`) with its own hexagonal core, as
`internal/gateway` is, guarded by depguard so that no core imports
another. This needs an ADR and an update to CLAUDE.md.

### Several customers on one machine

The gateway already has the shape for it ([toolkit server plan](./toolkit-server.md)):
- the auth interceptor resolves a stable identity, never derived from the
  key's value;
- each index is a collection per identity and installation;
- upload and job records belong to an identity: any other identity gets
  `NotFound`.

What is missing, listed as later work in that plan:
- a key store: one identity per API key, with revocation, instead of the
  single `KLEIA_TOOLKIT_API_KEY`;
- quotas per identity, and usage metering, which also feeds billing;
- fair sharing of docling and transcription queues between identities.

## Licensing

Two documents now disagree, and this needs a decision:
- The [licensing plan](./licensing-plan.md) proposes AGPL-3.0 for the core,
  the toolkit and gateway included, with commercial use free. Its network
  clause is meant to stop a competitor reselling Kleia as a service.
- The decision above says **the toolkit is not usable commercially without
  Kleia's agreement**. No OSI open-source licence allows that restriction:
  it would make the toolkit source-available, not open source.

The candidates for the toolkit:
- **AGPL + a commercial licence (the licensing plan):** truly open source.
  Anyone who modifies the toolkit and offers it as a service must publish
  their changes, unless they buy the commercial licence. It does not forbid
  commercial use.
- **FSL or BSL:** competing use is forbidden, such as reselling a hosted
  toolkit, and the code turns open source after 2 to 4 years (Sentry,
  MariaDB). Never call it "open source".
- **PolyForm Noncommercial:** any commercial use needs agreement, a
  company's internal use included.

The repository still has no `LICENSE` file, so all rights are reserved.
Settle this with a lawyer before the repository goes public.

## Ask Hetzner

- That their terms allow renting servers to run a hosted service for our
  customers. This is a common SaaS use, but get it confirmed.
- Their limits on GPU server orders per account.
- Their data processing agreement (DPA), available in Robot.

## GDPR

Kleia becomes its customers' processor, and each provider a sub-processor.
We need each provider's DPA and a Kleia DPA for customers.

## Next steps

1. The GEX45 setup above, then fix the [known issues](#known-issues-in-setup-sh).
2. Settle the licence (with a lawyer) before the repository goes public.
3. Three ADRs, each with its row in `docs/adr/README.md` and its sidebar
   entry:
   - the managed toolkit and its plans;
   - the control plane and its provisioning ports;
   - several customers on one gateway (key store, quotas, metering).
4. An epic in the backlog with its tickets.
5. Start with the Hetzner Robot adapter and the SSH bootstrapper, tested on
   the GEX45.
