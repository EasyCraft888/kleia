package knowledge_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/modules/knowledge"
)

func TestChunkKeepsParagraphsTogether(t *testing.T) {
	got := knowledge.Chunk("First paragraph.\r\n\r\nSecond paragraph.\n\n\n\n# Heading\n\nUnder the heading.")
	want := []string{"First paragraph.\n\nSecond paragraph.", "# Heading\n\nUnder the heading."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("chunks %q", got)
	}
	if len(knowledge.Chunk("  \n\n ")) != 0 {
		t.Error("an empty text has chunks")
	}
}

func TestChunkCutsLongParagraphsAtASpace(t *testing.T) {
	para := strings.Repeat("mot é ", 600) // 3600 characters
	got := knowledge.Chunk("Intro.\n\n" + para + "\n\nEnd.")
	if got[0] != "Intro." {
		t.Fatalf("first chunk %q", got[0])
	}
	for _, c := range got {
		if utf8.RuneCountInString(c) > knowledge.MaxChunk {
			t.Fatalf("chunk of %d characters", utf8.RuneCountInString(c))
		}
		if strings.HasPrefix(c, "é") && !strings.HasPrefix(c, "é ") {
			t.Fatalf("cut inside a word: %q", c[:10])
		}
	}
	if !strings.HasSuffix(got[len(got)-1], "End.") {
		t.Errorf("last chunk %q", got[len(got)-1])
	}
	// No space at all: cut at the limit.
	long := strings.Repeat("x", 2500)
	if got := knowledge.Chunk(long); len(got) != 3 || len(got[0]) != knowledge.MaxChunk {
		t.Errorf("%d chunks", len(got))
	}
	// Paragraphs that do not fit together are split.
	a, b := strings.Repeat("a ", 400), strings.Repeat("b ", 400)
	if got := knowledge.Chunk(a + "\n\n" + b); len(got) != 2 {
		t.Errorf("%d chunks", len(got))
	}
}
