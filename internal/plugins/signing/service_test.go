package signing

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestMachineRefIsValid(t *testing.T) {
	if !MachineRef.Valid() {
		t.Fatal("plugin/machine is not a secret ref")
	}
}

func TestClassifyOrder(t *testing.T) {
	machine := ed25519.PublicKey(bytes.Repeat([]byte{1}, ed25519.PublicKeySize))
	other := ed25519.PublicKey(bytes.Repeat([]byte{2}, ed25519.PublicKeySize))
	notes := ed25519.PublicKey(bytes.Repeat([]byte{3}, ed25519.PublicKeySize))

	got := classify(machine, machine, "weather", ports.Settings{})
	if got.Class != ClassLocal || !got.Accepted {
		t.Fatalf("machine: %+v", got)
	}

	trusted := Trust(ports.Settings{}, other)
	trusted = Accept(trusted, "weather", other)
	got = classify(other, nil, "weather", trusted)
	if got.Class != ClassTrusted || !got.Accepted {
		t.Fatalf("trust list: %+v", got)
	}

	marked := Accept(ports.Settings{}, "weather", other)
	got = classify(other, nil, "weather", marked)
	if got.Class != ClassUntrusted || !got.Accepted {
		t.Fatalf("marker: %+v", got)
	}
	got = classify(other, nil, "forecast", marked)
	if got.Class != ClassUntrusted || got.Accepted {
		t.Fatalf("other plugin: %+v", got)
	}

	revoked := Revoke(Trust(Accept(Accept(ports.Settings{}, "weather", other), "forecast", other), other), other)
	revoked = Accept(revoked, "notes", notes)
	if len(revoked.TrustedPluginKeys) != 0 || revoked.Plugins["weather"].AcceptedKey != "" || revoked.Plugins["forecast"].AcceptedKey != "" {
		t.Fatalf("revoke: %+v", revoked.Plugins)
	}
	if revoked.Plugins["notes"].AcceptedKey == "" || len(revoked.Plugins["notes"].Config) != 0 {
		t.Fatalf("notes marker = %+v", revoked.Plugins["notes"])
	}
	again := Trust(trusted, other)
	if len(again.TrustedPluginKeys) != 1 {
		t.Fatalf("trust duplicated: %v", again.TrustedPluginKeys)
	}
}

type memStore struct {
	vals map[ports.SecretRef]string
	fail bool
}

func (m *memStore) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	v, ok := m.vals[ref]
	if !ok || v == "" {
		return "", errors.New("not found")
	}
	return v, nil
}

func (m *memStore) Set(_ context.Context, ref ports.SecretRef, value string) error {
	if m.fail {
		return errors.New("full")
	}
	if m.vals == nil {
		m.vals = map[ports.SecretRef]string{}
	}
	m.vals[ref] = value
	return nil
}

func archive(t *testing.T, id string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	body := fmt.Sprintf("id: %q\nversion: \"0.1.0\"\ndescription: \"A weather plugin\"\nauthor: \"kleia\"\ntype: \"wasm\"\ncapabilities: []\ndomains: []\nmodule_tools: []\nconfig_schema: {\"type\": \"object\"}\n", id)
	for name, payload := range map[string][]byte{"plugin.yaml": []byte(body), "bin/plugin.wasm": []byte("wasm")} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func place(t *testing.T, dir string, zip, sig []byte) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, archiveName)
	if err := os.WriteFile(path, zip, 0o600); err != nil {
		t.Fatal(err)
	}
	if sig != nil {
		if err := os.WriteFile(filepath.Join(dir, signatureName), sig, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestInvalidSignatureDoesNotReplace(t *testing.T) {
	root := t.TempDir()
	svc := New(appdirs.In(root), &memStore{})
	zip := archive(t, "weather")
	_, priv, err := ed25519.GenerateKey(bytes.NewReader(bytes.Repeat([]byte{9}, 64)))
	if err != nil {
		t.Fatal(err)
	}
	good := signBytes(zip, priv)
	picked := place(t, filepath.Join(root, "picked"), zip, good)
	if _, err := svc.Install(context.Background(), picked, ports.Settings{}); err != nil {
		t.Fatal(err)
	}
	installedZip, err := os.ReadFile(filepath.Join(root, "plugins", "weather", archiveName))
	if err != nil {
		t.Fatal(err)
	}
	installedSig, err := os.ReadFile(filepath.Join(root, "plugins", "weather", signatureName))
	if err != nil {
		t.Fatal(err)
	}
	bad := place(t, filepath.Join(root, "bad"), zip, detachedBad(priv))
	_, err = svc.Install(context.Background(), bad, ports.Settings{})
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.PluginInvalidSignature {
		t.Fatalf("error %v", err)
	}
	gotZip, err := os.ReadFile(filepath.Join(root, "plugins", "weather", archiveName))
	if err != nil {
		t.Fatal(err)
	}
	gotSig, err := os.ReadFile(filepath.Join(root, "plugins", "weather", signatureName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotZip, installedZip) || !bytes.Equal(gotSig, installedSig) {
		t.Fatal("installed copy was replaced")
	}
}

func detachedBad(priv ed25519.PrivateKey) []byte {
	return signBytes([]byte("not-the-archive"), priv)
}

func TestOtherKeyDoesNotOverwriteMarker(t *testing.T) {
	root := t.TempDir()
	svc := New(appdirs.In(root), &memStore{})
	zip := archive(t, "weather")
	_, first, err := ed25519.GenerateKey(bytes.NewReader(bytes.Repeat([]byte{4}, 64)))
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := ed25519.GenerateKey(bytes.NewReader(bytes.Repeat([]byte{5}, 64)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	firstPath := place(t, filepath.Join(root, "first"), zip, signBytes(zip, first))
	result, err := svc.Install(ctx, firstPath, ports.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	settings := Accept(ports.Settings{}, "weather", result.PublicKey)
	kept := settings.Plugins["weather"].AcceptedKey
	secondPath := place(t, filepath.Join(root, "second"), zip, signBytes(zip, second))
	result, err = svc.Install(ctx, secondPath, settings)
	if err != nil {
		t.Fatal(err)
	}
	if result.Class != ClassUntrusted || result.Accepted {
		t.Fatalf("replacement: %+v", result)
	}
	if settings.Plugins["weather"].AcceptedKey != kept {
		t.Fatal("stored key was overwritten")
	}
	again, err := svc.Classify(ctx, "weather", settings)
	if err != nil {
		t.Fatal(err)
	}
	if again.Accepted || again.Class != ClassUntrusted {
		t.Fatalf("classify after replacement: %+v", again)
	}
}

func TestSecondUnsignedInstallReusesMachineKey(t *testing.T) {
	root := t.TempDir()
	keys := &memStore{}
	svc := New(appdirs.In(root), keys)
	ctx := context.Background()
	first := place(t, filepath.Join(root, "a"), archive(t, "weather"), nil)
	if _, err := svc.Install(ctx, first, ports.Settings{}); err != nil {
		t.Fatal(err)
	}
	stored := keys.vals[MachineRef]
	second := place(t, filepath.Join(root, "b"), archive(t, "forecast"), nil)
	got, err := svc.Install(ctx, second, ports.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Class != ClassLocal || !got.Accepted || keys.vals[MachineRef] != stored {
		t.Fatalf("class %s accepted %v", got.Class, got.Accepted)
	}
}

func TestStoreFailureLeavesNoCopy(t *testing.T) {
	root := t.TempDir()
	keys := &memStore{fail: true}
	svc := New(appdirs.In(root), keys)
	path := place(t, filepath.Join(root, "picked"), archive(t, "weather"), nil)
	if _, err := svc.Install(context.Background(), path, ports.Settings{}); err == nil {
		t.Fatal("install succeeded without a machine key")
	}
	if _, err := os.Stat(filepath.Join(root, "plugins", "weather")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("copy left behind: %v", err)
	}
}

func TestUnusableMachineKeyIsNotReplaced(t *testing.T) {
	root := t.TempDir()
	keys := &memStore{vals: map[ports.SecretRef]string{MachineRef: "!!!"}}
	svc := New(appdirs.In(root), keys)
	path := place(t, filepath.Join(root, "picked"), archive(t, "weather"), nil)
	_, err := svc.Install(context.Background(), path, ports.Settings{})
	if err == nil || bytes.Contains([]byte(err.Error()), []byte("!!!")) {
		t.Fatalf("error %v", err)
	}
	if keys.vals[MachineRef] != "!!!" {
		t.Fatal("unusable machine key was replaced")
	}
	if _, statErr := os.Stat(filepath.Join(root, "plugins", "weather")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("copy left behind: %v", statErr)
	}
}
