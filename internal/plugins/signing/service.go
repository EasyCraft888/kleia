package signing

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/plugins/manifest"
	"github.com/easycraft/kleia/internal/ports"
)

// Service installs a plugin archive and classifies the installed copy.
type Service struct {
	dir  string
	keys Store
}

// New classifies archives under dirs.Plugins. keys holds the machine private key.
func New(dirs appdirs.Dirs, keys Store) *Service {
	return &Service{dir: dirs.Plugins, keys: keys}
}

// Install reads zipPath and never writes it. An unsigned archive is signed
// with the machine key on the installed copy. A signature that does not
// verify is refused and does not replace an installed copy.
func (s *Service) Install(ctx context.Context, zipPath string, settings ports.Settings) (Result, error) {
	zip, err := readOnly(zipPath)
	if err != nil {
		return Result{}, err
	}
	sig, err := readOnly(filepath.Join(filepath.Dir(zipPath), signatureName))
	if errors.Is(err, os.ErrNotExist) {
		return s.installUnsigned(ctx, zip, settings)
	}
	if err != nil {
		return Result{}, err
	}
	return s.installSigned(ctx, zip, sig, settings)
}

// Classify reads the installed copy of id and classifies its signature.
func (s *Service) Classify(ctx context.Context, id string, settings ports.Settings) (Result, error) {
	dir := filepath.Join(s.dir, id)
	zip, err := readOnly(filepath.Join(dir, archiveName))
	if err != nil {
		return Result{}, err
	}
	sig, err := readOnly(filepath.Join(dir, signatureName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Result{}, invalidSignature()
		}
		return Result{}, err
	}
	pub, err := verifyBytes(zip, sig)
	if err != nil {
		return Result{}, err
	}
	machine, err := s.machinePublic(ctx)
	if err != nil {
		return Result{}, err
	}
	return classify(pub, machine, id, settings), nil
}

func (s *Service) installSigned(ctx context.Context, zip, sig []byte, settings ports.Settings) (Result, error) {
	pub, err := verifyBytes(zip, sig)
	if err != nil {
		return Result{}, err
	}
	id, err := pluginID(zip)
	if err != nil {
		return Result{}, err
	}
	if err := s.commit(id, zip, sig); err != nil {
		return Result{}, err
	}
	machine, err := s.machinePublic(ctx)
	if err != nil {
		return Result{}, err
	}
	return classify(pub, machine, id, settings), nil
}

func (s *Service) installUnsigned(ctx context.Context, zip []byte, settings ports.Settings) (Result, error) {
	id, err := pluginID(zip)
	if err != nil {
		return Result{}, err
	}
	priv, err := s.ensureMachine(ctx)
	if err != nil {
		return Result{}, err
	}
	sig := signBytes(zip, priv)
	if err := s.commit(id, zip, sig); err != nil {
		return Result{}, err
	}
	pub := priv.Public().(ed25519.PublicKey)
	return classify(pub, pub, id, settings), nil
}

// commit writes the pair under a staging directory and publishes it only
// when both files are in place. A failed write removes the staging copy
// and leaves an existing install where it is.
func (s *Service) commit(id string, zip, sig []byte) error {
	final := filepath.Join(s.dir, id)
	staging := filepath.Join(s.dir, id+".installing")
	if err := os.RemoveAll(staging); err != nil {
		return fmt.Errorf("signing: %w", err)
	}
	if err := writePair(staging, zip, sig); err != nil {
		_ = os.RemoveAll(staging)
		return err
	}
	if err := os.RemoveAll(final); err != nil {
		_ = os.RemoveAll(staging)
		return fmt.Errorf("signing: %w", err)
	}
	if err := os.Rename(staging, final); err != nil {
		_ = os.RemoveAll(staging)
		return fmt.Errorf("signing: %w", err)
	}
	return nil
}

func writePair(dir string, zip, sig []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("signing: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, archiveName), zip, 0o600); err != nil {
		return fmt.Errorf("signing: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, signatureName), sig, 0o600); err != nil {
		return fmt.Errorf("signing: %w", err)
	}
	return nil
}

// idHost is the capability set this host can grant. Reading the id must
// accept it: an empty set would refuse every plugin that declares "modules",
// and the installed copy would never be written.
var idHost = manifest.Host{Capabilities: []string{"modules"}}

func pluginID(zip []byte) (string, error) {
	got, err := manifest.Open(bytes.NewReader(zip), int64(len(zip)), idHost)
	if err != nil {
		return "", fmt.Errorf("signing: %w", err)
	}
	return got.ID, nil
}

// readOnly opens path for reading. The archive the user picked is never
// opened for write; the plugins directory is written directly because
// fsguard returns ErrProtected for it.
func readOnly(path string) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: read-only. The picked archive is not a path the agent chose inside the app.
	if err != nil {
		return nil, fmt.Errorf("signing: read: %w", err)
	}
	return data, nil
}

func (s *Service) machinePublic(ctx context.Context) (ed25519.PublicKey, error) {
	priv, ok, err := s.machinePrivate(ctx)
	if err != nil || !ok {
		return nil, err
	}
	return priv.Public().(ed25519.PublicKey), nil
}

// storedMachine reports the secret value. A missing secret is not an error:
// the key is created on the first unsigned install, and a foreign plugin
// can be classified before that.
func (s *Service) storedMachine(ctx context.Context) (string, bool) {
	raw, err := s.keys.Get(ctx, MachineRef)
	if err != nil || raw == "" {
		return "", false
	}
	return raw, true
}

func (s *Service) machinePrivate(ctx context.Context) (ed25519.PrivateKey, bool, error) {
	raw, ok := s.storedMachine(ctx)
	if !ok {
		return nil, false, nil
	}
	priv, err := decodePrivate(raw)
	if err != nil {
		return nil, false, err
	}
	return priv, true, nil
}

func (s *Service) ensureMachine(ctx context.Context) (ed25519.PrivateKey, error) {
	priv, ok, err := s.machinePrivate(ctx)
	if err != nil {
		return nil, err
	}
	if ok {
		return priv, nil
	}
	_, priv, err = ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("signing: generate machine key: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(priv)
	if err := s.keys.Set(ctx, MachineRef, encoded); err != nil {
		return nil, fmt.Errorf("signing: store machine key: %w", err)
	}
	return priv, nil
}
