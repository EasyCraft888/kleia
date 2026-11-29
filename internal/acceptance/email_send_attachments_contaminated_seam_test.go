package acceptance_test

import (
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/files"
)

// E46-4 seam: the only place the steps reach what E46-4 created on the
// email module's side — the download detection email.send marks its
// attachment files with. The body is the wiring of cmd/assistant (same
// pattern as Guard, email_send_attachments_seam_test.go): email.Deps.Downloaded
// is files.Deps.Downloaded (Downloads folders, quarantine, Zone.Identifier).

// withDownloadDetector gives email.send the files tools' download
// detection (ADR 0085).
func withDownloadDetector(d email.Deps, f files.Deps) email.Deps {
	d.Downloaded = f.Downloaded
	return d
}
