// Package lifecycle starts, watches, restarts and stops plugins.
// Three consecutive losses of a plugin's instance stop it (ADR 0011).
// The failure counter and the failed state stay in process memory.
package lifecycle
