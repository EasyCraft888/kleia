package lock

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
)

// The recovery codes of ADR 0042: ten codes of ten Crockford base32
// characters (50 bits), shown XXXXX-XXXXX.
const (
	recoveryCount = 10
	recoveryLen   = 10
	recoveryBits  = 5 * recoveryLen
)

// crockford is the Crockford base32 alphabet: no I, L, O, U.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// newRecoveryCodes draws ten different codes, written XXXXX-XXXXX.
func newRecoveryCodes(r io.Reader) ([]string, error) {
	codes := make([]string, 0, recoveryCount)
	for len(codes) < recoveryCount {
		var raw [8]byte
		if _, err := io.ReadFull(r, raw[:]); err != nil {
			return nil, fmt.Errorf("lock: drawing a recovery code: %w", err)
		}
		n := binary.BigEndian.Uint64(raw[:]) & (1<<recoveryBits - 1)
		var b strings.Builder
		for i := range recoveryLen {
			if i == recoveryLen/2 {
				b.WriteByte('-')
			}
			b.WriteByte(crockford[(n>>(5*(recoveryLen-1-i)))&0x1f])
		}
		if code := b.String(); !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	return codes, nil
}

// newHashedRecovery draws ten codes and returns them with their hashes.
func newHashedRecovery(r io.Reader) (codes, hashes []string, err error) {
	codes, err = newRecoveryCodes(r)
	if err != nil {
		return nil, nil, err
	}
	hashes = make([]string, len(codes))
	for i, c := range codes {
		hashes[i] = hashRecovery(c)
	}
	return codes, hashes, nil
}

// normalizeRecovery is the form a code is hashed in: uppercase Crockford,
// no dash nor space, O read as 0, I and L read as 1.
func normalizeRecovery(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		switch {
		case r == '-' || unicode.IsSpace(r):
			continue
		case r == 'O':
			r = '0'
		case r == 'I' || r == 'L':
			r = '1'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// hashRecovery is the stored form of a code: the lowercase hex SHA-256 of
// its normalized form.
func hashRecovery(code string) string {
	sum := sha256.Sum256([]byte(normalizeRecovery(code)))
	return hex.EncodeToString(sum[:])
}

// matchRecovery returns the index of the hash of code among hashes, every
// entry compared in constant time; -1 when none matches.
func matchRecovery(hashes []string, code string) int {
	want := []byte(hashRecovery(code))
	found := -1
	for i, h := range hashes {
		if subtle.ConstantTimeCompare([]byte(h), want) == 1 && found < 0 {
			found = i
		}
	}
	return found
}
