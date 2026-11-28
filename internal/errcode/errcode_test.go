package errcode_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
)

func TestErrorTextIsCodeAndParams(t *testing.T) {
	err := errcode.Wrap(errcode.AgentTurnLimit, errors.New("internal details"), "max", "20")
	if err.Error() != "agent.turn_limit max=20" {
		t.Errorf("Error() = %q", err.Error())
	}
	wrapped := fmt.Errorf("context: %w", err)
	coded, ok := errcode.As(wrapped)
	if !ok || coded.Code != errcode.AgentTurnLimit || coded.Params["max"] != "20" {
		t.Errorf("As = %+v, %v", coded, ok)
	}
	if coded.Cause() == nil {
		t.Error("cause lost")
	}
}

// Every Code constant of the package is in the catalogue.
func TestCatalogueIsComplete(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "errcode.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []errcode.Code
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			v := spec.(*ast.ValueSpec)
			if id, ok := v.Type.(*ast.Ident); !ok || id.Name != "Code" {
				continue
			}
			for _, value := range v.Values {
				lit := value.(*ast.BasicLit)
				declared = append(declared, errcode.Code(strings.Trim(lit.Value, `"`)))
			}
		}
	}
	slices.Sort(declared)
	if !slices.Equal(declared, errcode.Catalogue()) {
		t.Errorf("declared %v\ncatalogue %v", declared, errcode.Catalogue())
	}
}

// Every catalogue code has a translation errors.<code> in every locale of
// the frontend.
func TestCatalogueIsTranslated(t *testing.T) {
	dir := filepath.Join("..", "..", "frontend", "src", "shared", "i18n", "locales")
	for _, locale := range []string{"en", "fr"} {
		data, err := os.ReadFile(filepath.Join(dir, locale+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var tree map[string]any
		if err := json.Unmarshal(data, &tree); err != nil {
			t.Fatalf("%s.json: %v", locale, err)
		}
		for _, code := range errcode.Catalogue() {
			if !translated(tree, "errors."+string(code)) {
				t.Errorf("%s.json: no translation errors.%s", locale, code)
			}
		}
	}
}

func translated(tree map[string]any, key string) bool {
	var node any = tree
	for _, part := range strings.Split(key, ".") {
		m, ok := node.(map[string]any)
		if !ok {
			return false
		}
		node = m[part]
	}
	s, ok := node.(string)
	return ok && s != ""
}

func TestPassesThroughTranscription(t *testing.T) {
	for code, want := range map[errcode.Code]bool{
		errcode.SettingsProviderUnauthorized:   true,
		errcode.SettingsProviderUnsupported:    true,
		errcode.SettingsToolkitOutdated:        true,
		errcode.TranscriptionFileTooLarge:      true,
		errcode.TranscriptionFormatUnsupported: true,
		errcode.TranscriptionNotConfigured:     true,
		errcode.TranscriptionUnavailable:       false,
		errcode.ToolFailed:                     false,
	} {
		if got := errcode.PassesThroughTranscription(code); got != want {
			t.Errorf("%s: %v", code, got)
		}
	}
}
