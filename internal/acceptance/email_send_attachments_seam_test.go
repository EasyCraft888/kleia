package acceptance_test

import (
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/files"
)

// E46-1 seam: the only place the steps reach what E46-1 creates on the
// email module's side — the path guard email.send reads its attachments
// through. Until it exists the body below hands the dependencies back
// unchanged: email.send refuses the attachments argument, and the
// attachment scenarios fail on their checks. The implementation replaces
// the body, and only it, with the wiring of cmd/assistant:
//
//	d.Guard = f.Guard // files.Deps.Guard, exported from files.Deps.guard
//
// The Gmail adapter's upload endpoint is wired in gmail_seam_test.go, next
// to its other options: gmail.WithUploadURL(<the fake API's URL> +
// "/upload/gmail/v1/users/me"), the prefix googleFake serves the
// multipart upload of messages/send under (gmailUploadPrefix).

// withAttachmentGuard gives email.send the files tools' guard: the same
// allowed folders and protected zones as files.read (ADR 0082).
func withAttachmentGuard(d email.Deps, f files.Deps) email.Deps {
	d.Guard = f.Guard
	return d
}
