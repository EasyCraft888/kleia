package ports_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestTextTokensRoundsUp(t *testing.T) {
	for size, want := range map[int64]int{0: 0, 1: 1, 4: 1, 5: 2, 8000: 2000, 8001: 2001} {
		if got := ports.TextTokens(size); got != want {
			t.Errorf("%d bytes: %d tokens, want %d", size, got, want)
		}
	}
}
