package acceptance_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/cucumber/godog"
	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/adapters/keyring"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/signing"
	"github.com/easycraft/kleia/internal/ports"
)

// *keyring.Store implements signing.Store. Scenarios use memStore and do not
// call the system keychain.
var _ signing.Store = (*keyring.Store)(nil)

// signatureWorld installs archives through the signing service and an
// in-memory secret store. The picked file is mode 0400 so a write open fails.
type signatureWorld struct {
	root     string
	dirs     appdirs.Dirs
	keys     *memStore
	svc      *signing.Service
	source   string
	lastID   string
	zipBytes []byte
	sigBytes []byte
	other    ed25519.PrivateKey
	shared   []byte
	notesKey string
	machine  ed25519.PrivateKey
	settings ports.Settings
	instErr  error
	saved    ports.Settings
}

type memStore struct {
	vals map[ports.SecretRef]string
}

func (m *memStore) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	v, ok := m.vals[ref]
	if !ok || v == "" {
		return "", errors.New("not found")
	}
	return v, nil
}

func (m *memStore) Set(_ context.Context, ref ports.SecretRef, value string) error {
	if value == "" {
		return errors.New("empty")
	}
	if m.vals == nil {
		m.vals = map[ports.SecretRef]string{}
	}
	m.vals[ref] = value
	return nil
}

func (sw *signatureWorld) ensure() error {
	if sw.svc != nil {
		return nil
	}
	root, err := os.MkdirTemp("", "kleia-sign-")
	if err != nil {
		return err
	}
	sw.root = root
	sw.dirs = appdirs.In(root)
	sw.keys = &memStore{}
	sw.svc = signing.New(sw.dirs, sw.keys)
	return nil
}

func (sw *signatureWorld) writeArchive(id string, priv ed25519.PrivateKey, bad bool) error {
	if err := sw.ensure(); err != nil {
		return err
	}
	var archive pluginWorld
	archive.baseline()
	archive.id = id
	reader, _, err := archive.reader()
	if err != nil {
		return err
	}
	zip, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	dir := filepath.Join(sw.root, "picked-"+id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "plugin.zip")
	if err := os.WriteFile(path, zip, 0o600); err != nil {
		return err
	}
	sw.source = path
	sw.lastID = id
	sw.zipBytes = zip
	sw.sigBytes = nil
	if priv != nil {
		sig := detached(zip, priv, bad)
		sigPath := filepath.Join(dir, "plugin.sig")
		if err := os.WriteFile(sigPath, sig, 0o600); err != nil {
			return err
		}
		if err := os.Chmod(sigPath, 0o400); err != nil {
			return err
		}
		sw.sigBytes = sig
	}
	return os.Chmod(path, 0o400)
}

func detached(zip []byte, priv ed25519.PrivateKey, bad bool) []byte {
	pub := priv.Public().(ed25519.PublicKey)
	msg := zip
	if bad {
		msg = []byte("not-the-archive")
	}
	sig := ed25519.Sign(priv, msg)
	return fmt.Appendf(nil, "version: 1\npublic_key: %q\nsignature: %q\n",
		base64.StdEncoding.EncodeToString(pub),
		base64.StdEncoding.EncodeToString(sig))
}

func (sw *signatureWorld) install() error {
	if err := sw.ensure(); err != nil {
		return err
	}
	_, sw.instErr = sw.svc.Install(context.Background(), sw.source, sw.settings)
	return nil
}

func (sw *signatureWorld) installed(id string) (zip, sig []byte, err error) {
	dir := filepath.Join(sw.dirs.Plugins, id)
	zip, err = os.ReadFile(filepath.Join(dir, "plugin.zip"))
	if err != nil {
		return nil, nil, err
	}
	sig, err = os.ReadFile(filepath.Join(dir, "plugin.sig"))
	return zip, sig, err
}

func (sw *signatureWorld) sourceUnchanged() error {
	if sw.instErr != nil {
		return sw.instErr
	}
	got, err := os.ReadFile(sw.source)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, sw.zipBytes) {
		return errors.New("source archive changed")
	}
	return nil
}

func (sw *signatureWorld) machineStored(ref string) error {
	if ref != string(signing.MachineRef) {
		return fmt.Errorf("secret ref %s", ref)
	}
	raw, err := sw.keys.Get(context.Background(), signing.MachineRef)
	if err != nil || raw == "" {
		return fmt.Errorf("machine key missing: %w", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(decoded) != ed25519.PrivateKeySize {
		return errors.New("machine key is not a private key")
	}
	sw.machine = decoded
	return nil
}

func (sw *signatureWorld) signedByMachine() error {
	zip, sig, err := sw.installed(sw.lastID)
	if err != nil {
		return err
	}
	if !bytes.Equal(zip, sw.zipBytes) {
		return errors.New("installed zip is not the source zip")
	}
	var env struct {
		Version   int    `yaml:"version"`
		PublicKey string `yaml:"public_key"`
		Signature string `yaml:"signature"`
	}
	if err := yaml.Unmarshal(sig, &env); err != nil {
		return err
	}
	if env.Version != 1 {
		return fmt.Errorf("signature version %d", env.Version)
	}
	pub, err := base64.StdEncoding.DecodeString(env.PublicKey)
	if err != nil {
		return err
	}
	rawSig, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, zip, rawSig) {
		return errors.New("installed signature does not verify")
	}
	if !bytes.Equal(pub, sw.machine.Public().(ed25519.PublicKey)) {
		return errors.New("installed signature is not the machine key")
	}
	return nil
}

func (sw *signatureWorld) classOf(id, class string, accepted bool) error {
	if sw.instErr != nil {
		return sw.instErr
	}
	got, err := sw.svc.Classify(context.Background(), id, sw.settings)
	if err != nil {
		return err
	}
	if string(got.Class) != class || got.Accepted != accepted {
		return fmt.Errorf("class %s accepted %v", got.Class, got.Accepted)
	}
	return nil
}

func (sw *signatureWorld) refused(code string) error {
	coded, ok := errcode.As(sw.instErr)
	if !ok || string(coded.Code) != code {
		return fmt.Errorf("install error %w, want %s", sw.instErr, code)
	}
	return nil
}

func (sw *signatureWorld) absent(id string) error {
	_, err := os.Stat(filepath.Join(sw.dirs.Plugins, id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("plugin directory %s exists", id)
}

func (sw *signatureWorld) copiedUnchanged() error {
	if sw.instErr != nil {
		return sw.instErr
	}
	got, err := os.ReadFile(sw.source)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, sw.zipBytes) {
		return errors.New("source archive changed")
	}
	sigPath := filepath.Join(filepath.Dir(sw.source), "plugin.sig")
	gotSig, err := os.ReadFile(sigPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(gotSig, sw.sigBytes) {
		return errors.New("source signature changed")
	}
	zip, sig, err := sw.installed(sw.lastID)
	if err != nil {
		return err
	}
	if !bytes.Equal(zip, sw.zipBytes) || !bytes.Equal(sig, sw.sigBytes) {
		return errors.New("installed copy differs from the source")
	}
	return nil
}

func (sw *signatureWorld) accept(id string) error {
	if sw.instErr != nil {
		return sw.instErr
	}
	got, err := sw.svc.Classify(context.Background(), id, sw.settings)
	if err != nil {
		return err
	}
	sw.settings = signing.Accept(sw.settings, id, got.PublicKey)
	return nil
}

func freshKey() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	return ed25519.GenerateKey(rand.Reader)
}

func registerSignature(sc *godog.ScenarioContext, current func() *signatureWorld) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if sw := current(); sw != nil && sw.root != "" {
			if rerr := os.RemoveAll(sw.root); err == nil {
				err = rerr
			}
		}
		return ctx, err
	})
	step(sc, `^an unsigned plugin archive "([^"]*)"$`, func(id string) error {
		return current().writeArchive(id, nil, false)
	})
	step(sc, `^a plugin archive "([^"]*)" with a signature that does not verify$`, func(id string) error {
		_, priv, err := freshKey()
		if err != nil {
			return err
		}
		return current().writeArchive(id, priv, true)
	})
	step(sc, `^a plugin archive "([^"]*)" signed by another key$`, func(id string) error {
		pub, priv, err := freshKey()
		if err != nil {
			return err
		}
		sw := current()
		sw.other = priv
		sw.shared = pub
		return sw.writeArchive(id, priv, false)
	})
	step(sc, `^the archive is installed$`, func() error {
		return current().install()
	})
	step(sc, `^the source archive is unchanged$`, func() error {
		return current().sourceUnchanged()
	})
	step(sc, `^the machine key is stored under "([^"]*)"$`, func(ref string) error {
		return current().machineStored(ref)
	})
	step(sc, `^the installed copy is signed by that key$`, func() error {
		return current().signedByMachine()
	})
	step(sc, `^the installed copy classifies as "([^"]*)"$`, func(class string) error {
		sw := current()
		return sw.classOf(sw.lastID, class, true)
	})
	step(sc, `^the install is refused with "([^"]*)"$`, func(code string) error {
		return current().refused(code)
	})
	step(sc, `^the plugin directory "([^"]*)" is absent$`, func(id string) error {
		return current().absent(id)
	})
	step(sc, `^the installed archive and signature match the source bytes$`, func() error {
		return current().copiedUnchanged()
	})
	step(sc, `^the installed copy classifies as "([^"]*)" and is not accepted$`, func(class string) error {
		sw := current()
		return sw.classOf(sw.lastID, class, false)
	})
	step(sc, `^the plugin "([^"]*)" is accepted$`, func(id string) error {
		return current().accept(id)
	})
	step(sc, `^a plugin archive "([^"]*)" signed by the same key is installed$`, func(id string) error {
		sw := current()
		if err := sw.writeArchive(id, sw.other, false); err != nil {
			return err
		}
		if err := sw.install(); err != nil {
			return err
		}
		return sw.instErr
	})
	step(sc, `^the plugin "([^"]*)" classifies as "([^"]*)" and is accepted$`, func(id, class string) error {
		return current().classOf(id, class, true)
	})
	step(sc, `^the plugin "([^"]*)" classifies as "([^"]*)" and is not accepted$`, func(id, class string) error {
		return current().classOf(id, class, false)
	})
	step(sc, `^the plugins "([^"]*)" and "([^"]*)" are accepted under one key$`, func(a, b string) error {
		sw := current()
		if err := sw.ensure(); err != nil {
			return err
		}
		pub, _, err := freshKey()
		if err != nil {
			return err
		}
		sw.shared = pub
		sw.settings = signing.Accept(sw.settings, a, pub)
		sw.settings = signing.Accept(sw.settings, b, pub)
		return nil
	})
	step(sc, `^the plugin "([^"]*)" is accepted under another key$`, func(id string) error {
		sw := current()
		pub, _, err := freshKey()
		if err != nil {
			return err
		}
		sw.notesKey = base64.StdEncoding.EncodeToString(pub)
		sw.settings = signing.Accept(sw.settings, id, pub)
		return nil
	})
	step(sc, `^the first key is on the trust list$`, func() error {
		sw := current()
		sw.settings = signing.Trust(sw.settings, sw.shared)
		return nil
	})
	step(sc, `^that key is revoked$`, func() error {
		sw := current()
		sw.settings = signing.Revoke(sw.settings, sw.shared)
		return nil
	})
	step(sc, `^the settings are saved once$`, func() error {
		sw := current()
		if err := sw.ensure(); err != nil {
			return err
		}
		store := yamlconfig.New(sw.dirs.ConfigFile())
		if err := store.Save(sw.settings); err != nil {
			return err
		}
		loaded, err := store.Load(context.Background())
		if err != nil {
			return err
		}
		sw.saved = loaded
		return nil
	})
	step(sc, `^the saved trust list is empty$`, func() error {
		sw := current()
		if len(sw.saved.TrustedPluginKeys) != 0 {
			return fmt.Errorf("trust list still has %d keys", len(sw.saved.TrustedPluginKeys))
		}
		raw, err := os.ReadFile(sw.dirs.ConfigFile())
		if err != nil {
			return err
		}
		revoked := base64.StdEncoding.EncodeToString(sw.shared)
		if bytes.Contains(raw, []byte(revoked)) {
			return errors.New("revoked key still in the settings file")
		}
		if !bytes.Contains(raw, []byte(sw.notesKey)) {
			return errors.New("the other accepted key is missing from the settings file")
		}
		return nil
	})
	step(sc, `^the plugins "([^"]*)" and "([^"]*)" have no accepted key$`, func(a, b string) error {
		sw := current()
		for _, id := range []string{a, b} {
			plugin, ok := sw.saved.Plugins[id]
			if !ok {
				return fmt.Errorf("plugin %s missing", id)
			}
			if plugin.AcceptedKey != "" {
				return fmt.Errorf("plugin %s still has an accepted key", id)
			}
		}
		return nil
	})
	step(sc, `^the plugin "([^"]*)" keeps its accepted key$`, func(id string) error {
		sw := current()
		plugin, ok := sw.saved.Plugins[id]
		if !ok || plugin.AcceptedKey != sw.notesKey {
			return fmt.Errorf("plugin %s lost its accepted key", id)
		}
		return nil
	})
}
