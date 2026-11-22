package signing

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

const (
	archiveName   = "plugin.zip"
	signatureName = "plugin.sig"
)

// Class is the author class of a verified archive. It is data, not a sentence.
type Class string

// Author classes (ADR 0012). Untrusted is the unknown-author class.
const (
	ClassLocal     Class = "local"
	ClassTrusted   Class = "trusted"
	ClassUntrusted Class = "untrusted"
)

// Result is the classification of one verified archive.
type Result struct {
	Class     Class
	Accepted  bool
	PublicKey []byte
}

type envelope struct {
	Version   int    `yaml:"version"`
	PublicKey string `yaml:"public_key"`
	Signature string `yaml:"signature"`
}

func invalidSignature() error {
	return fmt.Errorf("signing: %w", errcode.New(errcode.PluginInvalidSignature))
}

func signBytes(zip []byte, priv ed25519.PrivateKey) []byte {
	pub := priv.Public().(ed25519.PublicKey)
	sig := ed25519.Sign(priv, zip)
	return fmt.Appendf(nil, "version: 1\npublic_key: %q\nsignature: %q\n",
		base64.StdEncoding.EncodeToString(pub),
		base64.StdEncoding.EncodeToString(sig))
}

func verifyBytes(zip, sig []byte) (ed25519.PublicKey, error) {
	dec := yaml.NewDecoder(bytes.NewReader(sig))
	dec.KnownFields(true)
	var env envelope
	if err := dec.Decode(&env); err != nil || env.Version != 1 {
		return nil, invalidSignature()
	}
	pub, err := base64.StdEncoding.DecodeString(env.PublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, invalidSignature()
	}
	raw, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil || len(raw) != ed25519.SignatureSize {
		return nil, invalidSignature()
	}
	if !ed25519.Verify(pub, zip, raw) {
		return nil, invalidSignature()
	}
	return pub, nil
}

func classify(pub, machine ed25519.PublicKey, id string, settings ports.Settings) Result {
	out := Result{PublicKey: append([]byte(nil), pub...)}
	if len(machine) > 0 && bytes.Equal(pub, machine) {
		out.Class = ClassLocal
		out.Accepted = true
		return out
	}
	if keyListed(settings.TrustedPluginKeys, pub) {
		out.Class = ClassTrusted
		out.Accepted = true
		return out
	}
	out.Class = ClassUntrusted
	if p, ok := settings.Plugins[id]; ok && keyEqual(p.AcceptedKey, pub) {
		out.Accepted = true
	}
	return out
}

func keyEqual(stored string, pub []byte) bool {
	if stored == "" || len(pub) == 0 {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(stored)
	if err != nil {
		return false
	}
	return bytes.Equal(decoded, pub)
}

func keyListed(list []string, pub []byte) bool {
	for _, stored := range list {
		if keyEqual(stored, pub) {
			return true
		}
	}
	return false
}

// Accept stores the verified public key on that plugin's settings entry.
func Accept(settings ports.Settings, id string, publicKey []byte) ports.Settings {
	out := settings.Clone()
	plugin := out.Plugins[id]
	plugin.AcceptedKey = base64.StdEncoding.EncodeToString(publicKey)
	out.Plugins[id] = plugin
	return out
}

// Trust appends the public key to the trust list unless those bytes are already there.
func Trust(settings ports.Settings, publicKey []byte) ports.Settings {
	out := settings.Clone()
	if keyListed(out.TrustedPluginKeys, publicKey) {
		return out
	}
	out.TrustedPluginKeys = append(out.TrustedPluginKeys, base64.StdEncoding.EncodeToString(publicKey))
	return out
}

// Revoke removes the public key from the trust list and clears it on every
// plugin that stored it. One settings value carries both edits. No denylist
// is kept.
func Revoke(settings ports.Settings, publicKey []byte) ports.Settings {
	out := settings.Clone()
	kept := make([]string, 0, len(out.TrustedPluginKeys))
	for _, stored := range out.TrustedPluginKeys {
		if keyEqual(stored, publicKey) {
			continue
		}
		kept = append(kept, stored)
	}
	if len(kept) == 0 {
		kept = nil
	}
	out.TrustedPluginKeys = kept
	for id, plugin := range out.Plugins {
		if keyEqual(plugin.AcceptedKey, publicKey) {
			plugin.AcceptedKey = ""
			out.Plugins[id] = plugin
		}
	}
	return out
}

func decodePrivate(raw string) (ed25519.PrivateKey, error) {
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(decoded) != ed25519.PrivateKeySize {
		return nil, errors.New("signing: machine key is unusable")
	}
	return decoded, nil
}
