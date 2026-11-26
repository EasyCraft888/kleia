package email_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/modules/email"
)

func TestIndexingSupported(t *testing.T) {
	want := map[string]bool{
		email.KindIMAPSMTP: true, email.KindGmail: false, email.KindOutlook: false,
		email.KindAppleMail: false, email.KindOutlookClassic: false, "": false,
	}
	for kind, ok := range want {
		if email.IndexingSupported(kind) != ok {
			t.Errorf("IndexingSupported(%q) = %v", kind, !ok)
		}
	}
}
