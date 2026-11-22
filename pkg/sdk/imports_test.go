package sdk_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestPackageDoesNotImportTheHostRuntime(t *testing.T) {
	if err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rejectHostImports(t, path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func rejectHostImports(t *testing.T, path string) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range file.Imports {
		imported, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		if imported == "github.com/tetratelabs/wazero" || strings.HasPrefix(imported, "github.com/tetratelabs/wazero/") {
			t.Errorf("%s imports %s", path, imported)
		}
		if imported == "github.com/easycraft/kleia/internal" || strings.HasPrefix(imported, "github.com/easycraft/kleia/internal/") {
			t.Errorf("%s imports %s", path, imported)
		}
	}
}
