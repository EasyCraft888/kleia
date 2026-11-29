package acceptance_test

import (
	"github.com/easycraft/kleia/internal/appdirs"
)

// E46-2 seam: what the steps name of the application's outgoing folder,
// where the sender of Apple Mail and classic Outlook stages the copies of
// the attachments it gives the app. Until appdirs.Dirs has its Outgoing
// field, the body below says where it lies; the implementation replaces
// it, and only it, with:
//
//	return d.Outgoing
//
// The rest of the wiring is in mailapp_seam_test.go (the sender's staging
// folder and clock) and in outlook_seam_test.go (unchanged: the Outlook
// adapter sends through the same sendMail).

// outgoingFolder is the application's outgoing folder: <Data>/outgoing,
// inside the protected zones.
func outgoingFolder(d appdirs.Dirs) string {
	return d.Outgoing
}
