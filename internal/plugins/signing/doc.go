// Package signing verifies plugin archives and classifies their authors.
// The machine private key stays in the secret store. Settings remember one
// accepted key per plugin and a trust list of public keys (ADR 0012, ADR 0015).
package signing
