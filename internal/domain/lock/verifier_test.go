package lock

import (
	"crypto/rand"
	"strings"
	"testing"
)

func TestTheVerifierIsAPHCString(t *testing.T) {
	v, err := newVerifier(pass, cheap, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v, "$argon2id$v=19$m=64,t=1,p=1$") || strings.Contains(v, pass) {
		t.Fatalf("verifier %s", v)
	}
	if ok, err := matches(v, pass); !ok || err != nil {
		t.Fatalf("the passphrase does not match: %v", err)
	}
	if ok, _ := matches(v, "wrong passphrase"); ok {
		t.Fatal("a wrong passphrase matches")
	}
	other, _ := newVerifier(pass, cheap, rand.Reader)
	if other == v {
		t.Fatal("two verifiers share a salt")
	}
}

func TestMalformedVerifiersAreRefused(t *testing.T) {
	salt, hash := "c29tZXNhbHRzb21lc2FsdA", "aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g"
	for name, v := range map[string]string{
		"empty":         "",
		"argon2i":       "$argon2i$v=19$m=64,t=1,p=1$" + salt + "$" + hash,
		"old version":   "$argon2id$v=16$m=64,t=1,p=1$" + salt + "$" + hash,
		"no parameters": "$argon2id$v=19$m=64$" + salt + "$" + hash,
		"trailing":      "$argon2id$v=19$m=64,t=1,p=1,x=2$" + salt + "$" + hash,
		"huge memory":   "$argon2id$v=19$m=4194304,t=1,p=1$" + salt + "$" + hash,
		"zero time":     "$argon2id$v=19$m=64,t=0,p=1$" + salt + "$" + hash,
		"padded salt":   "$argon2id$v=19$m=64,t=1,p=1$" + salt + "==$" + hash,
		"short salt":    "$argon2id$v=19$m=64,t=1,p=1$YWJj$" + hash,
		"short hash":    "$argon2id$v=19$m=64,t=1,p=1$" + salt + "$YWJj",
		"bad hash":      "$argon2id$v=19$m=64,t=1,p=1$" + salt + "$!!",
	} {
		if _, err := matches(v, pass); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestAttemptsRecord(t *testing.T) {
	for _, raw := range []string{"", "3", "x:1", "0:1", "1:x"} {
		if _, ok := parseAttempts(raw); ok {
			t.Errorf("%q accepted", raw)
		}
	}
	if a, ok := parseAttempts("2:1700000000000"); !ok || a.failures != 2 || a.notBefore.UnixMilli() != 1700000000000 {
		t.Fatalf("%+v", a)
	}
}
