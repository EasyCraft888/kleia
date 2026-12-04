# Caddy with one DNS provider module, for the DNS-01 challenge (ADR 0095):
# compose.dns.yaml builds it on the VM. The version is compose.vm.yaml's
# Caddy: change both together.
ARG CADDY_VERSION=2.11.9

FROM caddy:${CADDY_VERSION}-builder-alpine AS builder
# The Go module of the provider, with its version: github.com/caddy-dns/cloudflare@v0.2.4
ARG CADDY_DNS_MODULE
RUN test -n "$CADDY_DNS_MODULE" && xcaddy build --with "$CADDY_DNS_MODULE"

FROM caddy:${CADDY_VERSION}-alpine
COPY --from=builder /usr/bin/caddy /usr/bin/caddy
