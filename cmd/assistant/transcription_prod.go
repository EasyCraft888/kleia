//go:build production

package main

import "github.com/easycraft/kleia/internal/adapters/whispercpp"

// localTranscription is never set in a release build: the transcriber uses
// the pinned runtime only (ADR 0037).
func localTranscription() *whispercpp.Local { return nil }
