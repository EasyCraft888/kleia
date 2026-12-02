package acceptance_test

import (
	"context"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/files"
)

// E46-1 seam: the only place the steps reach what E46-1 created on the
// email module's side — the path guard email.send reads its attachments
// through. The body is the wiring of cmd/assistant: email.Deps.Guard is
// files.Deps.Guard.
//
// The Gmail adapter's upload endpoint is wired in gmail_seam_test.go, next
// to its other options: gmail.WithUploadURL(<the fake API's URL> +
// "/upload/gmail/v1/users/me"), the prefix googleFake serves the
// multipart upload of messages/send under (gmailUploadPrefix).

// withAttachmentGuard gives email.send the files tools' guard: the same
// allowed folders and protected zones as files.read (ADR 0085).
func withAttachmentGuard(d email.Deps, f files.Deps) email.Deps {
	d.Guard = func(context.Context) (*fsguard.Guard, error) { return f.Guard() }
	return d
}
