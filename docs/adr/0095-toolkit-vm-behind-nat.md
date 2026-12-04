# 0095 – The toolkit VM behind a NAT: a public port and the DNS-01 challenge

- Status: accepted
- Date: 2026-12-04
- Cites: [0093](0093-toolkit-on-a-standalone-vm.md), [0094](0094-toolkit-vm-idempotent-setup-and-vector-logs.md)
- Extends: [0093](0093-toolkit-on-a-standalone-vm.md)

## Context

ADR 0093 assumes a VM with a public IP address and ports 80 and 443 open:
Caddy proves the domain to Let's Encrypt over them (HTTP-01 or
TLS-ALPN-01). Some GPU clouds rent instances that are containers behind a
NAT. Hostinger's GPU instances are one example. These clouds forward only
the ports you expose, and each one gets a public port of their choosing:
the VM's 443 is reachable as `117.55.199.83:20001`, and its 80 as
`:20000`. Let's Encrypt connects only to ports 80 and 443 themselves, so
the certificate never comes. Caddy logs the failure and retries every few
minutes. The stack runs, the gateway answers locally, and `setup.sh`
printed "The Kleia toolkit is up" with an address that never answers.

## Decision

**The script checks the certificate before it reports success.** After
`docker compose up`, `setup.sh` waits until Caddy presents the domain a
certificate the system trusts. It connects to Caddy on the VM by the
domain's name. Let's Encrypt's staging certificates, Caddy's fallback after
a failure, do not count. It stops at Caddy's first new failure or after a
timeout. On failure, it prints Caddy's error, the address the domain
resolves to, and what to check, and exits with an error.

**A public port, and the certificate through DNS when it is not 443.**

- **The public port.** `KLEIA_TOOLKIT_PUBLIC_PORT` (`--public-port`,
  default 443) is the public port the cloud maps to the VM's 443. It only
  changes the address the script prints: `https://domain:port`. Kleia
  already accepts a port in the address. Inside the VM nothing moves:
  Caddy still listens on 443.
- **The DNS-01 challenge.** `KLEIA_TOOLKIT_DNS_PROVIDER` (`--dns-provider`)
  makes Caddy prove the domain with a TXT record it writes through the DNS
  provider's API: a `tls` block in the domain's site, with `dns` and
  `dns_ttl 1m`. Hostinger refuses a record that lives under 60 seconds,
  and Caddy's default TTL is below that. `compose.dns.yaml` gives the
  block to Caddy in its environment, and the Caddyfile takes it with
  `{$KLEIA_TOOLKIT_CADDY_TLS}`: nothing without a provider. No
  inbound port is needed. A public port other than 443 requires a
  provider; with 443 it is optional.
- **Caddy built on the VM.** The official image has no DNS provider. With
  a provider, `compose.dns.yaml` builds Caddy from
  `deploy/toolkit/caddy/Dockerfile` with the provider's module (xcaddy),
  on the same Caddy version as `compose.vm.yaml`. The image is tagged with
  the digest of the module and the Dockerfile
  (`KLEIA_TOOLKIT_CADDY_REVISION`). It is built once, and built again only
  when one of them changes or on `--update`, as ADR 0094 requires.
- **Any provider with a single token.** A provider name maps to its
  Caddy module, `github.com/caddy-dns/<name>` by default, and
  `--dns-module` sets another one. Hostinger's module is outside the
  caddy-dns organisation (`github.com/sbrunk/caddy-dns-hostinger`). It
  and Cloudflare's are pinned in the script. The API token
  (`KLEIA_TOOLKIT_DNS_TOKEN`) is stored in `.env` like the other secrets
  and given to Caddy in its environment only.

## Consequences

- A NAT-ed GPU instance is set up with the same script and two more
  options. The only part specific to the instance is its public port.
- **A third-party module in the TLS path.** The Hostinger module has one
  maintainer. It is pinned to a version, and Go's checksum database
  verifies it at build time. A compromised module could read the DNS token
  and the certificate's key; the token should be limited to DNS.
- **Providers that need more than one token are not supported.** Route 53
  and OVH, for example, need several fields. They would need a raw
  Caddyfile setting, which a later decision can add.
- **The public port belongs to the cloud.** If the cloud gives the
  instance another port after a restart, the address in Kleia must
  change. The script cannot detect it.
- **A one-time restart of Caddy.** The domain's site block now always
  holds `{$KLEIA_TOOLKIT_CADDY_TLS}`, empty without a provider. The first
  run after this change recreates Caddy once on every VM.
- **Rejected: a tunnel (Cloudflare Tunnel or the like).** It ties the
  domain's DNS to the tunnel's vendor. It also adds a proxy in the gRPC
  path, which ADR 0084 keeps to Caddy alone.
- **Rejected: certbot on the host.** It is one more renewal job, and
  Caddy would have to be reloaded with the files. Caddy already renews
  through DNS once it has the module.
