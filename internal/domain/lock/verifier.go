package lock

import (
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argonParams are the cost parameters of an Argon2id verifier.
type argonParams struct {
	memory  uint32 // KiB
	time    uint32
	threads uint8
}

// adrParams are the parameters ADR 0042 fixes: 64 MiB, 3 iterations,
// parallelism 1. They are not configurable.
var adrParams = argonParams{memory: 64 * 1024, time: 3, threads: 1}

const (
	saltLen = 16
	hashLen = 32
	// The bounds a verifier read back from the keychain must respect, so
	// that a forged one cannot make a check take the machine down.
	maxMemory  = 1 << 20 // 1 GiB, in KiB
	maxTime    = 16
	minSaltLen = 8
	minHashLen = 16
	maxHashLen = 64
)

// errMalformed is a verifier that is not a PHC Argon2id string Kleia reads.
var errMalformed = errors.New("lock: malformed verifier")

var b64 = base64.RawStdEncoding

// newVerifier hashes passphrase with a random salt and returns the PHC
// string $argon2id$v=19$m=…,t=…,p=…$<salt>$<hash>.
func newVerifier(passphrase string, p argonParams, random io.Reader) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := io.ReadFull(random, salt); err != nil {
		return "", fmt.Errorf("lock: salt: %w", err)
	}
	hash := argon2.IDKey([]byte(passphrase), salt, p.time, p.memory, p.threads, hashLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.memory, p.time, p.threads, b64.EncodeToString(salt), b64.EncodeToString(hash)), nil
}

// matches tells whether passphrase is the one of verifier, with the
// parameters read back from the string and a constant-time comparison.
func matches(verifier, passphrase string) (bool, error) {
	p, salt, hash, err := parseVerifier(verifier)
	if err != nil {
		return false, err
	}
	got := argon2.IDKey([]byte(passphrase), salt, p.time, p.memory, p.threads, uint32(len(hash))) //nolint:gosec // G115: len(hash) is bounded by maxHashLen
	return subtle.ConstantTimeCompare(got, hash) == 1, nil
}

// parseVerifier reads a PHC Argon2id string; anything else is refused.
func parseVerifier(v string) (argonParams, []byte, []byte, error) {
	parts := strings.Split(v, "$")
	// "", "argon2id", "v=19", "m=…,t=…,p=…", salt, hash
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return argonParams{}, nil, nil, errMalformed
	}
	var p argonParams
	if n, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.memory, &p.time, &p.threads); err != nil || n != 3 ||
		fmt.Sprintf("m=%d,t=%d,p=%d", p.memory, p.time, p.threads) != parts[3] {
		return argonParams{}, nil, nil, errMalformed
	}
	if p.memory == 0 || p.memory > maxMemory || p.time == 0 || p.time > maxTime || p.threads == 0 ||
		p.memory < 8*uint32(p.threads) {
		return argonParams{}, nil, nil, errMalformed
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) < minSaltLen {
		return argonParams{}, nil, nil, errMalformed
	}
	hash, err := b64.DecodeString(parts[5])
	if err != nil || len(hash) < minHashLen || len(hash) > maxHashLen {
		return argonParams{}, nil, nil, errMalformed
	}
	return p, salt, hash, nil
}
