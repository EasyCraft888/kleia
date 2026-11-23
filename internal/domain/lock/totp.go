package lock

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 fixes HMAC-SHA1, the algorithm every authenticator app computes; HMAC does not rely on SHA-1's collision resistance.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"io"
	"strings"
	"time"
)

// The TOTP parameters of ADR 0042 (RFC 6238): HMAC-SHA1, 6 digits, 30 s
// steps, one step of clock skew either way, a 20-byte secret.
const (
	totpPeriod    = 30 // seconds
	totpDigits    = 6
	totpModulo    = 1_000_000
	totpSkew      = 1
	totpSecretLen = 20
)

// totpEncoding is base32 without padding, as authenticator apps read it.
var totpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// totpURI is the otpauth:// URI of a secret: no user nor host name.
func totpURI(secret string) string {
	return "otpauth://totp/Kleia?secret=" + secret + "&issuer=Kleia&algorithm=SHA1&digits=6&period=30"
}

// newTOTPSecret draws a 20-byte secret, encoded for the app.
func newTOTPSecret(r io.Reader) (string, error) {
	key := make([]byte, totpSecretLen)
	if _, err := io.ReadFull(r, key); err != nil {
		return "", fmt.Errorf("lock: drawing a TOTP secret: %w", err)
	}
	return totpEncoding.EncodeToString(key), nil
}

// totpStep is the RFC 6238 counter at t.
func totpStep(t time.Time) int64 {
	return t.Unix() / totpPeriod
}

// hotp is the RFC 4226 value of the key at the counter, on totpDigits
// digits.
func hotp(key []byte, counter int64) string {
	mac := hmac.New(sha1.New, key)
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(counter))) //nolint:gosec // a counter of Unix time is never negative after 1970.
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, bin%totpModulo)
}

// verifyTOTP returns the step a code matches at now, within one step of
// skew and after the step last accepted (a code is never accepted twice).
// Every step of the window is compared, in constant time.
func verifyTOTP(secret, code string, now time.Time, last int64) (int64, bool) {
	key, err := totpEncoding.DecodeString(strings.ToUpper(secret))
	if err != nil || len(key) == 0 {
		return 0, false
	}
	code = strings.Join(strings.Fields(code), "")
	current := totpStep(now)
	var matched int64
	found := false
	for step := current - totpSkew; step <= current+totpSkew; step++ {
		ok := subtle.ConstantTimeCompare([]byte(hotp(key, step)), []byte(code)) == 1
		if ok && step > last && !found {
			matched, found = step, true
		}
	}
	return matched, found
}
