// Package signing verifies plugin archives and classifies their authors.
// The machine private key stays in the secret store. Settings remember one
// accepted key per plugin and a trust list of public keys (ADR 0032, ADR 0035).
package signing
