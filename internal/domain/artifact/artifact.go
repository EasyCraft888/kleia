// Package artifact holds the rules of the files the assistant makes (ADR
// 0088) that need no disk: the kind a file name gives, the free name a new
// artifact takes, the external resources a web page must not load, and the
// script it holds.
package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// PageExtension is the extension a page name without one receives.
const PageExtension = ".html"

// kinds are the kinds by lowercase extension.
var kinds = map[string]ports.ArtifactKind{
	".html": ports.ArtifactPage,
	".htm":  ports.ArtifactPage,
	".xlsx": ports.ArtifactSpreadsheet,
	".docx": ports.ArtifactDocument,
	".pptx": ports.ArtifactPresentation,
}

// Hash is the hex SHA-256 of a content, as the records keep it and the
// approvals of a page's hosts are bound to (ADR 0088).
func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// KindOf is the kind of a file name, by its extension (any case); false for
// an extension no kind has.
func KindOf(name string) (ports.ArtifactKind, bool) {
	kind, ok := kinds[strings.ToLower(filepath.Ext(name))]
	return kind, ok
}

// Candidate is the name a new artifact tries at its attempt-th try, from 1:
// the name itself, then "report (2).html", "report (3).html"… A new
// artifact never replaces a file (ADR 0088).
func Candidate(name string, attempt int) string {
	if attempt <= 1 {
		return name
	}
	extension := filepath.Ext(name)
	stem := strings.TrimSuffix(name, extension)
	return stem + " (" + strconv.Itoa(attempt) + ")" + extension
}
