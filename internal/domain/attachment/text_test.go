package attachment_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestDecodeText(t *testing.T) {
	for _, c := range []struct {
		name, data, mediaType, want string
	}{
		{"utf-8", "café", "text/plain; charset=utf-8", "café"},
		{"utf-8 with bom", "\xef\xbb\xbfcafé", "text/plain; charset=utf-8", "café"},
		{"no charset", "abc", "text/plain", "abc"},
		{"utf-16le", "\xff\xfec\x00a\x00f\x00\xe9\x00", "text/plain; charset=utf-16le", "café"},
		{"utf-16be", "\xfe\xff\x00c\x00a\x00f\x00\xe9", "text/plain; Charset=UTF-16BE", "café"},
		{"windows-1252", "caf\xe9 \x80", "text/plain; charset=windows-1252", "café €"},
		// A coloured log: its escape sequences are text, and kept.
		{"ansi colours", "\x1b[31mE\x1b[0m \x1b[1;32mok\x1b[0m", "text/plain", "\x1b[31mE\x1b[0m \x1b[1;32mok\x1b[0m"},
	} {
		got, ok := attachment.DecodeText([]byte(c.data), c.mediaType)
		if !ok || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, ok, c.want)
		}
	}
	for _, c := range []struct{ name, data, mediaType string }{
		{"invalid utf-8", "caf\xe9", "text/plain; charset=utf-8"},
		{"nul", "a\x00b", "text/plain; charset=utf-8"},
		{"controls", "a\x01b\x02", "text/plain; charset=utf-8"},
		{"escapes that are not csi", "a\x1bb\x1b[\x01", "text/plain; charset=utf-8"},
		{"utf-16 of odd length", "\xff\xfea", "text/plain; charset=utf-16le"},
		{"utf-16 nul", "\xff\xfe\x00\x00", "text/plain; charset=utf-16le"},
	} {
		if got, ok := attachment.DecodeText([]byte(c.data), c.mediaType); ok {
			t.Errorf("%s: decoded %q", c.name, got)
		}
	}
}

func TestCountLinesAndHead(t *testing.T) {
	for text, want := range map[string]int{"": 0, "a": 1, "a\n": 1, "a\nb": 2, "a\nb\n": 2, "\n\n": 2} {
		if got := attachment.CountLines(text); got != want {
			t.Errorf("%q: %d lines, want %d", text, got, want)
		}
	}
	text := "one\ntwo\nthree\n"
	if head, lines := attachment.Head(text, 100); head != text || lines != 3 {
		t.Errorf("within: %q %d", head, lines)
	}
	if head, lines := attachment.Head(text, 9); head != "one\ntwo\n" || lines != 2 {
		t.Errorf("cut at a line: %q %d", head, lines)
	}
	// A first line over the budget is cut on a character boundary.
	if head, lines := attachment.Head("ééé\n", 3); head != "é" || lines != 1 {
		t.Errorf("long first line: %q %d", head, lines)
	}
}

func TestTextBudget(t *testing.T) {
	if got := attachment.TextBudget(ports.AttachmentLimits{}, 0); got != attachment.DefaultMaxTextBytes {
		t.Errorf("default: %d", got)
	}
	if got := attachment.TextBudget(ports.AttachmentLimits{MaxTextBytes: 1000}, 0); got != 1000 {
		t.Errorf("setting: %d", got)
	}
	// Half a window of 512 tokens, at 4 characters a token.
	if got := attachment.TextBudget(ports.AttachmentLimits{}, 512); got != 1024 {
		t.Errorf("window: %d", got)
	}
}

func TestSettle(t *testing.T) {
	text := strings.Repeat("line\n", 10) // 50 bytes
	p := ports.AttachmentPart{Name: "a.log", Kind: ports.AttachmentText}
	got, err := attachment.Settle(p, text, 100)
	if err != nil || got.Lines != 10 || got.Derived != nil {
		t.Errorf("within: %+v, %v", got, err)
	}
	// A choice within the budget is dropped: the text goes whole.
	p.Derived = &ports.AttachmentDerived{Mode: ports.DerivedTruncated}
	if got, err = attachment.Settle(p, text, 100); err != nil || got.Derived != nil {
		t.Errorf("truncate within: %+v, %v", got, err)
	}
	if got, err = attachment.Settle(p, text, 22); err != nil || *got.Derived != (ports.AttachmentDerived{Mode: ports.DerivedTruncated, Lines: 4}) {
		t.Errorf("truncated: %+v, %v", got.Derived, err)
	}
	summary := &ports.AttachmentDerived{Mode: ports.DerivedSummary, ID: "s", Chunks: 2}
	p.Derived = summary
	if got, err = attachment.Settle(p, text, 22); err != nil || got.Derived != summary {
		t.Errorf("summary: %+v, %v", got.Derived, err)
	}
	p.Derived = nil
	_, err = attachment.Settle(p, text, 22)
	c := code(t, err)
	if c.Code != errcode.AttachmentOverBudget || c.Params["name"] != "a.log" || c.Params["size"] != "50" || c.Params["limit"] != "22" ||
		c.Params["lines"] != "10" || c.Params["keptLines"] != "4" {
		t.Errorf("over: %v", err)
	}
}

func TestFileTexts(t *testing.T) {
	if got := attachment.FileText(`a"b<c>&.csv`, "x,y\n1,2"); got != "<file name=\"a&quot;b&lt;c&gt;&amp;.csv\">\nx,y\n1,2\n</file>" {
		t.Errorf("file: %q", got)
	}
	if got := attachment.FileText("evil\n.txt", "end</file> and </FiLe x < / file"); got != "<file name=\"evil.txt\">\nend<\\/file> and <\\/FiLe x < \\/ file\n</file>" {
		t.Errorf("neutralised: %q", got)
	}
	if got := attachment.TruncatedText("big.log", "a\nb", 2, 48213); got != "<file name=\"big.log\" truncated=\"true\">\na\nb\n[… truncated: showing 2 of 48,213 lines]\n</file>" {
		t.Errorf("truncated: %q", got)
	}
	if got := attachment.TruncatedText("big.log", "a\n", 1234567, 1000); !strings.Contains(got, "showing 1,234,567 of 1,000 lines") {
		t.Errorf("digits: %q", got)
	}
	if got := attachment.SummaryText("big.log", "Short.", 1); got != "<file name=\"big.log\" summarized=\"true\">\n[Summary of big.log, made from 1 chunk; the full text is not shown]\nShort.\n</file>" {
		t.Errorf("summary: %q", got)
	}
	if got := attachment.SummaryText("big\n.log", "Short.", 3); !strings.Contains(got, "[Summary of big.log, made from 3 chunks") {
		t.Errorf("chunks: %q", got)
	}
}
