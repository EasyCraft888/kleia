package installer

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/signing"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

type memKeys struct {
	vals map[ports.SecretRef]string
}

func (m *memKeys) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	v, ok := m.vals[ref]
	if !ok || v == "" {
		return "", errors.New("not found")
	}
	return v, nil
}

func (m *memKeys) Set(_ context.Context, ref ports.SecretRef, value string) error {
	if m.vals == nil {
		m.vals = map[ports.SecretRef]string{}
	}
	m.vals[ref] = value
	return nil
}

func testService(t *testing.T, tool string) (*Service, *registry.Registry, string) {
	t.Helper()
	root := t.TempDir()
	pol, err := policy.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	log := &commandtest.Log{}
	core, err := command.NewCore(command.Deps{
		Policy:   pol,
		Approver: &commandtest.Approver{Log: log},
		Journal:  &commandtest.Journal{Log: log},
	})
	if err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	svc, err := New(Deps{
		Dirs:     appdirs.In(root),
		Keys:     &memKeys{},
		Host:     &listHost{tool: tool},
		Registry: reg,
		Core:     core,
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, reg, root
}

func archive(t *testing.T, id string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	body := fmt.Sprintf("id: %q\nversion: \"0.1.0\"\ndescription: \"A weather plugin\"\nauthor: \"kleia\"\ntype: \"wasm\"\ncapabilities: []\ndomains: []\nmodule_tools: []\nconfig_schema: {\"type\": \"object\"}\n", id)
	for name, payload := range map[string][]byte{
		"plugin.yaml":     []byte(body),
		"bin/plugin.wasm": []byte("wasm"),
	} {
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
	path := filepath.Join(dir, "plugin.zip")
	if err := os.WriteFile(path, zip, 0o600); err != nil {
		t.Fatal(err)
	}
	if sig != nil {
		if err := os.WriteFile(filepath.Join(dir, "plugin.sig"), sig, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func signZip(zip []byte, priv ed25519.PrivateKey) []byte {
	pub := priv.Public().(ed25519.PublicKey)
	sig := ed25519.Sign(priv, zip)
	return fmt.Appendf(nil, "version: 1\npublic_key: %q\nsignature: %q\n",
		base64.StdEncoding.EncodeToString(pub),
		base64.StdEncoding.EncodeToString(sig))
}

func TestBadArchiveAndSignatureUseExistingCodes(t *testing.T) {
	svc, _, root := testService(t, "forecast")
	ctx := context.Background()
	bad := filepath.Join(root, "bad.zip")
	if err := os.WriteFile(bad, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Preview(ctx, bad, ports.Settings{})
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.PluginInvalidArchive {
		t.Fatalf("archive error %v", err)
	}

	zip := archive(t, "weather")
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sig := signZip([]byte("not-the-archive"), priv)
	path := place(t, filepath.Join(root, "picked"), zip, sig)
	before := append([]byte(nil), zip...)
	_, err = svc.Preview(ctx, path, ports.Settings{})
	coded, ok = errcode.As(err)
	if !ok || coded.Code != errcode.PluginInvalidSignature {
		t.Fatalf("signature error %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, before) {
		t.Fatal("picked archive changed")
	}
	if _, statErr := os.Stat(filepath.Join(root, "plugins", "weather")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("plugin directory: %v", statErr)
	}
}

func TestAcceptUnknownAuthorStoresTheKey(t *testing.T) {
	svc, reg, root := testService(t, "forecast")
	ctx := context.Background()
	zip := archive(t, "weather")
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	path := place(t, filepath.Join(root, "picked"), zip, signZip(zip, priv))
	preview, err := svc.Preview(ctx, path, ports.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Class != ClassUnknown || preview.Accepted || !preview.Agreement {
		t.Fatalf("preview %+v", preview)
	}
	if !slices.Contains(preview.Tools, "local.weather.forecast") {
		t.Fatalf("tools %v", preview.Tools)
	}
	next, err := svc.Accept(ctx, ports.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	plugin := next.Plugins["weather"]
	if !plugin.Enabled || plugin.AcceptedKey == "" || len(next.Permissions) != 0 {
		t.Fatalf("settings %+v", plugin)
	}
	if !slices.Contains(reg.Names(), "local.weather.forecast") {
		t.Fatalf("registry %v", reg.Names())
	}
	pub := priv.Public().(ed25519.PublicKey)
	if plugin.AcceptedKey != base64.StdEncoding.EncodeToString(pub) {
		t.Fatalf("accepted key %s", plugin.AcceptedKey)
	}
	if err := svc.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(reg.Names(), "local.weather.forecast") {
		t.Fatal("close left the tool registered")
	}
	if err := svc.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestTrustedAuthorHasNoMarker(t *testing.T) {
	svc, _, root := testService(t, "forecast")
	ctx := context.Background()
	zip := archive(t, "weather")
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	path := place(t, filepath.Join(root, "picked"), zip, signZip(zip, priv))
	settings := signing.Trust(ports.Settings{}, pub)
	preview, err := svc.Preview(ctx, path, settings)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Class != ClassTrusted || !preview.Accepted {
		t.Fatalf("preview %+v", preview)
	}
	next, err := svc.Accept(ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	if next.Plugins["weather"].AcceptedKey != "" || !next.Plugins["weather"].Enabled {
		t.Fatalf("settings %+v", next.Plugins["weather"])
	}
}

type listHost struct{ tool string }

func (h *listHost) Compile(context.Context, []byte, uint64) (ports.WasmHostModule, error) {
	return listModule{tool: h.tool}, nil
}

type listModule struct{ tool string }

func (m listModule) Instantiate(context.Context, ports.WasmGuestSpec) (ports.WasmGuest, error) {
	return listGuest(m), nil
}

func (m listModule) Close(context.Context) error { return nil }

type listGuest struct{ tool string }

func (g listGuest) Close(context.Context) error { return nil }

func (g listGuest) Exchange(_ context.Context, request []byte) ([]byte, error) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.Unmarshal(request, &req); err != nil {
		return nil, err
	}
	var result any
	switch req.Method {
	case "initialize":
		result = map[string]any{"ok": true}
	case "tools/list":
		result = map[string]any{"tools": []any{map[string]any{
			"name": g.tool, "description": g.tool, "inputSchema": json.RawMessage(`{"type":"object"}`),
		}}}
	default:
		return nil, fmt.Errorf("method %s", req.Method)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  json.RawMessage `json:"result"`
	}{JSONRPC: "2.0", ID: req.ID, Result: raw})
}
