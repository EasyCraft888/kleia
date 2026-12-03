package artifact_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/domain/artifact"
)

func TestReplacePassageChangesAPassageFoundOnceOnly(t *testing.T) {
	page := "<h1>Budget</h1><p>Rent</p><p>Food</p>"
	for _, test := range []struct {
		old, replacement string
		want             string
		count            int
	}{
		{old: "Rent", replacement: "Rent and heating", want: "<h1>Budget</h1><p>Rent and heating</p><p>Food</p>", count: 1},
		{old: "Salaries", replacement: "Wages", want: page, count: 0},
		{old: "<p>", replacement: "<li>", want: page, count: 2},
		{old: "", replacement: "x", want: page, count: 0},
		{old: "<p>Food</p>", replacement: "", want: "<h1>Budget</h1><p>Rent</p>", count: 1},
	} {
		got, count := artifact.ReplacePassage(page, test.old, test.replacement)
		if got != test.want || count != test.count {
			t.Errorf("ReplacePassage(%q, %q) = %q, %d; want %q, %d", test.old, test.replacement, got, count, test.want, test.count)
		}
	}
}
