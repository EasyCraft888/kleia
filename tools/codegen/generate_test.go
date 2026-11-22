package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestStandinClientMatchesGenerator(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "standin.go")
	if err := run([]string{
		"-in", filepath.Join("testdata", "standin.json"),
		"-out", out,
		"-package", "modules",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	committed := filepath.Join(filepath.Dir(file), "..", "..", "pkg", "sdk", "modules", "standin.go")
	want, err := os.ReadFile(committed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(normalize(got), normalize(want)) {
		t.Fatalf("pkg/sdk/modules/standin.go drifted; regenerate it with tools/codegen\n--- generated ---\n%s\n--- committed ---\n%s", got, want)
	}
	if !bytes.Contains(got, []byte(`"standin.echo"`)) {
		t.Fatal("generated client does not call standin.echo")
	}
}

func TestGenerateRejectsUnsupportedType(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "tools.json")
	body := []byte(`[{"name":"standin.echo","description":"returns text.","inputSchema":{"type":"object","properties":{"n":{"type":"number"}}}}]`)
	if err := os.WriteFile(in, body, 0o600); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"-in", in, "-out", filepath.Join(dir, "out.go"), "-package", "modules"})
	if err == nil || !strings.Contains(err.Error(), "unsupported type") {
		t.Fatalf("err = %v", err)
	}
}

func normalize(src []byte) []byte {
	return bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
}
