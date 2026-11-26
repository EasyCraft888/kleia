package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
)

func refusal(t *testing.T, err error) errcode.Code {
	t.Helper()
	c, ok := errcode.As(err)
	if !ok {
		t.Fatalf("error %v is not a refusal", err)
	}
	return c.Code
}

func tree(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	for i := range n {
		if err := os.WriteFile(filepath.Join(dir, string(rune('a'+i))), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Past the budget, a git folder or a work tree is refused, not passed.
func TestAWalkOverItsBudgetIsRefused(t *testing.T) {
	dir := tree(t, 5)
	budget := 6 // the folder and its five files
	if err := noLinks(dir, "", &budget); err != nil {
		t.Errorf("within the budget: %v", err)
	}
	budget = 3
	if code := refusal(t, noLinks(dir, "", &budget)); code != errcode.GitRepoOutsideFolders {
		t.Errorf("code %s", code)
	}
	r := &repository{root: dir, gitdir: filepath.Join(dir, ".git"), commondir: filepath.Join(dir, ".git")}
	if err := r.nested(6); err != nil {
		t.Errorf("within the budget: %v", err)
	}
	if code := refusal(t, r.nested(3)); code != errcode.GitNestedRepository {
		t.Errorf("code %s", code)
	}
}
