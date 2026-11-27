package oauth

import "testing"

func TestMicrosoftAddress(t *testing.T) {
	for _, c := range []struct {
		mail, upn, want string
		ok              bool
	}{
		{"alice@contoso.test", "alice_contoso#EXT#@fabrikam.test", "alice@contoso.test", true},
		{"", "alice@contoso.test", "alice@contoso.test", true},
		{"Alice <alice@contoso.test>", "alice@contoso.test", "alice@contoso.test", true},
		{"not an address", "alice@contoso.test", "alice@contoso.test", true},
		{"", "", "", false},
		{"nobody", "nobody", "", false},
	} {
		if got, ok := MicrosoftAddress(c.mail, c.upn); got != c.want || ok != c.ok {
			t.Errorf("%q %q: %q %v", c.mail, c.upn, got, ok)
		}
	}
}
