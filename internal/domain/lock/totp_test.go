package lock

import (
	"bytes"
	"crypto/rand"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"
)

// rfcSecret is the SHA-1 seed of RFC 6238 Appendix B.
var rfcSecret = totpEncoding.EncodeToString([]byte("12345678901234567890"))

func TestRFC6238AppendixBVectors(t *testing.T) {
	// The 8-digit values of Appendix B (SHA-1), truncated to their last 6.
	vectors := []struct {
		unix int64
		code string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}
	key := []byte("12345678901234567890")
	for _, v := range vectors {
		at := time.Unix(v.unix, 0)
		if got := hotp(key, totpStep(at)); got != v.code {
			t.Errorf("T=%d: %s, want %s", v.unix, got, v.code)
		}
		if step, ok := verifyTOTP(rfcSecret, v.code, at, 0); !ok || step != totpStep(at) {
			t.Errorf("T=%d: not verified", v.unix)
		}
	}
}

func TestOneStepOfSkewEitherWay(t *testing.T) {
	now := time.Unix(1111111111, 0)
	key := []byte("12345678901234567890")
	for _, skew := range []int64{-1, 0, 1} {
		code := hotp(key, totpStep(now)+skew)
		if _, ok := verifyTOTP(rfcSecret, code, now, 0); !ok {
			t.Errorf("skew %d refused", skew)
		}
	}
	for _, skew := range []int64{-2, 2} {
		if _, ok := verifyTOTP(rfcSecret, hotp(key, totpStep(now)+skew), now, 0); ok {
			t.Errorf("skew %d accepted", skew)
		}
	}
	if _, ok := verifyTOTP(rfcSecret, "050 471", now, 0); !ok {
		t.Error("a code typed with a space is refused")
	}
}

func TestAStepIsNeverAcceptedTwice(t *testing.T) {
	now := time.Unix(1111111111, 0)
	key := []byte("12345678901234567890")
	step := totpStep(now)
	if _, ok := verifyTOTP(rfcSecret, hotp(key, step), now, step); ok {
		t.Error("the last step accepted again")
	}
	if _, ok := verifyTOTP(rfcSecret, hotp(key, step-1), now, step); ok {
		t.Error("an older step accepted")
	}
	if got, ok := verifyTOTP(rfcSecret, hotp(key, step+1), now, step); !ok || got != step+1 {
		t.Error("the next step refused")
	}
}

func TestABadSecretMatchesNothing(t *testing.T) {
	if _, ok := verifyTOTP("not base32!", "000000", time.Now(), 0); ok {
		t.Error("accepted")
	}
	if _, ok := verifyTOTP("", "000000", time.Now(), 0); ok {
		t.Error("accepted")
	}
}

func TestNewSecretAndURI(t *testing.T) {
	secret, err := newTOTPSecret(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if key, err := totpEncoding.DecodeString(secret); err != nil || len(key) != totpSecretLen || strings.Contains(secret, "=") {
		t.Fatalf("secret %q: %v", secret, err)
	}
	want := "otpauth://totp/Kleia?secret=" + secret + "&issuer=Kleia&algorithm=SHA1&digits=6&period=30"
	if got := totpURI(secret); got != want {
		t.Errorf("uri %s", got)
	}
	if _, err := newTOTPSecret(bytes.NewReader(nil)); err == nil {
		t.Error("no randomness, no error")
	}
}

var codeForm = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{5}-[0-9A-HJKMNP-TV-Z]{5}$`)

func TestRecoveryCodes(t *testing.T) {
	codes, err := newRecoveryCodes(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if !codeForm.MatchString(c) || seen[c] {
			t.Errorf("code %q", c)
		}
		seen[c] = true
	}
	if len(codes) != recoveryCount {
		t.Fatalf("%d codes", len(codes))
	}
	// The same eight bytes twice: the duplicate is drawn again.
	same := bytes.Repeat([]byte{1, 2, 3, 4, 5, 6, 7, 8}, 2)
	if _, err := newRecoveryCodes(bytes.NewReader(same)); err == nil {
		t.Error("a duplicate was kept, or no error when randomness ran out")
	}
	if _, err := newRecoveryCodes(&erroring{}); err == nil {
		t.Error("no error")
	}
}

type erroring struct{}

func (*erroring) Read([]byte) (int, error) { return 0, errors.New("no entropy") }

func TestRecoveryNormalization(t *testing.T) {
	stored := []string{hashRecovery("ABCDE-01111"), hashRecovery("01234-56789")}
	for _, typed := range []string{"ABCDE-01111", "abcde 01111", "abcde-0iLl1", "ABCDEOILLI", " ab cd e-0 1 1 1 1 "} {
		if i := matchRecovery(stored, typed); i != 0 {
			t.Errorf("%q matched %d", typed, i)
		}
	}
	if i := matchRecovery(stored, "o1234 56789"); i != 1 {
		t.Errorf("O read as 0: %d", i)
	}
	if i := matchRecovery(stored, "ABCDE-01112"); i != -1 {
		t.Errorf("a wrong code matched %d", i)
	}
	if normalizeRecovery("abcde-0iLlo") != "ABCDE01110" {
		t.Error(normalizeRecovery("abcde-0iLlo"))
	}
}
